package endpoints_test

import (
	"main/endpoints"
	"main/repo"
	"net/http"
	"net/http/httptest"
	"testing"

	model "github.com/ajandera/sp_model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// influxCSV is an annotated CSV answer of the Influx query API.
const influxCSV = `#datatype,string,long,dateTime:RFC3339,dateTime:RFC3339,dateTime:RFC3339,double,string,string,string
#group,false,false,true,true,false,false,true,true,true
#default,_result,,,,,,,,
,result,table,_start,_stop,_time,_value,_field,_measurement,daysToMeasurement
,,0,2024-01-01T00:00:00Z,2024-02-01T00:00:00Z,2024-01-05T00:00:00Z,5,value,order,d0
,,0,2024-01-01T00:00:00Z,2024-02-01T00:00:00Z,2024-01-06T00:00:00Z,7,value,order,d0
,,0,2024-01-01T00:00:00Z,2024-02-01T00:00:00Z,2024-01-07T00:00:00Z,9,value,order,d1
,,1,2024-01-01T00:00:00Z,2024-02-01T00:00:00Z,2024-01-05T00:00:00Z,12.5,saoa,order,d0
,,1,2024-01-01T00:00:00Z,2024-02-01T00:00:00Z,2024-01-06T00:00:00Z,oops,saoa,order,d0
`

// newInflux starts a fake Influx server answering every query with body (or an error when body is empty).
func newInflux(t *testing.T, body string) model.Influx {
	t.Helper()
	t.Setenv("INFLUX_ORGANIZATION", "org")
	t.Setenv("JWT_SECRET", testSecret)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"code":"internal error","message":"boom"}`))
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return model.ClientPredictedDataInit(srv.URL, "token")
}

type influxHandler func(http.ResponseWriter, *http.Request, repo.Repository, model.Influx)

func callInflux(t *testing.T, f *fakeRepo, i model.Influx, h influxHandler, pattern, target, caller string) *httptest.ResponseRecorder {
	t.Helper()
	wrap := func(w http.ResponseWriter, r *http.Request, m repo.Repository) { h(w, r, m, i) }
	return call(t, f, wrap, pattern, http.MethodGet, target, caller, nil)
}

func TestPredictionEndpoints(t *testing.T) {
	storeId := newV4()
	caller := newV4()
	base := "/" + storeId + "/3/0"

	cases := []struct {
		name    string
		h       influxHandler
		pattern string
		target  string
	}{
		{"visitors", endpoints.GetPredictedVisitors, "/v/{storeId}/{from}/{to}", "/v" + base},
		{"visitors query", endpoints.GetPredictedVisitorsQuery, "/v/{storeId}/{from}/{to}", "/v" + base},
		{"orders", endpoints.GetPredictedOrders, "/o/{storeId}/{from}/{to}", "/o" + base},
		{"orders query", endpoints.GetPredictedOrdersQuery, "/o/{storeId}/{from}/{to}", "/o" + base},
		{"products", endpoints.GetPredictedProducts, "/p/{productCode}/{storeId}/{from}/{to}", "/p/ABC" + base},
		{"products query", endpoints.GetPredictedProductsQuery, "/p/{productCode}/{storeId}/{from}/{to}", "/p/ABC" + base},
	}

	for _, c := range cases {
		t.Run(c.name+" ok", func(t *testing.T) {
			f := newFakeRepo()
			f.permitAll()
			rec := callInflux(t, f, newInflux(t, influxCSV), c.h, c.pattern, c.target, caller)
			require.Equal(t, http.StatusOK, rec.Code)
			assert.Contains(t, rec.Body.String(), `"success":true`)
		})
		t.Run(c.name+" unauthenticated", func(t *testing.T) {
			f := newFakeRepo()
			f.permitAll()
			rec := callInflux(t, f, newInflux(t, influxCSV), c.h, c.pattern, c.target, "")
			assert.Equal(t, http.StatusUnauthorized, rec.Code)
		})
		t.Run(c.name+" forbidden", func(t *testing.T) {
			f := newFakeRepo()
			f.permitNone()
			rec := callInflux(t, f, newInflux(t, influxCSV), c.h, c.pattern, c.target, caller)
			assert.Equal(t, http.StatusForbidden, rec.Code)
		})
		t.Run(c.name+" influx error", func(t *testing.T) {
			f := newFakeRepo()
			f.permitAll()
			rec := callInflux(t, f, newInflux(t, ""), c.h, c.pattern, c.target, caller)
			if c.name == "visitors query" { // this handler tolerates Influx errors and returns an empty prediction
				assert.Contains(t, rec.Body.String(), `"prediction":null`)
				return
			}
			assert.NotContains(t, rec.Body.String(), `"success":true`)
		})
	}
}

func TestPredictedVisitorsQueryWithoutNumericFrom(t *testing.T) {
	storeId := newV4()
	f := newFakeRepo()
	f.permitAll()
	rec := callInflux(t, f, newInflux(t, influxCSV), endpoints.GetPredictedVisitorsQuery,
		"/v/{storeId}/{from}/{to}", "/v/"+storeId+"/2024-01-01/2024-02-01", newV4())
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"visitors"`)
	assert.NotNil(t, f.lastCall("GetVisitorsForPredictionView"))
}

func TestGetStats(t *testing.T) {
	storeId := newV4()

	t.Run("with visitors", func(t *testing.T) {
		f := newFakeRepo()
		f.permitAll()
		f.OnGetSumVisitors = func(string) float64 { return 200 }
		f.OnGetNumberOrders = func(string) float64 { return 10 }
		f.OnGetSumOrder = func(string) float64 { return 1000 }
		rec := callInflux(t, f, newInflux(t, influxCSV), endpoints.GetStats, "/s/{storeId}", "/s/"+storeId, newV4())
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"cr":5`)
		assert.Contains(t, rec.Body.String(), `"lead":5`)
		assert.Contains(t, rec.Body.String(), `"r2"`)
	})

	t.Run("without visitors", func(t *testing.T) {
		f := newFakeRepo()
		f.permitAll()
		rec := callInflux(t, f, newInflux(t, influxCSV), endpoints.GetStats, "/s/{storeId}", "/s/"+storeId, newV4())
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"cr":0`)
		assert.Contains(t, rec.Body.String(), `"lead":0`)
	})

	t.Run("forbidden", func(t *testing.T) {
		f := newFakeRepo()
		f.permitNone()
		rec := callInflux(t, f, newInflux(t, influxCSV), endpoints.GetStats, "/s/{storeId}", "/s/"+storeId, newV4())
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})
}

func TestOptionsRequestsReturnEarly(t *testing.T) {
	f := newFakeRepo()
	i := newInflux(t, influxCSV)
	for name, h := range map[string]influxHandler{
		"visitors":       endpoints.GetPredictedVisitors,
		"visitors query": endpoints.GetPredictedVisitorsQuery,
		"orders":         endpoints.GetPredictedOrders,
		"orders query":   endpoints.GetPredictedOrdersQuery,
		"products":       endpoints.GetPredictedProducts,
		"products query": endpoints.GetPredictedProductsQuery,
		"stats":          endpoints.GetStats,
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodOptions, "/x", nil)
			rec := httptest.NewRecorder()
			h(rec, req, f, i)
			assert.Empty(t, rec.Body.String())
		})
	}
}
