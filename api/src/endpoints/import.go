package endpoints

import (
	"fmt"
	"log"
	"main/repo"
	"main/utils"
	"net/http"
	"strconv"
	"time"

	"github.com/bitly/go-simplejson"
	"github.com/gorilla/mux"
	"github.com/xuri/excelize/v2"
)

// ImportWarehouse function to handle API requests to store Product in database

// POST
// @tags Import
// @Summary Endpoint to store Product data
// @Description Endpoint to store Product data
// @Param  rdbsClientData.Product body  rdbsClientData.Product true  "Product object to store in database"
// @Accept  json
// @Produce  json
// @Success 200 {object} utils.Res
// @Router /warehouse/import/{storeId}  [post]
func ImportWarehouse(w http.ResponseWriter, r *http.Request, m repo.Repository) {
	utils.SetupCORS(&w, r)
	if (*r).Method == "OPTIONS" {
		return
	}

	vars := mux.Vars(r)
	storeId := vars["storeId"]
	if isAuthorized(w, r, m, storeId) == true {
		f, ok := openUploadedSpreadsheet(w, r)
		if !ok {
			return
		}
		defer f.Close()

		// Get all the rows in the Sheet1.
		rows, err := f.GetRows("Sheet1")
		if err != nil {
			fmt.Println(err)
			return
		}

		for _, row := range rows {
			if len(row) < 3 {
				continue
			}
			qty, _ := strconv.ParseInt(row[2], 0, 8)
			// check if exist
			product := m.GetProduct(row[0], storeId)
			if product.ProductCode != "" {
				m.UpdateProduct(row[0], row[1], storeId, int8(qty))
			} else {
				m.CreateProduct(row[0], row[1], int8(qty), storeId)
			}
		}

		// prepare data to response
		response := simplejson.New()
		response.Set("success", true)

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

// ImportInvoices function to handle API requests to store Invoice in database

// POST
// @tags Import
// @Summary Endpoint to store Invoices data
// @Description Endpoint to store Invoices data
// @Param  rdbsClientInfo.Invoices body rdbsClientInfo.Invoices true  "Invoices object to store in database"
// @Accept  json
// @Produce  json
// @Success 200 {object} utils.Res
// @Router /invoice/import  [post]
func ImportInvoices(w http.ResponseWriter, r *http.Request, m repo.Repository) {
	utils.SetupCORS(&w, r)
	if (*r).Method == "OPTIONS" {
		return
	}

	vars := mux.Vars(r)
	storeId := vars["storeId"]
	if isAuthorized(w, r, m, storeId) == true {
		f, ok := openUploadedSpreadsheet(w, r)
		if !ok {
			return
		}
		defer f.Close()

		// Get all the rows in the Sheet1.
		rows, err := f.GetRows("Sheet1")
		if err != nil {
			fmt.Println(err)
			return
		}
		for _, row := range rows {
			if len(row) < 3 {
				continue
			}
			amount, _ := strconv.ParseFloat(row[1], 64)
			// DD-MM-YYYY
			date, _ := time.Parse(time.RFC3339, row[0])
			m.CreateInvoice(date, amount, row[2], storeId)
		}

		// prepare data to response
		response := simplejson.New()
		response.Set("success", true)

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

// maxImportSize is the largest accepted import spreadsheet.
const maxImportSize = 10 << 20 // 10 MB

// openUploadedSpreadsheet parses the uploaded "importFile" spreadsheet directly from the
// request. Nothing is written to disk, so the client controlled file name is never used.
// On failure it writes the error response and returns false.
func openUploadedSpreadsheet(w http.ResponseWriter, r *http.Request) (*excelize.File, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportSize)
	file, _, err := r.FormFile("importFile")
	if err != nil {
		log.Println("From file: " + err.Error())
		http.Error(w, "Import file is missing or too large.", http.StatusBadRequest)
		return nil, false
	}
	defer file.Close()

	f, err := excelize.OpenReader(file)
	if err != nil {
		log.Print(err.Error())
		http.Error(w, "Import file is not a valid spreadsheet.", http.StatusBadRequest)
		return nil, false
	}
	return f, true
}
