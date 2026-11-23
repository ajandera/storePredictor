// Package assistant exposes store data to LLMs: an MCP server with read-only
// tools and a chat loop that lets a local Ollama model call those tools.
package assistant

import (
	"context"
	"fmt"
	"main/repo"
	"main/utils"
	"os"
	"strconv"

	model "github.com/ajandera/sp_model"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const maxRows = 50

// NewServer builds an MCP server whose tools only see stores the account is permitted to read.
// A server is created per authenticated account, so tools never accept an account from the model.
func NewServer(m repo.Repository, i model.Influx, accountId string) *mcp.Server {
	t := &toolbox{m: m, i: i, accountId: accountId}
	s := mcp.NewServer(&mcp.Implementation{Name: "storepredictor", Version: "1.0.0"}, nil)

	mcp.AddTool(s, &mcp.Tool{Name: "list_stores",
		Description: "List the stores (id, url, country) the user can access. Call this first to find a store_id."}, t.listStores)
	mcp.AddTool(s, &mcp.Tool{Name: "get_store_stats",
		Description: "ALL-TIME totals (not per day) for one store: visitors, orders, revenue, conversion rate in percent and revenue per visitor."}, t.storeStats)
	mcp.AddTool(s, &mcp.Tool{Name: "top_products",
		Description: "Best selling products of one store with number of orders and sold quantity."}, t.topProducts)
	mcp.AddTool(s, &mcp.Tool{Name: "recent_orders",
		Description: "Orders of one store, newest page first (amount, currency, external order id)."}, t.recentOrders)
	mcp.AddTool(s, &mcp.Tool{Name: "predicted_orders",
		Description: "Predicted number of orders per day (d0 = today, d1 = tomorrow, ...) in a month window. from_months is how many months back the window starts, to_months where it ends (0 = now; use negative values for the future)."}, t.predictedOrders)
	mcp.AddTool(s, &mcp.Tool{Name: "predicted_visitors",
		Description: "Predicted number of visitors per day in a month window. from_months is how many months back the window starts, to_months where it ends (0 = now; use negative values for the future)."}, t.predictedVisitors)
	return s
}

type toolbox struct {
	m         repo.Repository
	i         model.Influx
	accountId string
}

// check validates the store id and that the account may read the store.
func (t *toolbox) check(storeId string) error {
	if !utils.IsValidUUID(storeId) || !t.m.IsPermitted(t.accountId, storeId) {
		return fmt.Errorf("store %q is not accessible", storeId)
	}
	return nil
}

func clamp(v, def, max int) int {
	if v <= 0 {
		return def
	}
	if v > max {
		return max
	}
	return v
}

type noInput struct{}

type storeInput struct {
	StoreID string `json:"store_id" jsonschema:"UUID of the store"`
}

type pageInput struct {
	StoreID string `json:"store_id" jsonschema:"UUID of the store"`
	Limit   int    `json:"limit,omitempty" jsonschema:"number of rows, default 10, max 50"`
	Offset  int    `json:"offset,omitempty" jsonschema:"rows to skip"`
}

type windowInput struct {
	StoreID    string `json:"store_id" jsonschema:"UUID of the store"`
	FromMonths int    `json:"from_months,omitempty" jsonschema:"window start, months back from now, default 1"`
	ToMonths   int    `json:"to_months,omitempty" jsonschema:"window end, months back from now (negative = future), default -1"`
}

type storeInfo struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	Country string `json:"country"`
	Offline bool   `json:"offline"`
}

type storesOutput struct {
	Stores []storeInfo `json:"stores"`
}

func (t *toolbox) listStores(_ context.Context, _ *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, storesOutput, error) {
	out := storesOutput{Stores: []storeInfo{}}
	// only non secret fields are exposed (no feeds, codes or access tokens)
	for _, s := range t.m.GetStoresByAccount(t.accountId) {
		out.Stores = append(out.Stores, storeInfo{ID: s.Id.String(), URL: s.Url, Country: s.CountryCode, Offline: s.Offline})
	}
	return nil, out, nil
}

type statsOutput struct {
	Visitors          float64 `json:"visitors"`
	Orders            float64 `json:"orders"`
	Revenue           float64 `json:"revenue"`
	ConversionRatePct float64 `json:"conversion_rate_percent"`
	RevenuePerVisitor float64 `json:"revenue_per_visitor"`
}

func (t *toolbox) storeStats(_ context.Context, _ *mcp.CallToolRequest, in storeInput) (*mcp.CallToolResult, statsOutput, error) {
	if err := t.check(in.StoreID); err != nil {
		return nil, statsOutput{}, err
	}
	out := statsOutput{
		Visitors: t.m.GetSumVisitors(in.StoreID),
		Orders:   t.m.GetNumberOrders(in.StoreID),
		Revenue:  t.m.GetSumOrder(in.StoreID),
	}
	if out.Visitors > 0 {
		out.ConversionRatePct = out.Orders / out.Visitors * 100
		out.RevenuePerVisitor = out.Revenue / out.Visitors
	}
	return nil, out, nil
}

