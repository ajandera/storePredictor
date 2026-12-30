package endpoints

import (
	"fmt"
	"log"
	"main/repo"
	"main/utils"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	model "github.com/ajandera/sp_model"
	"github.com/bitly/go-simplejson"
	"github.com/gorilla/mux"
)

// InfluxResponse struct to store response from influx client
type InfluxResponse struct {
	Index string
	Val   string
	Date  string
}

// GetPredictedVisitors function to handle API requests to get predicted visitors

// GET
// @tags Prediction
// @Summary Endpoint to get predicted visitors
// @Description Endpoint to get predicted visitors
// @Accept  json
// @Produce  json
// @Success 200 {object} utils.ResPrediction
// @Router /prediction/visitors/{storeId}/{from}/{to}  [get]
func GetPredictedVisitors(w http.ResponseWriter, r *http.Request, m repo.Repository, i model.Influx) {
	utils.SetupCORS(&w, r)
	if (*r).Method == "OPTIONS" {
		return
	}

	vars := mux.Vars(r)
	storeId := vars["storeId"]
	from, to, validRange := fluxRange(vars["from"], vars["to"])
	if !validRange {
		utils.WriteJSONError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	if isAuthorized(w, r, m, storeId) == true {
		// load data from influx
		query := `from(bucket:"` + storeId + `") 
				|> range(start:-` + from + `mo, stop:` + to + `mo)
				|> filter(fn: (r) => (r._measurement == "visitors" and r._field == "value"))`
		data, err := i.GetInfluxData(query, os.Getenv("INFLUX_ORGANIZATION"))
		if err != nil {
			log.Print(err.Error())
			return
		}
		// prepare data to response
		response := simplejson.New()
		response.Set("success", true)
		response.Set("prediction", data)

		payload, err := response.MarshalJSON()
		if err != nil {
			log.Print(err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(payload)
	}
}

// GetPredictedVisitorsQuery function to handle API requests to get predicted visitors raw data

// GET
// @tags Prediction
// @Summary Endpoint to get predicted visitors raw data
// @Description Endpoint to get predicted visitors raw data
// @Accept  json
// @Produce  json
// @Success 200 {object} utils.ResPrediction
// @Router /prediction/query/visitors/{storeId}/{from}/{to}  [get]
func GetPredictedVisitorsQuery(w http.ResponseWriter, r *http.Request, m repo.Repository, i model.Influx) {
	utils.SetupCORS(&w, r)
	if (*r).Method == "OPTIONS" {
		return
	}

	vars := mux.Vars(r)
	storeId := vars["storeId"]
	// month offsets are used for Influx, dates for the visitors view in the database
	from, to, validRange := fluxRange(vars["from"], vars["to"])
	if !validRange && isDate(vars["from"]) && isDate(vars["to"]) {
		from, to, validRange = vars["from"], vars["to"], true
	}
	if !validRange {
		utils.WriteJSONError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	if isAuthorized(w, r, m, storeId) == true {
		response := simplejson.New()
		response.Set("success", true)
		if _, errFrom := strconv.Atoi(from); errFrom == nil {
			query := `from(bucket:"` + storeId + `") 
				|> range(start:-` + from + `mo, stop:` + to + `mo)
				|> filter(fn: (r) => (r._measurement == "visitors" and r._field == "value"))`
			data, errInf := i.GetInfluxQuery(query, os.Getenv("INFLUX_ORGANIZATION"))
			var influxResponse []InfluxResponse
			if errInf == nil && data != nil {
				for data.Next() {
					influxResponse = append(influxResponse, InfluxResponse{
						fmt.Sprint(data.Record().ValueByKey("daysToMeasurement")),
						fmt.Sprint(data.Record().Value()),
						data.Record().Time().String()})
				}
			}
			response.Set("prediction", influxResponse)
		} else {
			visitors := m.GetVisitorsForPredictionView(from, to, storeId)
			response.Set("visitors", visitors)
		}

		payload, err := response.MarshalJSON()
		if err != nil {
			log.Println("Marshall response: " + err.Error())
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(payload)
	}
}

// GetPredictedOrders function to handle API requests to get predicted orders

// GET
// @tags Prediction
// @Summary Endpoint to get predicted orders
// @Description Endpoint to get predicted orders
// @Accept  json
// @Produce  json
// @Success 200 {object} utils.ResPrediction
// @Router /prediction/orders/{storeId}/{from}/{to}  [get]
func GetPredictedOrders(w http.ResponseWriter, r *http.Request, m repo.Repository, i model.Influx) {
	utils.SetupCORS(&w, r)
	if (*r).Method == "OPTIONS" {
		return
	}

	vars := mux.Vars(r)
	storeId := vars["storeId"]
	from, to, validRange := fluxRange(vars["from"], vars["to"])
	if !validRange {
		utils.WriteJSONError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	if isAuthorized(w, r, m, storeId) == true {
		// load data from influx
		query := `from(bucket:"` + storeId + `") 
				|> range(start:-` + from + `mo, stop:` + to + `mo)  
				|> filter(fn: (r) => (r._measurement == "order" and (r._field == "value" or r._field == "saoa")))`
		data, errInf := i.GetInfluxData(query, os.Getenv("INFLUX_ORGANIZATION"))
		if errInf != nil {
			log.Print(errInf.Error())
			return
		}
		// prepare data to response
		response := simplejson.New()
		response.Set("success", true)
		response.Set("prediction", data)

		payload, err := response.MarshalJSON()
		if err != nil {
			log.Print(err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(payload)
	}
}

// GetPredictedOrdersQuery function to handle API requests to get predicted orders raw data

// GET
// @tags Prediction
// @Summary Endpoint to get predicted orders raw data
// @Description Endpoint to get predicted orders raw data
// @Accept  json
// @Produce  json
// @Success 200 {object} utils.ResPrediction
// @Router /prediction/query/orders/{storeId}/{from}/{to}  [get]
func GetPredictedOrdersQuery(w http.ResponseWriter, r *http.Request, m repo.Repository, i model.Influx) {
	utils.SetupCORS(&w, r)
	if (*r).Method == "OPTIONS" {
		return
	}

	vars := mux.Vars(r)
	storeId := vars["storeId"]
	from, to, validRange := fluxRange(vars["from"], vars["to"])
	if !validRange {
		utils.WriteJSONError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	if isAuthorized(w, r, m, storeId) == true {
		// load data from influx
		query := `from(bucket:"` + storeId + `") 
				|> range(start:-` + from + `mo, stop:` + to + `mo)  
				|> filter(fn: (r) => (r._measurement == "order" and (r._field == "value" or r._field == "saoa")))`
		data, errInf := i.GetInfluxQuery(query, os.Getenv("INFLUX_ORGANIZATION"))
		if errInf != nil {
			log.Print(errInf.Error())
			return
		}

		// Iterate over query response
		var influxResponse []InfluxResponse
		var saoa float64 = 0.0
		var counter float64 = 0.0
		for data.Next() {
			// Notice when group key has changed
			if data.TableChanged() {
				//fmt.Printf("table: %s\n", data.TableMetadata().String())
			}
			// Access data
			if data.Record().Field() == "value" {
				influxResponse = append(influxResponse, InfluxResponse{
					fmt.Sprint(data.Record().ValueByKey("daysToMeasurement")),
					fmt.Sprint(data.Record().Value()),
					data.Record().Time().String()})
			} else {
				avg, e := strconv.ParseFloat(fmt.Sprint(data.Record().Value()), 64)
				if e != nil {
					fmt.Println(e.Error())
				}
				saoa += avg
				counter++
			}
		}

		// prepare data to response
		response := simplejson.New()
		response.Set("success", true)
		response.Set("prediction", influxResponse)
		response.Set("saoa", saoa/counter)

		payload, err := response.MarshalJSON()
		if err != nil {
			log.Print(err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(payload)
	}
}

// GetPredictedProducts function to handle API requests to get predicted products

// GET
// @tags Prediction
// @Summary Endpoint to get predicted products
// @Description Endpoint to get predicted products
// @Accept  json
// @Produce  json
// @Success 200 {object} utils.ResPrediction
// @Router /prediction/products/{productCode}/{storeId}/{from}/{to}  [get]
func GetPredictedProducts(w http.ResponseWriter, r *http.Request, m repo.Repository, i model.Influx) {
	utils.SetupCORS(&w, r)
	if (*r).Method == "OPTIONS" {
		return
	}

	vars := mux.Vars(r)
	storeId := vars["storeId"]
	productCode := vars["productCode"]
	from, to, validRange := fluxRange(vars["from"], vars["to"])
	if !validRange {
		utils.WriteJSONError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	if isAuthorized(w, r, m, storeId) == true {
		// load data from influx
		query := `from(bucket:"` + storeId + `") 
				|> range(start:-` + from + `mo, stop:` + to + `mo)  
				|> filter(fn: (r) => (r._measurement == ` + fluxString(productCode) + ` and (r._field == "value")))`
		data, errInf := i.GetInfluxData(query, os.Getenv("INFLUX_ORGANIZATION"))
		if errInf != nil {
			log.Print(errInf.Error())
			return
		}
		// prepare data to response
		response := simplejson.New()
		response.Set("success", true)
		response.Set("prediction", data)

		payload, err := response.MarshalJSON()
		if err != nil {
			log.Print(err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(payload)
	}
}

// GetPredictedProductsQuery function to handle API requests to get product prediction raw data

// GET
// @tags Prediction
// @Summary Endpoint to to get product prediction raw data
// @Description Endpoint to get product prediction raw data
// @Accept  json
// @Produce  json
// @Success 200 {object} utils.ResPrediction
// @Router /prediction/query/products/{productCode}/{storeId}/{from}/{to}  [get]
func GetPredictedProductsQuery(w http.ResponseWriter, r *http.Request, m repo.Repository, i model.Influx) {
	utils.SetupCORS(&w, r)
	if (*r).Method == "OPTIONS" {
		return
	}

	vars := mux.Vars(r)
	storeId := vars["storeId"]
	productCode := vars["productCode"]
	from, to, validRange := fluxRange(vars["from"], vars["to"])
	if !validRange {
		utils.WriteJSONError(w, http.StatusBadRequest, "Invalid range")
		return
	}

	if isAuthorized(w, r, m, storeId) == true {
		// load data from influx
		query := `from(bucket:"` + storeId + `") 
				|> range(start:-` + from + `mo, stop:` + to + `mo)  
				|> filter(fn: (r) => (r._measurement == ` + fluxString(productCode) + ` and (r._field == "value")))`
		data, errInf := i.GetInfluxQuery(query, os.Getenv("INFLUX_ORGANIZATION"))
		if errInf != nil {
			log.Print(errInf.Error())
			return
		}

		// Iterate over query response
		var influxResponse []InfluxResponse
		for data.Next() {
			// Notice when group key has changed
			if data.TableChanged() {
				//fmt.Printf("table: %s\n", data.TableMetadata().String())
			}
			// Access data
			influxResponse = append(influxResponse, InfluxResponse{
				fmt.Sprint(data.Record().ValueByKey("daysToMeasurement")),
				fmt.Sprint(data.Record().Value()),
				data.Record().Time().String()})
		}

		// prepare data to response
		response := simplejson.New()
		response.Set("success", true)
		response.Set("prediction", influxResponse)

		payload, err := response.MarshalJSON()
		if err != nil {
			log.Print(err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(payload)
	}
}

// GetStats function to handle API requests to get stats

// GET
// @tags Prediction
// @Summary Endpoint to get stats
// @Description Endpoint to get stats
// @Accept  json
// @Produce  json
// @Success 200 {object} utils.ResPrediction
// @Router /stats/{storeId}  [get]
func GetStats(w http.ResponseWriter, r *http.Request, m repo.Repository, i model.Influx) {
	utils.SetupCORS(&w, r)
	if (*r).Method == "OPTIONS" {
		return
	}

	vars := mux.Vars(r)
	storeId := vars["storeId"]
	if isAuthorized(w, r, m, storeId) == true {
		visitors := m.GetSumVisitors(storeId)
		orders := m.GetNumberOrders(storeId)
		ordersSum := m.GetSumOrder(storeId)
		var cr float64
		var lead float64

		if visitors > 0 {
			cr = (orders / visitors) * 100.00
			lead = ordersSum / visitors
		} else {
			cr = 0.00
			lead = 0.00
		}

		// prepare data to response
		response := simplejson.New()
		response.Set("success", true)
		response.Set("cr", cr)
		response.Set("lead", lead)
		response.Set("r2", GetPredictionR2(storeId, m, i))

		payload, err := response.MarshalJSON()
		if err != nil {
			log.Print(err.Error())
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(payload)
	}
}

// GetPredictionR2 function to calculate r-square of the one day ahead order forecast
// over the last 3 months: every actual value ("d0") is compared with the forecast made
// the day before for the same date ("d01").
func GetPredictionR2(storeId string, m repo.Repository, i model.Influx) float64 {
	query := `from(bucket:"` + storeId + `") |> range(start:-3mo, stop:0mo)  |> filter(fn: (r) => (r._measurement == "order" and r._field == "value"))`
	data, err := i.GetInfluxQuery(query, os.Getenv("INFLUX_ORGANIZATION"))
	if err != nil || data == nil {
		log.Println("r2 query:", err)
		return 0
	}
	actual := map[string]float64{}
	predicted := map[string]float64{}
	for data.Next() {
		v, errV := strconv.ParseFloat(fmt.Sprint(data.Record().Value()), 64)
		if errV != nil {
			continue
		}
		day := data.Record().Time().UTC().Format("2006-01-02")
		switch fmt.Sprint(data.Record().ValueByKey("daysToMeasurement")) {
		case "d0":
			actual[day] = v
		case "d01":
			predicted[day] = v
		}
	}
	var a, p []float64
	for day, v := range actual {
		if f, ok := predicted[day]; ok {
			a = append(a, v)
			p = append(p, f)
		}
	}
	return rSquared(a, p)
}

// rSquared returns the coefficient of determination of predictions p for actual values a.
// It returns 0 when it cannot be computed (no pairs or constant actual values).
func rSquared(a []float64, p []float64) float64 {
	if len(a) == 0 || len(a) != len(p) {
		return 0
	}
	mean := 0.0
	for _, v := range a {
		mean += v
	}
	mean /= float64(len(a))
	ssRes, ssTot := 0.0, 0.0
	for k := range a {
		ssRes += (a[k] - p[k]) * (a[k] - p[k])
		ssTot += (a[k] - mean) * (a[k] - mean)
	}
	if ssTot == 0 {
		return 0
	}
	return 1 - ssRes/ssTot
}

// maxRangeMonths limits how far back/forward prediction queries may reach.
const maxRangeMonths = 120

// fluxRange validates month offsets from the URL and returns them normalized,
// so only plain integers are ever placed into Flux queries.
func fluxRange(from string, to string) (string, string, bool) {
	f, errF := strconv.Atoi(from)
	t, errT := strconv.Atoi(to)
	if errF != nil || errT != nil || f < 0 || t < 0 || f > maxRangeMonths || t > maxRangeMonths {
		return "", "", false
	}
	return strconv.Itoa(f), strconv.Itoa(t), true
}

// fluxString returns value as a quoted Flux string literal with special characters escaped.
func fluxString(value string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(value) + `"`
}

// isDate reports whether value is a date (YYYY-MM-DD) or an RFC3339 timestamp.
func isDate(value string) bool {
	if _, err := time.Parse("2006-01-02", value); err == nil {
		return true
	}
	_, err := time.Parse(time.RFC3339, value)
	return err == nil
}
