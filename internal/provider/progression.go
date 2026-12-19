package provider

import (
	"errors"
	"fmt"
	"math"
)

// Pure helpers behind the provider functions and the exercise history data
// source.

// kgPerLb is the exact definition of the avoirdupois pound.
const kgPerLb = 0.45359237

// tidy removes float noise from arithmetic (0.1+0.2 is 0.30000000000000004)
// by rounding to 9 decimal places, far finer than any weight on a bar.
func tidy(v float64) float64 { return math.Round(v*1e9) / 1e9 }

func lbToKg(lb float64) (float64, error) {
	if lb < 0 {
		return 0, fmt.Errorf("weight must not be negative, got %v", lb)
	}
	return tidy(lb * kgPerLb), nil
}

// roundTo rounds weight to the nearest multiple of increment. Halves round
// away from zero (101.25 to 2.5 gives 102.5).
func roundTo(weight, increment float64) (float64, error) {
	if !(increment > 0) {
		return 0, fmt.Errorf("increment must be greater than 0, got %v", increment)
	}
	return tidy(math.Round(weight/increment) * increment), nil
}

// e1rm is the Epley estimated one-rep max: w * (1 + reps/30); a single is
// its own max.
func e1rm(weight, reps float64) (float64, error) {
	switch {
	case weight < 0:
		return 0, fmt.Errorf("weight must not be negative, got %v", weight)
	case reps < 1:
		return 0, errors.New("reps must be at least 1")
	case reps == 1:
		return weight, nil
	}
	return tidy(weight * (1 + reps/30)), nil
}

// progress adds step to last when the target was hit, else holds.
func progress(last, step float64, hit bool) float64 {
	if hit {
		return tidy(last + step)
	}
	return last
}
