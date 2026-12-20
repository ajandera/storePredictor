package endpoints_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"main/endpoints"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func serveFile(t *testing.T, name string) *httptest.ResponseRecorder {
	t.Helper()
	router := mux.NewRouter()
	router.HandleFunc("/files/{name}", endpoints.ServeReportFile)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/files/"+name, nil))
	return rec
}

func TestServeReportFile(t *testing.T) {
	dir := inTempDir(t)
	name := "0123456789abcdef0123456789abcdef.xlsx"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "temp", name), []byte("report"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "temp", "shop_report_2026.xlsx"), []byte("old"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "temp", "index.html"), []byte("x"), 0o600))

	rec := serveFile(t, name)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "report", rec.Body.String())
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "attachment")

	// guessable legacy names, other files and missing files are never served
	for _, n := range []string{"shop_report_2026.xlsx", "index.html", "ffffffffffffffffffffffffffffffff.pdf"} {
		assert.Equal(t, http.StatusNotFound, serveFile(t, n).Code, n)
	}
	// path traversal attempts never return a file
	assert.NotEqual(t, http.StatusOK, serveFile(t, "..%2Fmain.go").Code)
}

func TestServeReportFileExpired(t *testing.T) {
	dir := inTempDir(t)
	name := "0123456789abcdef0123456789abcdef.pdf"
	path := filepath.Join(dir, "temp", name)
	require.NoError(t, os.WriteFile(path, []byte("report"), 0o600))
	old := time.Now().Add(-2 * endpoints.ReportTTL)
	require.NoError(t, os.Chtimes(path, old, old))

	assert.Equal(t, http.StatusNotFound, serveFile(t, name).Code)

	endpoints.CleanupReports()
	assert.NoFileExists(t, path)
}

func TestPredictionRejectsInvalidRange(t *testing.T) {
	t.Setenv("JWT_SECRET", testSecret)
	f := newFakeRepo()
	f.permitAll()
	storeId := newV4()
	for _, r := range []string{"x/0", "1/-1", "1/999", `1)%20%7C%3E%20drop()/0`} {
		// the fake Influx answers every query with an error, so 400 comes from input validation
		rec := callInflux(t, f, newInflux(t, ""), endpoints.GetPredictedVisitors, "/p/{storeId}/{from}/{to}",
			"/p/"+storeId+"/"+r, newV4())
		assert.Equal(t, http.StatusBadRequest, rec.Code, r)
	}
}

func TestImportDoesNotWriteUploadedFileName(t *testing.T) {
	t.Setenv("JWT_SECRET", testSecret)
	dir := inTempDir(t)
	f := newFakeRepo()
	f.permitAll()
	caller := newV4()
	storeId := newV4()
	sheet := xlsx(t, [][]interface{}{{"SKU", "Name", 3}})
	rec := runImport(t, endpoints.ImportWarehouse, f,
		importRequest(t, "/import/"+storeId, caller, "importFile", "main.go", sheet))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.NoFileExists(t, filepath.Join(dir, "main.go"))
}
