package analytics

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// StreamWriter persists a batch of ClickEvents to an event stream (e.g., Redis Streams).
type StreamWriter interface {
	WriteBatch(ctx context.Context, events []ClickEvent) error
}

// BufferedEmitter collects click events on a non-blocking channel and flushes them
// asynchronously in batches so redirects incur 0ms analytics wait.
type BufferedEmitter struct {
	writer        StreamWriter
	ch            chan ClickEvent
	maxBatchSize  int
	flushInterval time.Duration
	logger        *slog.Logger

	stopCh  chan struct{}
	doneCh  chan struct{}
	closeMu sync.Mutex
	closed  bool

	dropped atomic.Int64
}

// NewBufferedEmitter starts a background goroutine that batches and flushes ClickEvents.
func NewBufferedEmitter(writer StreamWriter, bufferSize, maxBatchSize int, flushInterval time.Duration, logger *slog.Logger) *BufferedEmitter {
	if bufferSize <= 0 {
		bufferSize = 4096
	}
	if maxBatchSize <= 0 {
		maxBatchSize = 100
	}
	if flushInterval <= 0 {
		flushInterval = 200 * time.Millisecond
	}
	if logger == nil {
		logger = slog.Default()
	}

	e := &BufferedEmitter{
		writer:        writer,
		ch:            make(chan ClickEvent, bufferSize),
		maxBatchSize:  maxBatchSize,
		flushInterval: flushInterval,
		logger:        logger,
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
	}
	go e.run()
	return e
}

// Emit enqueues a ClickEvent without blocking. Returns false if the buffer is full or closed.
func (e *BufferedEmitter) Emit(ev ClickEvent) bool {
	select {
	case <-e.stopCh:
		e.dropped.Add(1)
		return false
	default:
	}

	select {
	case e.ch <- ev:
		return true
	default:
		e.dropped.Add(1)
		return false
	}
}

// DroppedCount returns the number of click events dropped due to buffer saturation.
func (e *BufferedEmitter) DroppedCount() int64 {
	return e.dropped.Load()
}

// Close signals the background worker to drain remaining buffered events and exit.
func (e *BufferedEmitter) Close(ctx context.Context) error {
	e.closeMu.Lock()
	if !e.closed {
		e.closed = true
		close(e.stopCh)
	}
	e.closeMu.Unlock()

	select {
	case <-e.doneCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (e *BufferedEmitter) run() {
	defer close(e.doneCh)
	ticker := time.NewTicker(e.flushInterval)
	defer ticker.Stop()

	batch := make([]ClickEvent, 0, e.maxBatchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := e.writer.WriteBatch(ctx, batch); err != nil {
			e.logger.Warn("failed to flush click batch to stream", "count", len(batch), "error", err)
		}
		cancel()
		batch = batch[:0]
	}

	for {
		select {
		case ev := <-e.ch:
			batch = append(batch, ev)
			if len(batch) >= e.maxBatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		case <-e.stopCh:
			// Drain all buffered events before shutting down.
			for {
				select {
				case ev := <-e.ch:
					batch = append(batch, ev)
					if len(batch) >= e.maxBatchSize {
						flush()
					}
				default:
					flush()
					return
				}
			}
		}
	}
}
