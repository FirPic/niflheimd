package engine

import (
	"testing"
)

func TestInterpolate(t *testing.T) {
	tests := []struct {
		name     string
		value    int
		curve    map[int]int
		expected int
	}{
		{
			name:     "Empty curve",
			value:    50,
			curve:    map[int]int{},
			expected: 0,
		},
		{
			name:     "Single point curve - below",
			value:    40,
			curve:    map[int]int{50: 30},
			expected: 30,
		},
		{
			name:     "Single point curve - exactly",
			value:    50,
			curve:    map[int]int{50: 30},
			expected: 30,
		},
		{
			name:     "Single point curve - above",
			value:    60,
			curve:    map[int]int{50: 30},
			expected: 30,
		},
		{
			name:     "Below first point",
			value:    30,
			curve:    map[int]int{40: 20, 55: 30, 70: 60},
			expected: 20,
		},
		{
			name:     "Above last point",
			value:    80,
			curve:    map[int]int{40: 20, 55: 30, 70: 60},
			expected: 60,
		},
		{
			name:     "Exact point match",
			value:    55,
			curve:    map[int]int{40: 20, 55: 30, 70: 60},
			expected: 30,
		},
		{
			name:  "Interpolate between points",
			value: 45,
			curve: map[int]int{40: 20, 50: 40},
			// y = 20 + ((45 - 40) * (40 - 20)) / (50 - 40)
			// y = 20 + (5 * 20) / 10 = 20 + 100/10 = 30
			expected: 30,
		},
		{
			name:  "Interpolate with rounding (integer division)",
			value: 42,
			curve: map[int]int{40: 20, 50: 40},
			// y = 20 + ((42 - 40) * (40 - 20)) / (50 - 40)
			// y = 20 + (2 * 20) / 10 = 20 + 40/10 = 24
			expected: 24,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Interpolate(tt.value, tt.curve)
			if result != tt.expected {
				t.Errorf("Interpolate(%d, %v) = %d; want %d", tt.value, tt.curve, result, tt.expected)
			}
		})
	}
}

func TestMax(t *testing.T) {
	tests := []struct {
		name     string
		a        int
		b        int
		expected int
	}{
		{"A > B", 10, 5, 10},
		{"B > A", 5, 10, 10},
		{"A == B", 5, 5, 5},
		{"Negative values", -10, -5, -5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Max(tt.a, tt.b)
			if result != tt.expected {
				t.Errorf("Max(%d, %d) = %d; want %d", tt.a, tt.b, result, tt.expected)
			}
		})
	}
}
