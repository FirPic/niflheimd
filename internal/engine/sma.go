package engine

import "sync"

// SMA (Simple Moving Average) is a data structure to calculate the simple moving average
// of a series of integer values.
type SMA struct {
	window []int
	size   int
	sum    int
	mu     sync.Mutex // Protects access to window and sum
}

// NewSMA creates a new SMA calculator with a specified window size.
func NewSMA(size int) *SMA {
	if size <= 0 {
		size = 1 // Ensure a minimum window size
	}
	return &SMA{
		window: make([]int, 0, size),
		size:   size,
	}
}

// Add adds a new value to the SMA calculation. If the window is full, the oldest value is removed.
func (s *SMA) Add(value int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.window) == s.size {
		// Window is full, remove the oldest value
		s.sum -= s.window[0]
		s.window = s.window[1:]
	}

	// Add the new value
	s.window = append(s.window, value)
	s.sum += value
}

// GetAverage returns the current simple moving average.
// Returns 0 if the window is empty.
func (s *SMA) GetAverage() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.window) == 0 {
		return 0
	}
	return s.sum / len(s.window)
}
