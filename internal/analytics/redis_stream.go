package analytics

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	DefaultStreamKey     = "clicks_stream"
	DefaultConsumerGroup = "analytics_workers"
)

// RedisStreamWriter appends click event batches to a Redis Stream via pipelined XADD.
type RedisStreamWriter struct {
	client    *redis.Client
	streamKey string
	maxLen    int64
}

// NewRedisStreamWriter creates a RedisStreamWriter.
func NewRedisStreamWriter(client *redis.Client, streamKey string, maxLen int64) *RedisStreamWriter {
	if streamKey == "" {
		streamKey = DefaultStreamKey
	}
	if maxLen <= 0 {
		maxLen = 100000
	}
	return &RedisStreamWriter{
		client:    client,
		streamKey: streamKey,
		maxLen:    maxLen,
	}
}

// WriteBatch pipelines XADD commands for all events in the batch.
func (w *RedisStreamWriter) WriteBatch(ctx context.Context, events []ClickEvent) error {
	if len(events) == 0 {
		return nil
	}
	pipe := w.client.Pipeline()
	for _, ev := range events {
		pipe.XAdd(ctx, &redis.XAddArgs{
			Stream: w.streamKey,
			MaxLen: w.maxLen,
			Approx: true,
			Values: map[string]any{
				"short_code":   ev.ShortCode,
				"timestamp":    ev.Timestamp.UTC().Format(time.RFC3339Nano),
				"user_agent":   ev.UserAgent,
				"referrer":     ev.Referrer,
				"hashed_ip":    ev.HashedIP,
				"country_code": ev.CountryCode,
			},
		})
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("redis stream XADD batch: %w", err)
	}
	return nil
}

// RedisStreamConsumer reads click events from a Redis Stream Consumer Group
// and flushes batches every `batchSize` events or `flushInterval`.
type RedisStreamConsumer struct {
	client        *redis.Client
	streamKey     string
	group         string
	consumer      string
	batchSize     int
	flushInterval time.Duration
	processor     *BatchProcessor
	logger        *slog.Logger
	onBatchFlushed func(eventCount int, dur time.Duration)
}

// NewRedisStreamConsumer constructs a RedisStreamConsumer.
func NewRedisStreamConsumer(
	client *redis.Client,
	streamKey, group, consumer string,
	batchSize int,
	flushInterval time.Duration,
	processor *BatchProcessor,
	logger *slog.Logger,
) *RedisStreamConsumer {
	if streamKey == "" {
		streamKey = DefaultStreamKey
	}
	if group == "" {
		group = DefaultConsumerGroup
	}
	if consumer == "" {
		consumer = "worker-1"
	}
	if batchSize <= 0 {
		batchSize = 500
	}
	if flushInterval <= 0 {
		flushInterval = 5 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &RedisStreamConsumer{
		client:        client,
		streamKey:     streamKey,
		group:         group,
		consumer:      consumer,
		batchSize:     batchSize,
		flushInterval: flushInterval,
		processor:     processor,
		logger:        logger,
	}
}

// SetOnBatchFlushed sets an optional hook called after each successful batch flush (for metrics).
func (c *RedisStreamConsumer) SetOnBatchFlushed(fn func(eventCount int, dur time.Duration)) {
	c.onBatchFlushed = fn
}

// EnsureGroup creates the Redis Stream and Consumer Group if they do not exist.
func (c *RedisStreamConsumer) EnsureGroup(ctx context.Context) error {
	err := c.client.XGroupCreateMkStream(ctx, c.streamKey, c.group, "0").Err()
	if err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return fmt.Errorf("create consumer group %s: %w", c.group, err)
	}
	return nil
}

// Run continuously reads from the consumer group until ctx is cancelled,
// flushing buffered batches on size or time threshold and acknowledging processed IDs.
func (c *RedisStreamConsumer) Run(ctx context.Context) error {
	if err := c.EnsureGroup(ctx); err != nil {
		return err
	}

	events := make([]ClickEvent, 0, c.batchSize)
	msgIDs := make([]string, 0, c.batchSize)
	lastFlush := time.Now()

	flush := func() {
		if len(events) == 0 {
			lastFlush = time.Now()
			return
		}
		start := time.Now()
		flushCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		err := c.processor.ProcessBatch(flushCtx, events)
		cancel()
		if err != nil {
			c.logger.Error("batch ETL processing failed; leaving messages unacknowledged",
				"count", len(events), "error", err)
			return
		}

		ackCtx, ackCancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := c.client.XAck(ackCtx, c.streamKey, c.group, msgIDs...).Err(); err != nil {
			c.logger.Error("failed to XACK processed messages", "count", len(msgIDs), "error", err)
		}
		ackCancel()

		dur := time.Since(start)
		c.logger.Info("flushed click analytics batch", "events", len(events), "duration_ms", dur.Milliseconds())
		if c.onBatchFlushed != nil {
			c.onBatchFlushed(len(events), dur)
		}
		events = events[:0]
		msgIDs = msgIDs[:0]
		lastFlush = time.Now()
	}

	for {
		select {
		case <-ctx.Done():
			flush()
			return nil
		default:
		}

		remaining := int64(c.batchSize - len(events))
		if remaining <= 0 {
			flush()
			continue
		}

		blockTime := time.Second
		if untilFlush := c.flushInterval - time.Since(lastFlush); untilFlush > 0 && untilFlush < blockTime {
			blockTime = untilFlush
		}

		streams, err := c.client.XReadGroup(ctx, &redis.XReadGroupArgs{
			Group:    c.group,
			Consumer: c.consumer,
			Streams:  []string{c.streamKey, ">"},
			Count:    remaining,
			Block:    blockTime,
		}).Result()

		if err != nil {
			if err == redis.Nil {
				if time.Since(lastFlush) >= c.flushInterval {
					flush()
				}
				continue
			}
			if ctx.Err() != nil {
				flush()
				return nil
			}
			c.logger.Warn("XREADGROUP error; retrying", "error", err)
			time.Sleep(500 * time.Millisecond)
			continue
		}

		for _, st := range streams {
			for _, msg := range st.Messages {
				events = append(events, parseStreamMessage(msg.Values))
				msgIDs = append(msgIDs, msg.ID)
			}
		}

		if len(events) >= c.batchSize || time.Since(lastFlush) >= c.flushInterval {
			flush()
		}
	}
}

func parseStreamMessage(values map[string]any) ClickEvent {
	str := func(k string) string {
		if v, ok := values[k]; ok && v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	ts, err := time.Parse(time.RFC3339Nano, str("timestamp"))
	if err != nil {
		ts = time.Now().UTC()
	}
	return ClickEvent{
		ShortCode:   str("short_code"),
		Timestamp:   ts,
		UserAgent:   str("user_agent"),
		Referrer:    str("referrer"),
		HashedIP:    str("hashed_ip"),
		CountryCode: str("country_code"),
	}
}
