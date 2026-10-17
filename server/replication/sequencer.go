package replication

import "sync/atomic"

// Sequencer produces monotonically increasing uint64 sequence numbers.
// Safe for concurrent use.
type Sequencer struct {
	seq atomic.Uint64
}

// NewSequencer creates a Sequencer starting after lastSeq.
func NewSequencer(lastSeq uint64) *Sequencer {
	s := &Sequencer{}
	s.seq.Store(lastSeq)
	return s
}

// Next atomically increments and returns the next sequence number.
func (s *Sequencer) Next() uint64 {
	return s.seq.Add(1)
}

// Current returns the current sequence number without incrementing.
func (s *Sequencer) Current() uint64 {
	return s.seq.Load()
}
