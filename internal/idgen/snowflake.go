package idgen

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	// CustomEpoch is 2026-01-01T00:00:00Z in Unix milliseconds.
	CustomEpoch int64 = 1767225600000

	nodeBits     uint8 = 10
	sequenceBits uint8 = 12

	maxNodeID   int64 = (1 << nodeBits) - 1     // 1023
	maxSequence int64 = (1 << sequenceBits) - 1 // 4095

	nodeShift      = sequenceBits
	timestampShift = nodeBits + sequenceBits
)

var (
	ErrInvalidNodeID = errors.New("node ID out of range [0, 1023]")
	ErrClockMovedBack = errors.New("system clock moved backwards")
)

// Snowflake generates unique, roughly time-ordered 64-bit IDs.
// Layout: 1 unused sign bit | 41 bits timestamp (ms) | 10 bits node ID | 12 bits sequence.
type Snowflake struct {
	mu       sync.Mutex
	nodeID   int64
	lastTime int64
	sequence int64
	nowFunc  func() int64
}

// NewSnowflake creates a Snowflake generator for the given node ID (0..1023).
func NewSnowflake(nodeID int64) (*Snowflake, error) {
	if nodeID < 0 || nodeID > maxNodeID {
		return nil, fmt.Errorf("%w: got %d", ErrInvalidNodeID, nodeID)
	}
	return &Snowflake{
		nodeID:  nodeID,
		nowFunc: func() int64 { return time.Now().UnixMilli() },
	}, nil
}

// NextID returns the next unique 64-bit Snowflake ID.
func (s *Snowflake) NextID() (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowFunc()
	if now < s.lastTime {
		// Wait briefly if clock drifted backward by <= 5ms; otherwise surface an error.
		drift := s.lastTime - now
		if drift <= 5 {
			time.Sleep(time.Duration(drift) * time.Millisecond)
			now = s.nowFunc()
		}
		if now < s.lastTime {
			return 0, fmt.Errorf("%w: refusing to generate ID for %dms", ErrClockMovedBack, s.lastTime-now)
		}
	}

	if now == s.lastTime {
		s.sequence = (s.sequence + 1) & maxSequence
		if s.sequence == 0 {
			for now <= s.lastTime {
				now = s.nowFunc()
			}
		}
	} else {
		s.sequence = 0
	}

	s.lastTime = now
	elapsed := now - CustomEpoch
	if elapsed < 0 {
		elapsed = 0
	}

	id := (elapsed << timestampShift) | (s.nodeID << nodeShift) | s.sequence
	return id, nil
}

// NextCode generates a Snowflake ID and its Base62-encoded short code.
func (s *Snowflake) NextCode() (int64, string, error) {
	id, err := s.NextID()
	if err != nil {
		return 0, "", err
	}
	return id, EncodeBase62(uint64(id)), nil
}
