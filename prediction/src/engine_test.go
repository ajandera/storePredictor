package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/ajandera/sp_model/rdbsClientData"
	"github.com/ajandera/sp_model/rdbsClientInfo"
	"github.com/google/uuid"
	"github.com/wagslane/go-rabbitmq"
	"gorm.io/gorm"
)

// ---- fakes ----

type point struct {
	measurement, index string
	value              int
	day                time.Time
	bucket, org        string
}

type fakeSink struct {
	points  []point
	flushed [][2]string
	failAll bool
}

func (s *fakeSink) StoreData(measurement string, dayIndex string, value int, _ float64, t time.Time, bucket string, org string) (bool, error) {
	if s.failAll {
		return false, errors.New("influx down")
	}
	s.points = append(s.points, point{measurement, dayIndex, value, t, bucket, org})
	return true, nil
}

func (s *fakeSink) Flush(bucket string, org string) (bool, error) {
	s.flushed = append(s.flushed, [2]string{bucket, org})
	return true, nil
}

func (s *fakeSink) series(measurement string) map[string]int {
	out := map[string]int{}
	for _, p := range s.points {
		if p.measurement == measurement {
			out[p.index] = p.value
		}
	}
	return out
}

type need struct {
	qty         int8
	need, order time.Time
}

type fakeRepo struct {
	store         rdbsClientInfo.Stores
	weights       rdbsClientInfo.StoreWeights
	visitors      []rdbsClientData.VisitorsByDay
	orders        []rdbsClientData.OrdersByDay
	products      []rdbsClientData.TopSellProduct
	productOrders map[string][]rdbsClientData.OrdersByDay
	stock         map[string]int8
	existing      map[string]bool
	created       map[string]need
	updated       map[string]need
}

func newFakeRepo(days int, visitorsPerDay, ordersPerDay int) *fakeRepo {
	f := &fakeRepo{
		store: rdbsClientInfo.Stores{Id: uuid.New(), Window: 10, MinimalProductPrice: 100, MaximalProductPrice: 500,
			ActualStorePower: 0.9, ActualCustomerSatisfaction: 0.9, PerceivedValue: 0.8, ProductSell: 10},
		weights: rdbsClientInfo.StoreWeights{Beta: 0.3, Gama: 0.3, Delta: 0.3, A: 0.3, B: 0.4, C: 0.3, D: 0.4, E: 0.3,
			ProbabilityWeights: "[0.5 0.3 0.2; 0.3 0.4 0.3; 0.2 0.3 0.5]"},
		productOrders: map[string][]rdbsClientData.OrdersByDay{},
		stock:         map[string]int8{},
		existing:      map[string]bool{},
		created:       map[string]need{},
		updated:       map[string]need{},
	}
	for i := 0; i < days; i++ {
		f.visitors = append(f.visitors, rdbsClientData.VisitorsByDay{Visitors: visitorsPerDay})
		f.orders = append(f.orders, rdbsClientData.OrdersByDay{Orders: ordersPerDay})
	}
	return f
}

func (f *fakeRepo) GetStoreById(id string) rdbsClientInfo.Stores {
	if id == f.store.Id.String() {
		return f.store
	}
	return rdbsClientInfo.Stores{}
}
func (f *fakeRepo) GetStoreWeights(string) rdbsClientInfo.StoreWeights { return f.weights }
func (f *fakeRepo) GetVisitorsForPredictionView(_, _, _ string) []rdbsClientData.VisitorsByDay {
	return f.visitors
}
func (f *fakeRepo) GetOrdersForPrediction(_, _, _ string) []rdbsClientData.OrdersByDay {
	return f.orders
}
func (f *fakeRepo) GetSumOrdersForPrediction(map[string]interface{}) float64 { return 500 }
func (f *fakeRepo) GetAvgAmountForPrediction(map[string]interface{}) float64 { return 42 }
func (f *fakeRepo) GetOrdersCountByDate(map[string]interface{}) float64      { return 7 }
func (f *fakeRepo) GetVisitorsCountByDate(map[string]interface{}) float64    { return 99 }
func (f *fakeRepo) GetProducts(map[string]interface{}) []rdbsClientData.TopSellProduct {
	return f.products
}
func (f *fakeRepo) GetOrdersForPredictionPerProductView(_, _, _ string, code string) []rdbsClientData.OrdersByDay {
	return f.productOrders[code]
}
func (f *fakeRepo) GetOrdersCountByDatePerProduct(map[string]interface{}) float64 { return 3 }
func (f *fakeRepo) GetProduct(code string, _ string) rdbsClientData.Product {
	return rdbsClientData.Product{ProductCode: code, Quantity: f.stock[code]}
}
func (f *fakeRepo) GetProductToStore(code string, _ string) rdbsClientData.ProductToStore {
	if f.existing[code] {
		return rdbsClientData.ProductToStore{Id: uuid.New().String(), ProductCode: code}
	}
	return rdbsClientData.ProductToStore{}
}
func (f *fakeRepo) CreateProductToStore(code string, q int8, _ string, n time.Time, o time.Time) rdbsClientData.ProductsToStore {
	f.created[code] = need{q, n, o}
	return rdbsClientData.ProductsToStore{}
}
func (f *fakeRepo) UpdateProductToStore(code string, _ string, q int8, n time.Time, o time.Time) *gorm.DB {
	f.updated[code] = need{q, n, o}
	return nil
}

