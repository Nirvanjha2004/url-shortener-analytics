package idgen

import (
	"errors"
	"sync"
	"testing"
)

func TestBase62RoundTrip(t *testing.T) {
	cases := []uint64{
		0,
		1,
		10,
		61,
		62,
		63,
		3843,
		3844,
		123456789,
		1<<42 + 987654321,
		^uint64(0),
	}

	for _, n := range cases {
		encoded := EncodeBase62(n)
		decoded, err := DecodeBase62(encoded)
		if err != nil {
			t.Fatalf("DecodeBase62(%q) unexpected error: %v", encoded, err)
		}
		if decoded != n {
			t.Fatalf("round trip mismatch for %d: encoded=%q decoded=%d", n, encoded, decoded)
		}
	}
}

func TestDecodeBase62Invalid(t *testing.T) {
	invalid := []string{"", "abc-123", "hello!", "space here"}
	for _, s := range invalid {
		if _, err := DecodeBase62(s); !errors.Is(err, ErrInvalidBase62) {
			t.Fatalf("DecodeBase62(%q) expected ErrInvalidBase62, got %v", s, err)
		}
	}
}

func TestSnowflakeInvalidNodeID(t *testing.T) {
	for _, id := range []int64{-1, 1024, 9999} {
		if _, err := NewSnowflake(id); !errors.Is(err, ErrInvalidNodeID) {
			t.Fatalf("NewSnowflake(%d) expected ErrInvalidNodeID, got %v", id, err)
		}
	}
}

func TestSnowflakeMonotonicAndUniqueConcurrent(t *testing.T) {
	gen, err := NewSnowflake(42)
	if err != nil {
		t.Fatalf("NewSnowflake failed: %v", err)
	}

	// Sequential monotonicity check
	prev, err := gen.NextID()
	if err != nil {
		t.Fatalf("NextID failed: %v", err)
	}
	for i := 0; i < 5000; i++ {
		id, err := gen.NextID()
		if err != nil {
			t.Fatalf("NextID failed at %d: %v", i, err)
		}
		if id <= prev {
			t.Fatalf("expected strictly increasing IDs, got %d <= %d", id, prev)
		}
		prev = id
	}

	// Concurrent uniqueness check across goroutines
	const (
		goroutines = 10
		perWorker  = 2000
	)
	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		ids = make(map[int64]struct{}, goroutines*perWorker)
	)

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := make([]int64, 0, perWorker)
			for i := 0; i < perWorker; i++ {
				id, code, err := gen.NextCode()
				if err != nil {
					t.Errorf("NextCode error: %v", err)
					return
				}
				if code == "" {
					t.Errorf("empty short code for id %d", id)
					return
				}
				local = append(local, id)
			}
			mu.Lock()
			for _, id := range local {
				if _, exists := ids[id]; exists {
					t.Errorf("duplicate snowflake ID generated: %d", id)
				}
				ids[id] = struct{}{}
			}
			mu.Unlock()
		}()
	}
	wg.Wait()

	if len(ids) != goroutines*perWorker {
		t.Fatalf("expected %d unique IDs, got %d", goroutines*perWorker, len(ids))
	}
}

func TestSnowflakeClockRollbackError(t *testing.T) {
	gen, err := NewSnowflake(1)
	if err != nil {
		t.Fatalf("NewSnowflake failed: %v", err)
	}

	fixedTime := CustomEpoch + 10_000
	gen.nowFunc = func() int64 { return fixedTime }

	if _, err := gen.NextID(); err != nil {
		t.Fatalf("first NextID failed: %v", err)
	}

	// Simulate clock moving backward by 100ms (>5ms tolerance)
	fixedTime -= 100
	if _, err := gen.NextID(); !errors.Is(err, ErrClockMovedBack) {
		t.Fatalf("expected ErrClockMovedBack, got %v", err)
	}
}
