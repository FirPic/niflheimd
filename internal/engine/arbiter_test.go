package engine

import (
	"testing"

	"github.com/FirPic/niflheimd/internal/config"
)

func TestArbiter_applyAsymmetricHysteresis(t *testing.T) {
	arb := NewArbiter(nil, 4)

	tests := []struct {
		name       string
		currentPWM int
		newPWM     int
		expected   int
	}{
		{"Fast spool-up (increase)", 20, 30, 30},
		{"Slow spool-down within hysteresis", 30, 28, 30},
		{"Slow spool-down exactly on hysteresis", 30, 26, 26},
		{"Slow spool-down beyond hysteresis", 30, 20, 20},
		{"No change", 30, 30, 30},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := arb.applyAsymmetricHysteresis(tt.currentPWM, tt.newPWM)
			if result != tt.expected {
				t.Errorf("applyAsymmetricHysteresis(%d, %d) = %d; want %d", tt.currentPWM, tt.newPWM, result, tt.expected)
			}
		})
	}
}

func TestArbiter_CalculatePWM(t *testing.T) {
	curves := config.CurvesConfig{
		"cpu":     {Steps: map[int]int{40: 20, 50: 30}},
		"disk":    {Steps: map[int]int{35: 20, 45: 50}},
		"exhaust": {Steps: map[int]int{30: 20, 40: 40}},
	}

	t.Run("Max value chosen across curves (CPU highest)", func(t *testing.T) {
		arb := NewArbiter(curves, 4)
		pwm, err := arb.CalculatePWM(map[string]int{"cpu": 50, "disk": 35, "exhaust": 30})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pwm != 30 {
			t.Errorf("expected PWM 30, got %d", pwm)
		}
	})

	t.Run("Disk highest wins", func(t *testing.T) {
		arb := NewArbiter(curves, 4)
		pwm, err := arb.CalculatePWM(map[string]int{"cpu": 40, "disk": 45, "exhaust": 30})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pwm != 50 {
			t.Errorf("expected PWM 50, got %d", pwm)
		}
	})

	t.Run("Exhaust highest wins", func(t *testing.T) {
		arb := NewArbiter(curves, 4)
		pwm, err := arb.CalculatePWM(map[string]int{"cpu": 40, "disk": 35, "exhaust": 40})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pwm != 40 {
			t.Errorf("expected PWM 40, got %d", pwm)
		}
	})

	t.Run("Unknown curve returns error", func(t *testing.T) {
		arb := NewArbiter(curves, 4)
		if _, err := arb.CalculatePWM(map[string]int{"ssd_extra": 40}); err == nil {
			t.Error("expected error for unknown curve, got nil")
		}
	})

	t.Run("Empty tempsByCurve returns error", func(t *testing.T) {
		arb := NewArbiter(curves, 4)
		if _, err := arb.CalculatePWM(map[string]int{}); err == nil {
			t.Error("expected error for empty tempsByCurve, got nil")
		}
	})

	t.Run("Hysteresis applied to calculated value", func(t *testing.T) {
		hCurves := config.CurvesConfig{
			"cpu": {Steps: map[int]int{0: 48, 100: 48}},
		}
		hArb := NewArbiter(hCurves, 4)
		hArb.lastPWM = 50

		pwm, err := hArb.CalculatePWM(map[string]int{"cpu": 10})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if pwm != 50 {
			t.Errorf("expected hysteresis to keep PWM at 50, got %d", pwm)
		}
	})
}

func reloadCurves() config.CurvesConfig {
	return config.CurvesConfig{"cpu": {Steps: map[int]int{40: 20, 70: 60}}}
}

func TestArbiter_ReconfigureKeepsLastPWM(t *testing.T) {
	arb := NewArbiter(reloadCurves(), 4)
	if pwm, err := arb.CalculatePWM(map[string]int{"cpu": 70}); err != nil || pwm != 60 {
		t.Fatalf("CalculatePWM = %d, %v; want 60, nil", pwm, err)
	}

	arb.Reconfigure(reloadCurves(), 20)

	pwm, err := arb.CalculatePWM(map[string]int{"cpu": 65})
	if err != nil || pwm != 60 {
		t.Errorf("CalculatePWM = %d, %v; want 60 (last PWM kept, drop is within the new hysteresis of 20)", pwm, err)
	}
}

func TestArbiter_ReconfigureChangesCurves(t *testing.T) {
	arb := NewArbiter(reloadCurves(), 4)
	arb.Reconfigure(config.CurvesConfig{"cpu": {Steps: map[int]int{40: 80}}}, 4)

	pwm, err := arb.CalculatePWM(map[string]int{"cpu": 50})
	if err != nil || pwm != 80 {
		t.Errorf("CalculatePWM = %d, %v; want 80 from the new curve", pwm, err)
	}
}
