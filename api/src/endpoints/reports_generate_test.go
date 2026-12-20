package endpoints_test

import (
	"encoding/json"
	"main/endpoints"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ajandera/sp_model/rdbsClientData"
	"github.com/ajandera/sp_model/rdbsClientInfo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"net/http"
)

// inTempDir runs the test in a scratch directory with the ./temp folder reports are written to.
func inTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "temp"), 0o755))
	t.Chdir(dir)
	return dir
}

func reportRepo(storeUrl string) *fakeRepo {
	f := newFakeRepo()
	f.permitAll()
	f.OnGetStoreById = func(string) rdbsClientInfo.Stores { return rdbsClientInfo.Stores{Url: storeUrl} }
	f.OnGetProductsToStore = func(string, int, int) []rdbsClientData.ProductsToStore {
		return []rdbsClientData.ProductsToStore{
			{ProductCode: "OLD", Quantity: 1, DateToNeed: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)},
			{ProductCode: "SKU-1", Quantity: 7,
				DateToOrder: time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC),
				DateToNeed:  time.Date(2030, 2, 1, 0, 0, 0, 0, time.UTC)},
		}
	}
	return f
}

func TestGenerateExcel(t *testing.T) {
	dir := inTempDir(t)
	filename := endpoints.GenerateExcel(newV4(), "2026-01-01T00:00:00Z", reportRepo("shop.example"))
	// report names are random so they cannot be guessed by other tenants
	assert.Regexp(t, `^[a-f0-9]{32}\.xlsx$`, filename)
	assert.NotEqual(t, filename, endpoints.GenerateExcel(newV4(), "2026-01-01T00:00:00Z", reportRepo("shop.example")))

	file, err := excelize.OpenFile(filepath.Join(dir, "temp", filename))
	require.NoError(t, err)
	defer file.Close()
	get := func(cell string) string {
		v, err := file.GetCellValue("Sheet1", cell)
		require.NoError(t, err)
		return v
	}
	assert.Equal(t, "shop.example", get("A1"))
	assert.Equal(t, "Product Code", get("A4"))
	// only products needed after the requested date are listed
	assert.Empty(t, get("A6"))
	assert.Equal(t, "SKU-1", get("A5"))
	assert.Equal(t, "7", get("B5"))
}

func TestGetExcelReturnsFilename(t *testing.T) {
	t.Setenv("JWT_SECRET", testSecret)
	dir := inTempDir(t)
	rec := call(t, reportRepo("shop.example"), endpoints.GetExcel, "/reports/excel/{storeId}/{date}",
		http.MethodGet, "/reports/excel/"+newV4()+"/2026-01-01T00:00:00Z", newV4(), nil)
	require.Equal(t, http.StatusOK, rec.Code)

	var res struct {
		Success bool   `json:"success"`
		Report  string `json:"report"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &res))
	assert.True(t, res.Success)
	assert.FileExists(t, filepath.Join(dir, "temp", res.Report))
}

func TestGetPDFWithoutTemplateReturnsEmptyReport(t *testing.T) {
	t.Setenv("JWT_SECRET", testSecret)
	inTempDir(t) // no templates folder, so rendering fails before wkhtmltopdf is needed
	rec := call(t, reportRepo("shop.example"), endpoints.GetPDF, "/reports/pdf/{storeId}/{date}/{lang}",
		http.MethodGet, "/reports/pdf/"+newV4()+"/2026-01-01T00:00:00Z/xx", newV4(), nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"success":true,"report":""}`, rec.Body.String())
}
