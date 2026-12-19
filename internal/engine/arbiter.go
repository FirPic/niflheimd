package engine

import (
	"fmt"
	"log/slog"

	"github.com/FirPic/niflheimd/internal/config"
)

// Arbiter calculates the final PWM value from a set of curve-grouped
// temperatures, arbitrating between them and applying hysteresis.
//
// Arbiter is owned by a single goroutine (the control loop) and is not
// safe for concurrent use: a config reload goes through Reconfigure, called
// from that same goroutine.
type Arbiter struct {
	curves     config.CurvesConfig
	hysteresis int
	lastPWM    int
	curvePWM   map[string]int
}

// NewArbiter creates an Arbiter over the given named curves, using
// hysteresisPercent as the minimum PWM drop required to apply a decrease.
func NewArbiter(curves config.CurvesConfig, hysteresisPercent int) *Arbiter {
	return &Arbiter{
		curves:     curves,
		hysteresis: hysteresisPercent,
	}
}

// CalculatePWM takes the worst temperature observed per curve (as produced
// by WorstPerCurve) and returns the arbitrated, hysteresis-smoothed PWM to
// apply. It returns an error if a curve name has no matching configuration.
func (a *Arbiter) CalculatePWM(tempsByCurve map[string]int) (int, error) {
	if len(tempsByCurve) == 0 {
		return 0, fmt.Errorf("no temperature data available for any curve")
	}

	arbitratedPWM := 0
	curvePWM := make(map[string]int, len(tempsByCurve))
	for curveName, temp := range tempsByCurve {
		curve, ok := a.curves[curveName]
		if !ok {
			return 0, fmt.Errorf("no curve configured for %q", curveName)
		}
		pwm := Interpolate(temp, curve.Steps)
		slog.Debug("Calculated curve PWM", "curve", curveName, "temp", temp, "pwm", pwm)
		curvePWM[curveName] = pwm
		arbitratedPWM = max(arbitratedPWM, pwm)
	}
	a.curvePWM = curvePWM

	slog.Debug("Arbitrated PWM before hysteresis", "pwm", arbitratedPWM)

	finalPWM := a.applyAsymmetricHysteresis(a.lastPWM, arbitratedPWM)
	a.lastPWM = finalPWM

	return finalPWM, nil
}

// CurvePWMs returns the PWM each curve asked for in the last CalculatePWM,
// before arbitration and hysteresis. Same goroutine rule as CalculatePWM.
func (a *Arbiter) CurvePWMs() map[string]int { return a.curvePWM }

// applyAsymmetricHysteresis applies fast spool-up / slow spool-down
// friction to avoid acoustic yoyo effects.
func (a *Arbiter) applyAsymmetricHysteresis(currentPWM, newPWM int) int {
	if newPWM > currentPWM {
		slog.Debug("PWM increase detected, applying immediately", "current", currentPWM, "new", newPWM)
		return newPWM
	}

	if (currentPWM - newPWM) >= a.hysteresis {
		slog.Debug("PWM decrease exceeds hysteresis, applying new PWM",
			"current", currentPWM, "new", newPWM, "hysteresis", a.hysteresis)
		return newPWM
	}

	slog.Debug("PWM decrease within hysteresis, retaining current PWM",
		"current", currentPWM, "new", newPWM, "hysteresis", a.hysteresis)
	return currentPWM
}

// Reconfigure replaces the curves and hysteresis while keeping the last
// applied PWM, so a reload does not cause a jump. Like CalculatePWM it must
// be called from the goroutine that owns the Arbiter.
func (a *Arbiter) Reconfigure(curves config.CurvesConfig, hysteresisPercent int) {
	a.curves = curves
	a.hysteresis = hysteresisPercent
}
