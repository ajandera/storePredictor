package cbhmm

import (
	"math"
	"math/rand"
	"testing"

	"github.com/gonum/matrix/mat64"
)

func TestSampleIndexFollowsWeights(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	counts := make([]int, 3)
	for i := 0; i < 30000; i++ {
		counts[SampleIndex(rng, []float64{1, 0, 3})]++
	}
	if counts[1] != 0 {
		t.Fatalf("zero weight sampled: %v", counts)
	}
	if ratio := float64(counts[2]) / float64(counts[0]); math.Abs(ratio-3) > 0.2 {
		t.Fatalf("want ratio ~3, got %.2f (%v)", ratio, counts)
	}
	if SampleIndex(rng, []float64{0, 0}) != 0 {
		t.Fatal("all-zero weights must return 0")
	}
}

func TestCbhmmPathAndDeterminism(t *testing.T) {
	states := []string{"order", "order not completed", "no order"}
	tm := mat64.NewDense(3, 3, []float64{0.2, 0.3, 0.5, 0.2, 0.3, 0.5, 0.2, 0.3, 0.5})
	em := mat64.NewDense(3, 3, []float64{0.8, 0.1, 0.1, 0.1, 0.8, 0.1, 0.1, 0.1, 0.8})
	p1, prob1, last1 := Cbhmm(rand.New(rand.NewSource(7)), 3, tm, em, states)
	p2, prob2, last2 := Cbhmm(rand.New(rand.NewSource(7)), 3, tm, em, states)
	if len(p1) != 4 || p1[0] != "order" || last1 != p1[3] {
		t.Fatalf("unexpected path %v last %s", p1, last1)
	}
	if prob1 != prob2 || last1 != last2 {
		t.Fatal("same seed must give the same simulation")
	}
	if prob1 <= 0 || prob1 > 1 {
		t.Fatalf("invalid probability %v", prob1)
	}
	_ = p2
}

func TestViterbiPrefersEmittingState(t *testing.T) {
	tm := mat64.NewDense(3, 3, []float64{0.6, 0.2, 0.2, 0.2, 0.6, 0.2, 0.2, 0.2, 0.6})
	em := mat64.NewDense(3, 3, []float64{0.9, 0.05, 0.05, 0.05, 0.9, 0.05, 0.05, 0.05, 0.9})
	got := Viterbi([]int{0, 0, 2, 2}, tm, em)
	want := []int{0, 0, 2, 2}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("want %v, got %v", want, got)
		}
	}
	if Viterbi(nil, tm, em) != nil {
		t.Fatal("no observations must return nil")
	}
}

func TestSubModelsStayInUnitInterval(t *testing.T) {
	if v := Loyalty(0.9, 0, 0.8, 0.3, 0, 0.3, 0, 0.3, "s"); v < 0 || v > 1 {
		t.Fatalf("loyalty out of range with zero denominator: %v", v)
	}
	if v := Psychology(0, 0, 0, 0, 0, 0); v != 0 {
		t.Fatalf("psychology with zero inputs must be 0, got %v", v)
	}
	if v := Vendor(0.3, 0.3, 0.3, 10, 5, 0.9, 0.8, "s"); math.Abs(v-0.9) > 1e-9 {
		t.Fatalf("vendor: want 0.9, got %v", v)
	}
}