type productInfo struct {
	Code     string  `json:"product_code"`
	Name     string  `json:"name"`
	Orders   int     `json:"orders"`
	Quantity int     `json:"quantity"`
	Average  float64 `json:"average"`
}

type productsOutput struct {
	Products []productInfo `json:"products"`
}

func (t *toolbox) topProducts(_ context.Context, _ *mcp.CallToolRequest, in pageInput) (*mcp.CallToolResult, productsOutput, error) {
	if err := t.check(in.StoreID); err != nil {
		return nil, productsOutput{}, err
	}
	rows := t.m.GetProducts(map[string]interface{}{"store_id": in.StoreID, "limit": clamp(in.Limit, 10, maxRows), "offset": max(in.Offset, 0)})
	out := productsOutput{Products: []productInfo{}}
	for _, p := range rows {
		out.Products = append(out.Products, productInfo{Code: p.ProductCode, Name: p.Name, Orders: p.Count, Quantity: p.Quantity, Average: p.Avg})
	}
	return nil, out, nil
}

type orderInfo struct {
	ID              string  `json:"id"`
	ExternalOrderID string  `json:"external_order_id"`
	Amount          float64 `json:"amount"`
	Currency        string  `json:"currency"`
	CreatedAt       string  `json:"created_at"`
}

type ordersOutput struct {
	Orders []orderInfo `json:"orders"`
}

func (t *toolbox) recentOrders(_ context.Context, _ *mcp.CallToolRequest, in pageInput) (*mcp.CallToolResult, ordersOutput, error) {
	if err := t.check(in.StoreID); err != nil {
		return nil, ordersOutput{}, err
	}
	rows := t.m.GetOrders(map[string]interface{}{"store_id": in.StoreID}, clamp(in.Limit, 10, maxRows), max(in.Offset, 0))
	out := ordersOutput{Orders: []orderInfo{}}
	for _, o := range rows {
		out.Orders = append(out.Orders, orderInfo{ID: o.Id, ExternalOrderID: o.ExternalOrderId, Amount: o.Amount,
			Currency: o.Currency, CreatedAt: o.CreatedAt.Format("2006-01-02 15:04")})
	}
	return nil, out, nil
}

type predictionPoint struct {
	Day   string `json:"day"`
	Value string `json:"value"`
	Date  string `json:"date"`
}

type predictionOutput struct {
	Points []predictionPoint `json:"points"`
}

func (t *toolbox) predictedOrders(ctx context.Context, _ *mcp.CallToolRequest, in windowInput) (*mcp.CallToolResult, predictionOutput, error) {
	out, err := t.prediction(in, "order")
	return nil, out, err
}

func (t *toolbox) predictedVisitors(ctx context.Context, _ *mcp.CallToolRequest, in windowInput) (*mcp.CallToolResult, predictionOutput, error) {
	out, err := t.prediction(in, "visitors")
	return nil, out, err
}

// prediction reads predicted values of a measurement. Only integers are put into the
// Flux query and the store id is a validated UUID, so the model cannot inject Flux.
func (t *toolbox) prediction(in windowInput, measurement string) (out predictionOutput, err error) {
	out = predictionOutput{Points: []predictionPoint{}}
	// the Influx client lives outside this package; never let it take the API process down
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("prediction data unavailable")
		}
	}()
	if cerr := t.check(in.StoreID); cerr != nil {
		return out, cerr
	}
	from, to := in.FromMonths, in.ToMonths
	if from == 0 && to == 0 {
		from, to = 1, -1
	}
	query := `from(bucket:"` + in.StoreID + `") |> range(start:-` + strconv.Itoa(from) + `mo, stop:` + strconv.Itoa(to) + `mo)` +
		` |> filter(fn: (r) => (r._measurement == "` + measurement + `" and r._field == "value"))`
	data, qerr := t.i.GetInfluxQuery(query, os.Getenv("INFLUX_ORGANIZATION"))
	if qerr != nil {
		return out, fmt.Errorf("prediction data unavailable: %w", qerr)
	}
	for data.Next() && len(out.Points) < 200 {
		out.Points = append(out.Points, predictionPoint{
			Day:   fmt.Sprint(data.Record().ValueByKey("daysToMeasurement")),
			Value: fmt.Sprint(data.Record().Value()),
			Date:  data.Record().Time().Format("2006-01-02"),
		})
	}
	return out, nil
}
