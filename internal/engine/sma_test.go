package engine

import (
	"testing"
)

func TestSMA(t *testing.T) {
	t.Run("Empty SMA", func(t *testing.T) {
		sma := NewSMA(5)
		if avg := sma.GetAverage(); avg != 0 {
			t.Errorf("Expected average 0 for empty SMA, got %d", avg)
		}
	})

	t.Run("Partial window", func(t *testing.T) {
		sma := NewSMA(5)
		sma.Add(10)
		sma.Add(20)
		if avg := sma.GetAverage(); avg != 15 {
			t.Errorf("Expected average 15, got %d", avg)
		}
	})

	t.Run("Full window", func(t *testing.T) {
		sma := NewSMA(3)
		sma.Add(10)
		sma.Add(20)
		sma.Add(30)
		if avg := sma.GetAverage(); avg != 20 {
			t.Errorf("Expected average 20, got %d", avg)
		}
	})

	t.Run("Rolling window", func(t *testing.T) {
		sma := NewSMA(3)
		sma.Add(10)
		sma.Add(20)
		sma.Add(30)
		// Current sum: 60, avg: 20
		sma.Add(40) // Removes 10. Window: [20, 30, 40]. Sum: 90. Avg: 30
		if avg := sma.GetAverage(); avg != 30 {
			t.Errorf("Expected average 30, got %d", avg)
		}

		sma.Add(50) // Removes 20. Window: [30, 40, 50]. Sum: 120. Avg: 40
		if avg := sma.GetAverage(); avg != 40 {
			t.Errorf("Expected average 40, got %d", avg)
		}
	})

	t.Run("Zero or negative size initialization", func(t *testing.T) {
		sma := NewSMA(0)
		if sma.size != 1 {
			t.Errorf("Expected size to be 1 for zero initialization, got %d", sma.size)
		}

		smaNeg := NewSMA(-5)
		if smaNeg.size != 1 {
			t.Errorf("Expected size to be 1 for negative initialization, got %d", smaNeg.size)
		}
	})
}
