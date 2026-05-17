package analytics

import (
	"math"
	"strings"
	"testing"
)

func almostEqual(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func TestForecast_ConstantSeries(t *testing.T) {
	r := Forecast([]float64{1000, 1000, 1000, 1000})
	if !almostEqual(r.Mid, 1000) {
		t.Errorf("mid = %v", r.Mid)
	}
	if !almostEqual(r.Low50, 1000) || !almostEqual(r.High90, 1000) {
		t.Errorf("zero-variance bands should equal mean, got %+v", r)
	}
	if r.Warning != "" {
		t.Errorf("constant 4-sample series should not warn: %q", r.Warning)
	}
}

func TestForecast_VariableSeries(t *testing.T) {
	r := Forecast([]float64{800, 1000, 1200, 1100, 900})
	if r.Mid < 990 || r.Mid > 1010 {
		t.Errorf("mid ≈ 1000, got %v", r.Mid)
	}
	if r.Low50 >= r.Mid || r.High50 <= r.Mid {
		t.Errorf("50%% band wrong: %+v", r)
	}
	if r.Low90 >= r.Low50 || r.High90 <= r.High50 {
		t.Errorf("90%% band must be wider than 50%%: %+v", r)
	}
	if r.Warning != "" {
		t.Errorf("5 samples should not warn: %q", r.Warning)
	}
}

func TestForecast_FewSamplesWarns(t *testing.T) {
	r := Forecast([]float64{1000, 1200})
	if r.Samples != 2 {
		t.Errorf("samples = %d", r.Samples)
	}
	if !strings.Contains(strings.ToLower(r.Warning), "limited history") {
		t.Errorf("warning missing or wrong: %q", r.Warning)
	}
}

func TestForecast_EmptyWarns(t *testing.T) {
	r := Forecast(nil)
	if r.Mid != 0 || r.Warning == "" {
		t.Errorf("expected zero forecast with warning, got %+v", r)
	}
}

func TestProjectInvestmentGrowth(t *testing.T) {
	v := ProjectInvestmentGrowth(1_00_000, 0.12, 5)
	want := 1_00_000 * math.Pow(1.12, 5)
	if !almostEqual(v, want) {
		t.Errorf("growth = %v, want %v", v, want)
	}
}
