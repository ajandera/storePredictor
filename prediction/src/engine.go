package main

import (
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"math"
	"math/rand"
	"os"
	"storepredictor/prediction/models/cbhmm"
	"storepredictor/prediction/models/lp"
	"storepredictor/prediction/utils"
	"strconv"
	"time"

	"github.com/ajandera/sp_model/rdbsClientData"
	"github.com/ajandera/sp_model/rdbsClientInfo"
	"github.com/gonum/matrix/mat64"
	"gorm.io/gorm"
)

// prediction types sent in the message
const (
	All      = 0
	Cbhmm    = 1
	Products = 2
)

const (
	cbhmmLevel = 3
	// defaultHorizon is used when the store has no prediction window configured.
	defaultHorizon = 30
	// defaultHistoryDays of data used to fit the models (overridable by PREDICTION_HISTORY_DAYS).
	defaultHistoryDays = 91
	// minHistoryDays required to predict a store or a product.
	minHistoryDays = 7
	// maxSimulatedVisitors per day in the behaviour simulation; the simulated
	// conversion is a Monte Carlo estimate, so more samples do not change the level.
	maxSimulatedVisitors = 1000
)

var states = []string{"order", "order not completed", "no order"}

// Repository is the part of the data layer used by the prediction engine.
type Repository interface {
	GetStoreById(storeId string) rdbsClientInfo.Stores
	GetStoreWeights(storeId string) rdbsClientInfo.StoreWeights
	GetVisitorsForPredictionView(from string, to string, store string) []rdbsClientData.VisitorsByDay
	GetOrdersForPrediction(from string, to string, store string) []rdbsClientData.OrdersByDay
	GetSumOrdersForPrediction(params map[string]interface{}) float64
	GetAvgAmountForPrediction(params map[string]interface{}) float64
	GetOrdersCountByDate(condition map[string]interface{}) float64
	GetVisitorsCountByDate(condition map[string]interface{}) float64
	GetProducts(condition map[string]interface{}) []rdbsClientData.TopSellProduct
	GetOrdersForPredictionPerProductView(from string, to string, store string, productCode string) []rdbsClientData.OrdersByDay
	GetOrdersCountByDatePerProduct(condition map[string]interface{}) float64
	GetProduct(productCode string, storeId string) rdbsClientData.Product
	GetProductToStore(productCode string, storeId string) rdbsClientData.ProductToStore
	CreateProductToStore(productCode string, quantity int8, storeId string, dateToNeed time.Time, dateToOrder time.Time) rdbsClientData.ProductsToStore
	UpdateProductToStore(productCode string, storeId string, quantity int8, dateToNeed time.Time, dateToOrder time.Time) *gorm.DB
}

// Sink stores predicted series (InfluxDB).
type Sink interface {
	StoreData(measurement string, dayIndex string, value int, setAverageOrderAmount float64, time time.Time, bucket string, org string) (bool, error)
	Flush(bucket string, org string) (bool, error)
}

// Message is the prediction job received from RabbitMQ.
type Message struct {
	StoreId string
	D0      string
	Product string
	Type    int
	Plan    bool
	// Attempt counts deliveries of the job (0 for the first one).
	Attempt int
}

// PermanentError marks failures that will not succeed when retried.
type PermanentError struct{ Err error }

func (e PermanentError) Error() string { return e.Err.Error() }
func (e PermanentError) Unwrap() error { return e.Err }

func permanent(format string, a ...interface{}) error {
	return PermanentError{fmt.Errorf(format, a...)}
}

// IsPermanent reports whether err should not be retried.
func IsPermanent(err error) bool {
	var p PermanentError
	return errors.As(err, &p)
}

// historyDays returns the number of past days used to fit the models.
func historyDays() int {
	if v, err := strconv.Atoi(os.Getenv("PREDICTION_HISTORY_DAYS")); err == nil && v >= minHistoryDays {
		return v
	}
	return defaultHistoryDays
}

// seedFor returns a deterministic seed, so re-running a job gives the same prediction.
func seedFor(storeId string, d0 string) int64 {
	h := fnv.New64a()
	h.Write([]byte(storeId + "|" + d0))
	return int64(h.Sum64() & math.MaxInt64)
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func endOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, t.Location())
}