const d0 = "2026-12-01T00:00:00Z"

func msgFor(f *fakeRepo) Message {
	return Message{StoreId: f.store.Id.String(), D0: d0, Type: All}
}

// ---- calculate ----

func TestCalculateWritesForecastsWithCalibratedLevel(t *testing.T) {
	f := newFakeRepo(28, 1000, 20) // conversion 2 %
	sink := &fakeSink{}
	if err := calculate(f, sink, "org", msgFor(f)); err != nil {
		t.Fatal(err)
	}

	orders := sink.series("order")
	visitors := sink.series("visitors")
	if len(orders) != 11 || len(visitors) != 11 {
		t.Fatalf("want d0 + 10 forecast days, got %d orders and %d visitors", len(orders), len(visitors))
	}
	if orders["d0"] != 7 || visitors["d0"] != 99 {
		t.Fatalf("d0 must hold the actual values, got orders %d visitors %d", orders["d0"], visitors["d0"])
	}
	if visitors["d01"] != 1000 {
		t.Fatalf("constant traffic must forecast 1000 visitors, got %d", visitors["d01"])
	}
	// the behaviour model only shapes days; the level stays at the observed conversion
	sum := 0
	for i := 1; i <= 10; i++ {
		sum += orders[fmt.Sprintf("d%02d", i)]
	}
	if avg := float64(sum) / 10; avg < 15 || avg > 25 {
		t.Fatalf("average forecast %.1f orders/day, want about 20 (2 %% of 1000 visitors)", avg)
	}
	for _, p := range sink.points {
		if p.bucket != f.store.Id.String() || p.org != "org" {
			t.Fatalf("written to wrong bucket/org: %+v", p)
		}
	}
	if len(sink.flushed) != 1 || sink.flushed[0] != [2]string{f.store.Id.String(), "org"} {
		t.Fatalf("flush must use (bucket=store, org), got %v", sink.flushed)
	}
}

func TestCalculateIsDeterministic(t *testing.T) {
	f := newFakeRepo(28, 300, 9)
	a, b := &fakeSink{}, &fakeSink{}
	if err := calculate(f, a, "org", msgFor(f)); err != nil {
		t.Fatal(err)
	}
	if err := calculate(f, b, "org", msgFor(f)); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(a.points) != fmt.Sprint(b.points) {
		t.Fatal("the same job must produce the same prediction")
	}
}

func TestCalculateNewStoreWithoutOrdersPredictsZeroOrders(t *testing.T) {
	f := newFakeRepo(28, 500, 0)
	sink := &fakeSink{}
	if err := calculate(f, sink, "org", msgFor(f)); err != nil {
		t.Fatal(err)
	}
	for k, v := range sink.series("order") {
		if k != "d0" && v != 0 {
			t.Fatalf("store without orders must not get invented orders, %s=%d", k, v)
		}
	}
}

func TestCalculatePlanUsesOrderHistory(t *testing.T) {
	f := newFakeRepo(28, 1000, 12)
	msg := msgFor(f)
	msg.Plan = true
	f.products = []rdbsClientData.TopSellProduct{{ProductCode: "SKU"}}
	sink := &fakeSink{}
	if err := calculate(f, sink, "org", msg); err != nil {
		t.Fatal(err)
	}
	if got := sink.series("order")["d01"]; got != 12 {
		t.Fatalf("free plan must forecast from orders (12/day), got %d", got)
	}
	if len(sink.series("SKU")) != 0 {
		t.Fatal("free plan must not predict products")
	}
}

func TestCalculateSkipsStoreWithLittleData(t *testing.T) {
	f := newFakeRepo(5, 100, 1)
	sink := &fakeSink{}
	if err := calculate(f, sink, "org", msgFor(f)); err != nil {
		t.Fatal(err)
	}
	if len(sink.points) != 0 {
		t.Fatal("nothing should be written without enough history")
	}
}

func TestCalculatePermanentErrors(t *testing.T) {
	f := newFakeRepo(28, 100, 1)
	for name, msg := range map[string]Message{
		"bad date":      {StoreId: f.store.Id.String(), D0: "yesterday"},
		"bad store id":  {StoreId: "x", D0: d0},
		"unknown store": {StoreId: uuid.New().String(), D0: d0},
	} {
		if err := calculate(f, &fakeSink{}, "org", msg); !IsPermanent(err) {
			t.Fatalf("%s: want permanent error, got %v", name, err)
		}
	}
}

func TestCalculateReportsWriteFailures(t *testing.T) {
	f := newFakeRepo(28, 100, 2)
	err := calculate(f, &fakeSink{failAll: true}, "org", msgFor(f))
	if err == nil || IsPermanent(err) {
		t.Fatalf("influx failures must be a retryable error, got %v", err)
	}
}

