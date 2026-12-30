// Package cbhmm implements the customer behaviour hidden Markov model used to
// simulate whether a visitor finishes an order.
package cbhmm

import (
	"log"
	"math"
	"math/rand"

	"github.com/gonum/matrix/mat64"
)

// tiny replaces zero probabilities so log-space comparisons stay finite.
const tiny = 1e-12

// SampleIndex draws an index with probability proportional to weights.
// Negative weights count as zero; when all weights are zero the first index is returned.
func SampleIndex(rng *rand.Rand, weights []float64) int {
	total := 0.0
	for _, w := range weights {
		if w > 0 {
			total += w
		}
	}
	if total <= 0 {
		return 0
	}
	r := rng.Float64() * total
	for i, w := range weights {
		if w <= 0 {
			continue
		}
		if r < w {
			return i
		}
		r -= w
	}
	return len(weights) - 1
}

// at returns m[i][j], or tiny when the index is outside of the matrix or the value is not positive.
func at(m mat64.Matrix, i, j int) float64 {
	rows, cols := m.Dims()
	if i < 0 || j < 0 || i >= rows || j >= cols {
		return tiny
	}
	if v := m.At(i, j); v > 0 {
		return v
	}
	return tiny
}

// Cbhmm simulates iteration transitions of the Markov chain starting in states[0].
// It returns the visited path (iteration+1 states), the probability of the emitted
// path and the last state.
func Cbhmm(rng *rand.Rand, iteration int, transitionMatrix mat64.Matrix, emissionMatrix mat64.Matrix, states []string) ([]string, float64, string) {
	n, _ := transitionMatrix.Dims()
	if n > len(states) {
		n = len(states)
	}
	current := 0
	path := []string{states[current]}
	prob := 1.0
	row := make([]float64, n)
	for i := 0; i < iteration; i++ {
		for j := 0; j < n; j++ {
			row[j] = transitionMatrix.At(current, j)
		}
		next := SampleIndex(rng, row)
		prob *= at(emissionMatrix, current, next)
		current = next
		path = append(path, states[current])
	}
	return path, prob, states[current]
}

// Vendor sub-model: probability that the customer prefers this store over a competitor.
func Vendor(beta float64, gamma float64, delta float64, Px float64, Py float64, Qx float64, Qy float64, storeId string) float64 {
	if (beta + gamma + delta) > 1 {
		log.Println("Vendor condition for storeId: " + storeId + " not pass")
	}
	return (beta * heaviside(Px-Py)) + (gamma * heaviside(Qx-Qy)) + (delta * heaviside(Px-Py) * heaviside(Qx-Qy))
}

// Loyalty sub-model: probability based on satisfaction, trust and perceived value.
func Loyalty(satisfaction float64, trust float64, percieved float64, a float64, b float64, c float64, d float64, e float64, storeId string) float64 {
	if (c + a + e) > 1 {
		log.Println("Loyalty first weights condition for storeId: " + storeId + " not pass")
	}

	if (b + d) > 1 {
		log.Println("Loyalty second weights condition for storeId: " + storeId + " not pass")
	}

	pF := c*satisfaction + a*trust + e*percieved
	pC := b*trust + d*satisfaction
	if pC <= 0 {
		return clamp01(pF)
	}
	return clamp01((pF + pC) / pC)
}

// Psychology sub-model: effect of price and number of already finished orders.
func Psychology(averageQ float64, averageP float64, Pj float64, Pi float64, Qj float64, Qi float64) float64 {
	den1 := math.Max(Pj, averageP)
	den2 := math.Max(Qj, averageQ)
	if den1 <= 0 || den2 <= 0 {
		return 0
	}
	productsIndexes := math.Max(Pi, averageP) / den1
	qualityIndexes := math.Max(Qi, averageQ) / den2
	return clamp01(productsIndexes + qualityIndexes)
}

// Viterbi returns the most probable sequence of hidden states for the observations,
// using uniform initial probabilities, transition matrix Tm (states x states) and
// emission matrix Em (states x observations).
func Viterbi(observations []int, Tm mat64.Matrix, Em mat64.Matrix) []int {
	T := len(observations)
	if T == 0 {
		return nil
	}
	n, _ := Tm.Dims()
	if n == 0 {
		return make([]int, T)
	}
	logp := make([][]float64, T)
	back := make([][]int, T)
	for t := range logp {
		logp[t] = make([]float64, n)
		back[t] = make([]int, n)
	}
	for s := 0; s < n; s++ {
		logp[0][s] = math.Log(1/float64(n)) + math.Log(at(Em, s, observations[0]))
	}
	for t := 1; t < T; t++ {
		for s := 0; s < n; s++ {
			best, arg := math.Inf(-1), 0
			for p := 0; p < n; p++ {
				if v := logp[t-1][p] + math.Log(at(Tm, p, s)); v > best {
					best, arg = v, p
				}
			}
			logp[t][s] = best + math.Log(at(Em, s, observations[t]))
			back[t][s] = arg
		}
	}
	path := make([]int, T)
	best := math.Inf(-1)
	for s := 0; s < n; s++ {
		if logp[T-1][s] > best {
			best, path[T-1] = logp[T-1][s], s
		}
	}
	for t := T - 1; t > 0; t-- {
		path[t-1] = back[t][path[t]]
	}
	return path
}

func heaviside(number float64) float64 {
	if number > 0 {
		return 1
	}
	return 0
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	return math.Min(v, 1)
}
