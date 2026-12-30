package main

import (
	"math"
	"time"
)

// DefaultLeadTimeDays is used until suppliers carry their own lead time.
const DefaultLeadTimeDays = 3

// Need is the replenishment recommendation for one product.
type Need struct {
	// Quantity to order to cover the forecast horizon (0 when stock is sufficient).
	Quantity int
	// DateToNeed is the day stock is expected to run out (end of horizon when it does not).
	DateToNeed time.Time
	// DateToOrder is the latest day to place the order (DateToNeed minus lead time, not before d0).
	DateToOrder time.Time
}

// replenishment computes when the product runs out and how much to order.
// demand[i] is the forecast for day d0+i+1, onHand the current stock.
func replenishment(demand []float64, onHand int, d0 time.Time, leadTimeDays int) Need {
	day := func(offset int) time.Time {
		t := d0.AddDate(0, 0, offset)
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	}
	stock := math.Max(float64(onHand), 0)
	total, cumulative := 0.0, 0.0
	stockout := -1
	for i, d := range demand {
		d = math.Max(d, 0)
		total += d
		cumulative += d
		if stockout < 0 && cumulative > stock {
			stockout = i + 1
		}
	}

	need := Need{DateToNeed: day(len(demand))}
	if stockout > 0 {
		need.DateToNeed = day(stockout)
		need.Quantity = int(math.Ceil(total - stock))
	}
	need.DateToOrder = need.DateToNeed.AddDate(0, 0, -leadTimeDays)
	if today := day(0); need.DateToOrder.Before(today) {
		need.DateToOrder = today
	}
	return need
}

// clampInt8 limits v to the int8 range used by the current database schema.
func clampInt8(v int) int8 {
	if v > math.MaxInt8 {
		return math.MaxInt8
	}
	if v < math.MinInt8 {
		return math.MinInt8
	}
	return int8(v)
}