func TestCalculateProductNeeds(t *testing.T) {
	f := newFakeRepo(28, 1000, 20)
	f.products = []rdbsClientData.TopSellProduct{{ProductCode: "FAST"}, {ProductCode: "STOCKED"}, {ProductCode: "DEAD"}, {ProductCode: "OLD"}}
	for i := 0; i < 28; i++ {
		f.productOrders["FAST"] = append(f.productOrders["FAST"], rdbsClientData.OrdersByDay{Orders: 2, Quantity: 5})
		f.productOrders["STOCKED"] = append(f.productOrders["STOCKED"], rdbsClientData.OrdersByDay{Orders: 1})
	}
	f.stock["FAST"] = 12     // 5 units/day -> runs out on day 3
	f.stock["STOCKED"] = 100 // 1/day for 10 days -> enough
	f.existing["OLD"] = true // no sales any more -> stale need cleared

	sink := &fakeSink{}
	if err := calculate(f, sink, "org", msgFor(f)); err != nil {
		t.Fatal(err)
	}

	fast, ok := f.created["FAST"]
	if !ok {
		t.Fatal("need for FAST not created")
	}
	if fast.qty != 38 { // 10 days * 5 units - 12 in stock
		t.Fatalf("FAST: want quantity 38, got %d", fast.qty)
	}
	day3 := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	if !fast.need.Equal(day3) || !fast.order.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("FAST: want need %v and order today, got %v / %v", day3, fast.need, fast.order)
	}
	if sink.series("FAST")["d01"] != 5 {
		t.Fatalf("product demand must be forecast in units, got %v", sink.series("FAST"))
	}
	if _, ok := f.created["STOCKED"]; ok {
		t.Fatal("no need must be created when stock covers the horizon")
	}
	if _, ok := f.created["DEAD"]; ok {
		t.Fatal("product without sales must not get a need")
	}
	if old, ok := f.updated["OLD"]; !ok || old.qty != 0 {
		t.Fatalf("stale need must be reset to 0, got %+v (updated=%v)", old, ok)
	}
}

// ---- replenishment ----

func TestReplenishment(t *testing.T) {
	start := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	n := replenishment([]float64{4, 4, 4, 4, 4}, 10, start, 3)
	if n.Quantity != 10 || !n.DateToNeed.Equal(time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("unexpected need %+v", n)
	}
	if !n.DateToOrder.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("order date before today must be moved to today, got %v", n.DateToOrder)
	}
	n = replenishment([]float64{1, 1, 1, 1, 1, 1, 1, 1, 1, 1}, 5, start, 2)
	if n.Quantity != 5 || n.DateToNeed.Day() != 7 || n.DateToOrder.Day() != 5 {
		t.Fatalf("unexpected need %+v", n)
	}
	if n = replenishment([]float64{1, 1}, 50, start, 3); n.Quantity != 0 {
		t.Fatalf("enough stock must need nothing, got %+v", n)
	}
	if clampInt8(300) != 127 || clampInt8(-300) != -128 || clampInt8(5) != 5 {
		t.Fatal("clampInt8 wrong")
	}
}

// ---- message processing ----

func TestProcess(t *testing.T) {
	ok := func(Message) error { return nil }
	transient := func(Message) error { return errors.New("db timeout") }
	broken := func(Message) error { return permanent("bad") }
	panics := func(Message) error { panic("boom") }
	noWait := func(int) {}

	var republished []Message
	republish := func(b []byte) error {
		var m Message
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		republished = append(republished, m)
		return nil
	}

	body := []byte(`{"storeId":"s","d0":"` + d0 + `"}`)
	if process(body, ok, republish, noWait) != rabbitmq.Ack {
		t.Fatal("success must ack")
	}
	if process([]byte("{bad"), ok, republish, noWait) != rabbitmq.NackDiscard {
		t.Fatal("invalid json must be discarded")
	}
	if process(body, broken, republish, noWait) != rabbitmq.NackDiscard {
		t.Fatal("permanent error must be discarded")
	}
	if process(body, transient, republish, noWait) != rabbitmq.Ack || len(republished) != 1 || republished[0].Attempt != 1 || republished[0].StoreId != "s" {
		t.Fatalf("transient error must be re-published with attempt 1, got %+v", republished)
	}
	if process(body, panics, republish, noWait) != rabbitmq.Ack || len(republished) != 2 {
		t.Fatal("panic must be recovered and retried")
	}
	last := []byte(`{"storeId":"s","d0":"` + d0 + `","attempt":2}`)
	if process(last, transient, republish, noWait) != rabbitmq.NackDiscard || len(republished) != 2 {
		t.Fatal("job must be dropped after maxAttempts")
	}
	failingPublish := func([]byte) error { return errors.New("rabbit down") }
	if process(body, transient, failingPublish, noWait) != rabbitmq.NackRequeue {
		t.Fatal("failed re-publish must requeue the original message")
	}
}