// calculate runs the prediction job for one store and stores the results.
func calculate(m Repository, sink Sink, org string, msg Message) error {
	t, err := time.Parse(time.RFC3339, msg.D0)
	if err != nil {
		return permanent("invalid d0 %q: %v", msg.D0, err)
	}
	if !utils.IsValidUUID(msg.StoreId) {
		return permanent("invalid store id %q", msg.StoreId)
	}
	store := m.GetStoreById(msg.StoreId)
	storeId := store.Id.String()
	if !utils.IsValidUUID(storeId) {
		return permanent("store %s not found", msg.StoreId)
	}

	horizon := int(store.Window)
	if horizon <= 0 {
		horizon = defaultHorizon
	}
	d0 := startOfDay(t)
	from := d0.AddDate(0, 0, -historyDays()).Format(time.RFC3339)
	to := msg.D0
	dayFrom, dayTo := d0.Format(time.RFC3339), endOfDay(t).Format(time.RFC3339)

	var visitors []float64
	totalVisitors := 0.0
	for _, v := range m.GetVisitorsForPredictionView(from, to, storeId) {
		visitors = append(visitors, float64(v.Visitors))
		totalVisitors += float64(v.Visitors)
	}
	if len(visitors) < minHistoryDays || totalVisitors == 0 {
		log.Printf("skip store %s: not enough data (%d days, %.0f visitors)", storeId, len(visitors), totalVisitors)
		return nil
	}

	var orders []float64
	totalOrders := 0.0
	for _, o := range m.GetOrdersForPrediction(from, to, storeId) {
		orders = append(orders, float64(o.Orders))
		totalOrders += float64(o.Orders)
	}
	conversion := totalOrders / totalVisitors

	predictVisitors := lp.Elp(horizon, lp.DefaultOrder, visitors)

	var predictedOrders []float64
	if msg.Plan {
		// free plan: simple autoregressive forecast of the order series
		predictedOrders = lp.Elp(horizon, lp.DefaultOrder, orders)
	} else if msg.Type == All || msg.Type == Cbhmm {
		rng := rand.New(rand.NewSource(seedFor(storeId, msg.D0)))
		previousOrders := m.GetSumOrdersForPrediction(map[string]interface{}{"store_id": store.Id, "created": msg.D0})
		predictedOrders = simulateOrders(rng, store, m.GetStoreWeights(storeId), predictVisitors, conversion, previousOrders)
	}

	w := &writer{sink: sink, bucket: storeId, org: org}
	if predictedOrders != nil {
		avg := m.GetAvgAmountForPrediction(map[string]interface{}{"store_id": store.Id})
		actual := int(m.GetOrdersCountByDate(map[string]interface{}{"from": dayFrom, "to": dayTo, "store_id": store.Id}))
		w.series("order", d0, actual, predictedOrders, avg)
	}
	actualVisitors := int(m.GetVisitorsCountByDate(map[string]interface{}{"from": dayFrom, "to": dayTo, "store_id": store.Id}))
	w.series("visitors", d0, actualVisitors, predictVisitors, 0)

	if (msg.Type == All || msg.Type == Products) && !msg.Plan {
		for _, p := range m.GetProducts(map[string]interface{}{"store_id": store.Id, "limit": 10000, "offset": 0}) {
			if msg.Product != "" && msg.Product != p.ProductCode {
				continue
			}
			predictProduct(m, w, store, p.ProductCode, from, to, d0, horizon)
		}
	}

	if _, err := sink.Flush(storeId, org); err != nil {
		w.fail(err)
	}
	if w.err != nil {
		return fmt.Errorf("store %s: %d of %d writes failed, first error: %w", storeId, w.failed, w.total, w.err)
	}
	return nil
}

// simulateOrders predicts daily orders with the customer behaviour model.
// The simulation gives the relative purchase probability of each day; the level is
// calibrated to the conversion rate observed in the history, so the forecast keeps
// the scale of real orders.
func simulateOrders(rng *rand.Rand, store rdbsClientInfo.Stores, w rdbsClientInfo.StoreWeights, predictVisitors []float64, conversion float64, previousOrders float64) []float64 {
	out := make([]float64, len(predictVisitors))
	if conversion <= 0 {
		return out
	}
	storeId := store.Id.String()
	emission, err := utils.ParseMatrix(w.ProbabilityWeights)
	if err != nil {
		log.Printf("store %s: invalid probability weights (%v), using uniform emissions", storeId, err)
		emission = mat64.NewDense(3, 3, []float64{1. / 3, 1. / 3, 1. / 3, 1. / 3, 1. / 3, 1. / 3, 1. / 3, 1. / 3, 1. / 3})
	}

	averageQ := 0.0
	if store.ProductSell > 0 {
		averageQ = previousOrders / float64(store.ProductSell)
	}
	margin := conversion * 100
	averageP := margin

	simulated := make([]float64, len(predictVisitors))
	used := make([]bool, len(predictVisitors))
	for d, dayVisitors := range predictVisitors {
		samples := int(math.Min(math.Round(dayVisitors), maxSimulatedVisitors))
		if samples <= 0 {
			continue
		}
		trust := 1 / dayVisitors
		orders := 0
		Qj := 1.0
		for v := 0; v < samples; v++ {
			Pj := priceOfProduct(rng, store.MinimalProductPrice, store.MaximalProductPrice)
			Pi := Pj * margin
			Q2 := 0.70 + 0.30*rng.Float64()        // quality index of competitor
			P2 := Pj * (0.95 + 0.10*rng.Float64()) // competitor price within +-5 %
			satisfaction := store.ActualCustomerSatisfaction - rng.Float64()/10

			vendor := cbhmm.Vendor(w.Beta, w.Gama, w.Delta, Pj, P2, store.ActualStorePower, Q2, storeId)
			if vendor == 0 {
				continue
			}
			psychology := cbhmm.Psychology(averageQ, averageP, Pj, Pi, Qj, float64(orders))
			loyalty := cbhmm.Loyalty(satisfaction, trust, store.PerceivedValue, w.A, w.B, w.C, w.D, w.E, storeId)

			tm := mat64.NewDense(3, 3, []float64{
				vendor, psychology, loyalty,
				vendor, psychology, loyalty,
				vendor, psychology, loyalty,
			})
			path, _, last := cbhmm.Cbhmm(rng, cbhmmLevel, tm, emission, states)
			observations := make([]int, 3)
			for i := range observations {
				observations[i] = utils.IndexOf(path[i], states)
			}
			read := cbhmm.Viterbi(observations, tm, emission)
			if last == states[0] && utils.Sum(read[1:3]) < 2 {
				orders++
				// a finished order increases the psychology effect in the store
				Qj++
			}
		}
		simulated[d] = float64(orders) / float64(samples)
		used[d] = true
	}

	mean, n := 0.0, 0
	for d, ok := range used {
		if ok {
			mean += simulated[d]
			n++
		}
	}
	if n > 0 {
		mean /= float64(n)
	}
	for d := range out {
		factor := 1.0
		if mean > 0 {
			factor = simulated[d] / mean
		}
		out[d] = predictVisitors[d] * conversion * factor
	}
	return out
}

