package utils_test

import (
	"main/utils"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRateLimiter(t *testing.T) {
	l := utils.NewRateLimiter(2, time.Hour)
	assert.True(t, l.Allow("a"))
	assert.True(t, l.Allow("a"))
	assert.False(t, l.Allow("a"))
	assert.True(t, l.Allow("b"), "keys are limited independently")
}

func TestRateLimitByIP(t *testing.T) {
	h := utils.RateLimitByIP(utils.NewRateLimiter(1, time.Hour), func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	do := func(method, ip, xff string) int {
		req := httptest.NewRequest(method, "/auth", nil)
		req.RemoteAddr = ip + ":1234"
		req.Header.Set("X-Forwarded-For", xff)
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec.Code
	}
	assert.Equal(t, http.StatusOK, do(http.MethodPost, "10.0.0.1", "1.1.1.1"))
	// a spoofed proxy header does not reset the limit
	assert.Equal(t, http.StatusTooManyRequests, do(http.MethodPost, "10.0.0.1", "2.2.2.2"))
	assert.Equal(t, http.StatusOK, do(http.MethodOptions, "10.0.0.1", ""), "preflight is not limited")
	assert.Equal(t, http.StatusOK, do(http.MethodPost, "10.0.0.2", ""))
}

func TestClientIPTrustsProxyOnlyWhenConfigured(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.1:5555"
	req.Header.Set("X-Forwarded-For", "9.9.9.9, 10.0.0.1")
	assert.Equal(t, "10.0.0.1", utils.ClientIP(req))
	t.Setenv("TRUST_PROXY", "true")
	assert.Equal(t, "9.9.9.9", utils.ClientIP(req))
}

func TestIsValidEmail(t *testing.T) {
	assert.True(t, utils.IsValidEmail("buyer@shop.example"))
	for _, e := range []string{"", "nope", "a@b.c\r\nBcc: x@y.z", "Name <a@b.c>", "a@b.c, x@y.z", "a@b.c;x@y.z"} {
		assert.False(t, utils.IsValidEmail(e), e)
	}
}

func TestSetupCORSAllowlist(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://app.example.com, http://localhost:3000/")
	origin := func(o string) string {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Origin", o)
		rec := httptest.NewRecorder()
		w := http.ResponseWriter(rec)
		utils.SetupCORS(&w, req)
		return rec.Header().Get("Access-Control-Allow-Origin")
	}
	assert.Equal(t, "https://app.example.com", origin("https://app.example.com"))
	assert.Equal(t, "http://localhost:3000", origin("http://localhost:3000"))
	assert.Empty(t, origin("https://evil.example"))

	// public tracking endpoints stay open to every store website
	rec := httptest.NewRecorder()
	w := http.ResponseWriter(rec)
	utils.SetupPublicCORS(&w, httptest.NewRequest(http.MethodPost, "/visitors", nil))
	assert.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"))
}
