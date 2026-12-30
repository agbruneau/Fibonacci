package fib

import "math"

const progressReportThreshold = 0.01

func stepProgress(i, numBits int) float64 {
	if numBits <= 0 || i <= 0 {
		return 1
	}
	if i >= numBits {
		i = numBits
	}
	negI := math.Pow(4, -float64(i))
	negN := math.Pow(4, -float64(numBits))
	denom := 1 - negN
	if denom <= 0 {
		return negI
	}
	p := (negI - negN) / denom
	if p < 0 {
		return 0
	}
	if p > 1 {
		return 1
	}
	return p
}

func reportStepProgress(reporter ProgressFunc, lastReported *float64, i, numBits int) {
	if numBits <= 0 || reporter == nil || lastReported == nil {
		return
	}
	current := stepProgress(i, numBits)
	if current-*lastReported >= progressReportThreshold || i == 0 || i == numBits-1 {
		reporter(current)
		*lastReported = current
	}
}