// priceOfProduct draws a product price uniformly between min and max.
func priceOfProduct(rng *rand.Rand, min float64, max float64) float64 {
	if max <= min {
		return math.Max(min, 0)
	}
	return min + rng.Float64()*(max-min)
}

// predictProduct forecasts the demand of one product from its past sales and
// stores the replenishment recommendation.
func predictProduct(m Repository, w *writer, store rdbsClientInfo.Stores, productCode string, from string, to string, d0 time.Time, horizon int) {
	storeId := store.Id.String()
	rows := m.GetOrdersForPredictionPerProductView(from, to, storeId, productCode)

	// demand in units when the view provides quantities, otherwise number of orders
	useQuantity := false
	for _, r := range rows {
		if r.Quantity > 0 {
			useQuantity = true
			break
		}
	}
	demand := make([]float64, 0, len(rows))
	total := 0.0
	for _, r := range rows {
		v := float64(r.Orders)
		if useQuantity {
			v = float64(r.Quantity)
		}
		demand = append(demand, v)
		total += v
	}

	if len(demand) < minHistoryDays || total == 0 {
		// no sales: clear a stale recommendation, if there is one
		saveNeed(m, productCode, storeId, Need{DateToNeed: d0.AddDate(0, 0, horizon), DateToOrder: d0.AddDate(0, 0, horizon-DefaultLeadTimeDays)}, false)
		return
	}

	forecast := lp.Elp(horizon, lp.DefaultOrder, demand)
	actual := int(m.GetOrdersCountByDatePerProduct(map[string]interface{}{
		"from": d0.Format(time.RFC3339), "to": endOfDay(d0).Format(time.RFC3339),
		"store_id": store.Id, "product_code": productCode,
	}))
	w.series(productCode, d0, actual, forecast, 0)

	onHand := int(m.GetProduct(productCode, storeId).Quantity)
	saveNeed(m, productCode, storeId, replenishment(forecast, onHand, d0, DefaultLeadTimeDays), true)
}

// saveNeed stores the recommendation. New records are only created when something
// has to be ordered.
func saveNeed(m Repository, productCode string, storeId string, need Need, create bool) {
	if need.Quantity > math.MaxInt8 {
		log.Printf("product %s in store %s: need %d exceeds the int8 database column, stored as %d",
			productCode, storeId, need.Quantity, math.MaxInt8)
	}
	qty := clampInt8(need.Quantity)
	record := m.GetProductToStore(productCode, storeId)
	if utils.IsValidUUID(record.Id) {
		m.UpdateProductToStore(productCode, storeId, qty, need.DateToNeed, need.DateToOrder)
	} else if create && qty > 0 {
		m.CreateProductToStore(productCode, qty, storeId, need.DateToNeed, need.DateToOrder)
	}
}

// writer stores series into the sink and remembers failures.
type writer struct {
	sink          Sink
	bucket, org   string
	total, failed int
	err           error
}

func (w *writer) fail(err error) {
	w.failed++
	if w.err == nil {
		w.err = err
	}
}

// series writes the actual value of d0 ("d0") and the forecast for d0+1.. ("d01", "d02", ...).
func (w *writer) series(measurement string, d0 time.Time, actual int, forecast []float64, avg float64) {
	w.total++
	if _, err := w.sink.StoreData(measurement, "d0", actual, avg, d0, w.bucket, w.org); err != nil {
		w.fail(err)
	}
	for i, v := range forecast {
		w.total++
		day := startOfDay(d0.AddDate(0, 0, i+1))
		if _, err := w.sink.StoreData(measurement, fmt.Sprintf("d%02d", i+1), int(math.Round(v)), avg, day, w.bucket, w.org); err != nil {
			w.fail(err)
		}
	}
}
