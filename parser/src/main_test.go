package main

import (
	"math"
	"testing"
)

func TestParsePercent(t *testing.T) {
	for in, want := range map[string]float64{"98 %": 0.98, "98,5%": 0.985, "0.9": 0.9, " 100\u00a0% ": 1} {
		got, err := parsePercent(in)
		if err != nil || math.Abs(got-want) > 1e-9 {
			t.Fatalf("%q: want %v, got %v (%v)", in, want, got, err)
		}
	}
	for _, in := range []string{"", "n/a", "250 %", "-5"} {
		if _, err := parsePercent(in); err == nil {
			t.Fatalf("%q must be rejected", in)
		}
	}
}

func TestOpenData(t *testing.T) {
	power, satisfaction := openData(map[int]float64{0: 0.95, 1: 0.9}, 0.8)
	if power != 0.9 || satisfaction != 0.95 {
		t.Fatalf("got %v %v", power, satisfaction)
	}
	power, _ = openData(map[int]float64{0: 0.9}, 0.8)
	if math.Abs(power-0.9*0.8*1.2) > 1e-9 {
		t.Fatalf("missing store power must be estimated, got %v", power)
	}
}
