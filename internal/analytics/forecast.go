package analytics

import (
	"math"
)

type ForecastResult struct {
	Mid     float64
	Low50   float64
	High50  float64
	Low90   float64
	High90  float64
	Samples int
	Warning string
}

// Forecast returns a point + range estimate for the next period given a series of past values.
// Bands assume a normal-ish distribution; with <3 samples we widen them and emit a warning.
func Forecast(series []float64) ForecastResult {
	n := len(series)
	if n == 0 {
		return ForecastResult{Warning: "no history available to forecast — start logging transactions"}
	}
	var sum float64
	for _, v := range series {
		sum += v
	}
	mean := sum / float64(n)

	var variance float64
	for _, v := range series {
		d := v - mean
		variance += d * d
	}
	stddev := math.Sqrt(variance / float64(n))

	r := ForecastResult{
		Mid:     mean,
		Samples: n,
	}
	// 50% band ≈ mean ± 0.6745σ; 90% band ≈ mean ± 1.6449σ.
	r.Low50 = math.Max(0, mean-0.6745*stddev)
	r.High50 = mean + 0.6745*stddev
	r.Low90 = math.Max(0, mean-1.6449*stddev)
	r.High90 = mean + 1.6449*stddev

	if n < 3 {
		r.Warning = "limited history (< 3 months) — treat this as a rough guess"
		// widen bands when we don't trust them
		spread := math.Max(stddev, mean*0.25)
		r.Low50 = math.Max(0, mean-0.6745*spread)
		r.High50 = mean + 0.6745*spread
		r.Low90 = math.Max(0, mean-1.6449*spread)
		r.High90 = mean + 1.6449*spread
	}
	return r
}

// ProjectInvestmentGrowth returns the future value of a current investment at a constant
// annual rate (e.g. 0.12 for 12% CAGR) over years.
func ProjectInvestmentGrowth(currentValue, annualRate float64, years int) float64 {
	if years <= 0 {
		return currentValue
	}
	return currentValue * math.Pow(1+annualRate, float64(years))
}
