package endpoints_test

import (
	"main/endpoints"
	"main/repo"
	"net/http"
	"net/http/httptest"
	"testing"

	model "github.com/ajandera/sp_model"
	"github.com/stretchr/testify/assert"
)

func fakeOllamaAnswering(t *testing.T, answer string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"message":{"role":"assistant","content":"` + answer + `"}}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func ask(t *testing.T, caller string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	f := newFakeRepo()
	wrap := func(w http.ResponseWriter, r *http.Request, m repo.Repository) {
		endpoints.ProceedAsk(w, r, m, model.Influx{})
	}
	return call(t, f, wrap, "/ask", http.MethodPost, "/ask", caller, body)
}

func TestProceedAsk(t *testing.T) {
	t.Setenv("JWT_SECRET", testSecret)
	caller := newV4()

	t.Run("answers", func(t *testing.T) {
		t.Setenv("OLLAMA_HOST", fakeOllamaAnswering(t, "Ahoj"))
		rec := ask(t, caller, endpoints.Question{Text: "Ahoj?"})
		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"answer":"Ahoj"`)
	})
	t.Run("requires login", func(t *testing.T) {
		assert.Equal(t, http.StatusUnauthorized, ask(t, "", endpoints.Question{Text: "x"}).Code)
	})
	t.Run("rejects bad body", func(t *testing.T) {
		assert.Equal(t, http.StatusBadRequest, ask(t, caller, "{").Code)
		assert.Equal(t, http.StatusBadRequest, ask(t, caller, endpoints.Question{}).Code)
	})
	t.Run("ollama down", func(t *testing.T) {
		t.Setenv("OLLAMA_HOST", "http://127.0.0.1:1")
		assert.Equal(t, http.StatusBadGateway, ask(t, caller, endpoints.Question{Text: "x"}).Code)
	})
	t.Run("options", func(t *testing.T) {
		rec := httptest.NewRecorder()
		endpoints.ProceedAsk(rec, httptest.NewRequest(http.MethodOptions, "/ask", nil), newFakeRepo(), model.Influx{})
		assert.Empty(t, rec.Body.String())
	})
}

func TestMCPRequiresToken(t *testing.T) {
	t.Setenv("JWT_SECRET", testSecret)
	h := endpoints.MCP(newFakeRepo(), model.Influx{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mcp", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}
