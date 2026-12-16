package analytics

import (
	"context"
	"sync"
	"testing"
	"time"
)

type mockStreamWriter struct {
	mu      sync.Mutex
	batches [][]ClickEvent
	blockCh chan struct{}
}

func (m *mockStreamWriter) WriteBatch(_ context.Context, events []ClickEvent) error {
	if m.blockCh != nil {
		<-m.blockCh
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]ClickEvent, len(events))
	copy(cp, events)
	m.batches = append(m.batches, cp)
	return nil
}

func (m *mockStreamWriter) totalEvents() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, b := range m.batches {
		n += len(b)
	}
	return n
}

func TestBufferedEmitterFlushesAndDrains(t *testing.T) {
	writer := &mockStreamWriter{}
	emitter := NewBufferedEmitter(writer, 100, 10, 50*time.Millisecond, nil)

	for i := 0; i < 25; i++ {
		if ok := emitter.Emit(ClickEvent{
			ShortCode: "7Kx9P2",
			Timestamp: time.Now().UTC(),
		}); !ok {
			t.Fatalf("expected Emit(%d) to succeed", i)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := emitter.Close(ctx); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	if got := writer.totalEvents(); got != 25 {
		t.Fatalf("expected 25 flushed events, got %d", got)
	}
}

func TestBufferedEmitterNonBlockingWhenFull(t *testing.T) {
	blockCh := make(chan struct{})
	writer := &mockStreamWriter{blockCh: blockCh}
	emitter := NewBufferedEmitter(writer, 2, 1, time.Hour, nil)

	// Fill buffer + in-flight slot; subsequent emits must return false without blocking.
	dropped := 0
	for i := 0; i < 20; i++ {
		if !emitter.Emit(ClickEvent{ShortCode: "hot123", Timestamp: time.Now().UTC()}) {
			dropped++
		}
	}
	if dropped == 0 {
		t.Fatal("expected some events to be dropped when buffer is saturated")
	}

	close(blockCh)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = emitter.Close(ctx)
}
