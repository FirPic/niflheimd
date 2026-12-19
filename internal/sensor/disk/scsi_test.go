package disk

import "testing"

func TestParseTemperatureLog(t *testing.T) {
	// Captured from a Seagate ST1000NX0453: current 28 °C, reference 60 °C.
	real := []byte{0x0D, 0x00, 0x00, 0x08, 0x00, 0x00, 0x03, 0x02, 0x00, 0x1C, 0x00, 0x01, 0x03, 0x02, 0x00, 0x3C}
	if got, err := parseTemperatureLog(real); err != nil || got != 28 {
		t.Errorf("parseTemperatureLog = %d, %v; want 28", got, err)
	}

	bad := map[string][]byte{
		"empty":            nil,
		"wrong page":       {0x02, 0, 0, 4, 0, 0, 3, 2, 0, 28},
		"unavailable":      {0x0D, 0, 0, 6, 0, 0, 3, 2, 0, 0xFF},
		"no parameter 0":   {0x0D, 0, 0, 6, 0, 1, 3, 2, 0, 60},
		"truncated value":  {0x0D, 0, 0, 5, 0, 0, 3, 2, 0},
		"parameter length": {0x0D, 0, 0, 5, 0, 0, 3, 1, 28},
	}
	for name, page := range bad {
		if got, err := parseTemperatureLog(page); err == nil {
			t.Errorf("%s: got %d, want an error", name, got)
		}
	}
}
