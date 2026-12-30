package lp

import (
	"math"
	"testing"
)

func TestElpHorizonAndConstantSeries(t *testing.T) {
	got := Elp(5, DefaultOrder, []float64{4, 4, 4, 4, 4, 4, 4, 4, 4, 4})
	if len(got) != 5 {
		t.Fatalf("want 5 values, got %d", len(got))
	}
	for _, v := range got {
		if v != 4 {
			t.Fatalf("constant series must forecast its value, got %v", got)
		}
	}
	if Elp(0, DefaultOrder, []float64{1, 2}) != nil {
		t.Fatal("zero horizon must return nil")
	}
	if got := Elp(3, DefaultOrder, nil); len(got) != 3 || got[0] != 0 {
		t.Fatalf("empty series must forecast zeros, got %v", got)
	}
}

func TestElpFollowsWeeklyPattern(t *testing.T) {
	week := []float64{100, 120, 130, 125, 140, 60, 50}
	var series []float64
	for i := 0; i < 12; i++ {
		series = append(series, week...)
	}
	got := Elp(7, DefaultOrder, series)
	for i, v := range got {
		if math.Abs(v-week[i]) > 0.15*week[i] {
			t.Fatalf("day %d: forecast %.1f too far from weekly value %.0f (all: %v)", i, v, week[i], got)
		}
	}
}

func TestElpNeverNegative(t *testing.T) {
	series := []float64{0, 0, 0, 30, 0, 0, 0, 0, 25, 0, 0, 0, 0, 0, 40, 0}
	for _, v := range Elp(30, DefaultOrder, series) {
		if v < 0 || math.IsNaN(v) {
			t.Fatalf("invalid forecast value %v", v)
		}
	}
}

func TestLevinsonDurbinRecoversAR1(t *testing.T) {
	// AR(1) with phi=0.6 has autocorrelation r[k] = 0.6^k
	r := []float64{1, 0.6, 0.36, 0.216}
	phi, e := LevinsonDurbin(r, 3)
	if math.Abs(phi[1]-0.6) > 1e-9 || math.Abs(phi[2]) > 1e-9 || math.Abs(phi[3]) > 1e-9 {
		t.Fatalf("want [_, 0.6, 0, 0], got %v", phi)
	}
	if math.Abs(e-0.64) > 1e-9 {
		t.Fatalf("want error variance 0.64, got %v", e)
	}
}
