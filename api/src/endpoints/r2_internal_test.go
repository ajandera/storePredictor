package endpoints

import (
	"math"
	"testing"
)

func TestRSquared(t *testing.T) {
	if got := rSquared([]float64{1, 2, 3, 4}, []float64{1, 2, 3, 4}); got != 1 {
		t.Fatalf("perfect forecast: want 1, got %v", got)
	}
	if got := rSquared([]float64{1, 2, 3, 4}, []float64{2.5, 2.5, 2.5, 2.5}); math.Abs(got) > 1e-12 {
		t.Fatalf("mean forecast: want 0, got %v", got)
	}
	if got := rSquared(nil, nil); got != 0 {
		t.Fatalf("no data: want 0, got %v", got)
	}
	if got := rSquared([]float64{5, 5}, []float64{4, 6}); got != 0 || math.IsNaN(got) {
		t.Fatalf("constant actuals: want 0, got %v", got)
	}
}
