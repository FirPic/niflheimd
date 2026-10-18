package engine

import (
	"reflect"
	"testing"
)

func TestWorstPerCurve(t *testing.T) {
	sensorCurve := map[string]string{
		"disk_a":        "disk",
		"disk_b":        "disk",
		"cpu_package":   "cpu",
		"board_chipset": "exhaust",
	}

	t.Run("keeps worst value per curve", func(t *testing.T) {
		readings := map[string]int{
			"disk_a":        30,
			"disk_b":        45,
			"cpu_package":   60,
			"board_chipset": 35,
		}
		got := WorstPerCurve(readings, sensorCurve)
		want := map[string]int{"disk": 45, "cpu": 60, "exhaust": 35}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})

	t.Run("ignores sensors with no curve mapping", func(t *testing.T) {
		readings := map[string]int{"unknown_sensor": 99}
		got := WorstPerCurve(readings, sensorCurve)
		if len(got) != 0 {
			t.Errorf("expected empty result, got %v", got)
		}
	})

	t.Run("empty readings produce empty result", func(t *testing.T) {
		got := WorstPerCurve(map[string]int{}, sensorCurve)
		if len(got) != 0 {
			t.Errorf("expected empty result, got %v", got)
		}
	})
}
