package endpoints_test

import (
	"main/endpoints"
	"main/repo"
	"net/http"
	"testing"

	model "github.com/ajandera/sp_model"
	"github.com/stretchr/testify/assert"
)

// The report generators touch the filesystem, Influx and SMTP, so these tests cover
// the access control that has to hold before any of them runs.
func TestReportsAccessControl(t *testing.T) {
	t.Setenv("JWT_SECRET", testSecret)
	caller := newV4()
	store := newV4()

	routes := []struct {
		name    string
		method  string
		pattern string
		path    func(storeId string) string
		handler repoHandler
	}{
		{"pdf", http.MethodGet, "/reports/pdf/{storeId}/{date}/{lang}",
			func(id string) string { return "/reports/pdf/" + id + "/2026-11/en" }, endpoints.GetPDF},
		{"excel", http.MethodGet, "/reports/excel/{storeId}/{date}",
			func(id string) string { return "/reports/excel/" + id + "/2026-11" }, endpoints.GetExcel},
		{"excel full", http.MethodGet, "/reports/excelfull/{storeId}",
			func(id string) string { return "/reports/excelfull/" + id },
			func(w http.ResponseWriter, r *http.Request, m repo.Repository) {
				endpoints.GetExcelFull(w, r, m, model.Influx{})
			}},
		{"share", http.MethodPost, "/reports/share/{storeId}/{date}/{lang}",
			func(id string) string { return "/reports/share/" + id + "/2026-11/en" }, endpoints.ShareReport},
	}

	for _, rt := range routes {
		t.Run(rt.name+" requires login", func(t *testing.T) {
			rec := call(t, newFakeRepo(), rt.handler, rt.pattern, rt.method, rt.path(store), "", nil)
			assert.Equal(t, http.StatusUnauthorized, rec.Code)
		})
		t.Run(rt.name+" forbids foreign store", func(t *testing.T) {
			f := newFakeRepo()
			f.permitNone()
			rec := call(t, f, rt.handler, rt.pattern, rt.method, rt.path(store), caller, nil)
			assert.Equal(t, http.StatusForbidden, rec.Code)
		})
		t.Run(rt.name+" rejects invalid store id", func(t *testing.T) {
			f := newFakeRepo()
			f.permitAll()
			rec := call(t, f, rt.handler, rt.pattern, rt.method, rt.path("not-a-uuid"), caller, nil)
			assert.Equal(t, http.StatusForbidden, rec.Code)
		})
	}
}

func TestShareReportRejectsBadBody(t *testing.T) {
	t.Setenv("JWT_SECRET", testSecret)
	f := newFakeRepo()
	f.permitAll()
	rec := call(t, f, endpoints.ShareReport, "/reports/share/{storeId}/{date}/{lang}", http.MethodPost,
		"/reports/share/"+newV4()+"/2026-11/en", newV4(), "{")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}
