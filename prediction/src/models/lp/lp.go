// Package lp implements linear prediction (autoregressive) forecasting.
package lp

import "math"

// DefaultOrder is the AR order used for daily series. Seven lags let the model
// pick up the weekly pattern typical for e-commerce traffic and sales.
const DefaultOrder = 7

// AutoCorr returns the biased autocorrelation estimate r[0..maxLag] of x.
// The biased estimator guarantees a positive semi-definite sequence, so the
// Levinson-Durbin recursion yields a stable AR model.
func AutoCorr(x []float64, maxLag int) []float64 {
	n := len(x)
	r := make([]float64, maxLag+1)
	if n == 0 {
		return r
	}
	for k := 0; k <= maxLag && k < n; k++ {
		s := 0.0
		for t := k; t < n; t++ {
			s += x[t] * x[t-k]
		}
		r[k] = s / float64(n)
	}
	return r
}

// LevinsonDurbin solves the Yule-Walker equations for autocorrelation r and
// returns prediction coefficients phi[1..order] (phi[0] is unused) such that
// x[t] ~ sum_j phi[j]*x[t-j], together with the final prediction error variance.
func LevinsonDurbin(r []float64, order int) ([]float64, float64) {
	phi := make([]float64, order+1)
	if len(r) == 0 || r[0] <= 0 {
		return phi, 0
	}
	e := r[0]
	prev := make([]float64, order+1)
	for k := 1; k <= order && k < len(r); k++ {
		acc := r[k]
		for j := 1; j < k; j++ {
			acc -= prev[j] * r[k-j]
		}
		kappa := acc / e
		phi[k] = kappa
		for j := 1; j < k; j++ {
			phi[j] = prev[j] - kappa*prev[k-j]
		}
		e *= 1 - kappa*kappa
		if e <= 0 {
			break
		}
		copy(prev, phi)
	}
	return phi, e
}

// Elp forecasts the next horizon values of series with an AR(order) model fitted
// on the mean-removed series. The order is reduced for short series. Forecasts
// are never negative. Series shorter than two points (or constant series) are
// forecast by their mean.
func Elp(horizon int, order int, series []float64) []float64 {
	if horizon <= 0 {
		return nil
	}
	out := make([]float64, horizon)
	n := len(series)
	if n == 0 {
		return out
	}

	mean := 0.0
	for _, v := range series {
		mean += v
	}
	mean /= float64(n)

	if order > n/2-1 {
		order = n/2 - 1
	}
	x := make([]float64, n, n+horizon)
	variance := 0.0
	for i, v := range series {
		x[i] = v - mean
		variance += x[i] * x[i]
	}
	if order < 1 || variance == 0 {
		for i := range out {
			out[i] = math.Max(mean, 0)
		}
		return out
	}

	phi, _ := LevinsonDurbin(AutoCorr(x, order), order)
	for h := 0; h < horizon; h++ {
		next := 0.0
		for j := 1; j <= order; j++ {
			next += phi[j] * x[len(x)-j]
		}
		x = append(x, next)
		out[h] = math.Max(mean+next, 0)
	}
	return out
}
