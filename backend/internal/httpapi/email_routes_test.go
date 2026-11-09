package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"share/backend/internal/config"
)

func TestInboundRouteBypassesBrowserIdentityAndCSRF(t *testing.T) {
	called := false
	payload := "{ \"signed\": true }\n"
	s := &Server{
		Cfg: &config.Config{EmailIntakeEnabled: true, AnonAccountsEnabled: false},
		Inbound: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			got, _ := io.ReadAll(r.Body)
			if string(got) != payload {
				t.Fatalf("body changed: %q", got)
			}
			w.WriteHeader(http.StatusOK)
		}),
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/inbound/forwardemail?raw=false", strings.NewReader(payload))
	NewRouter(s).ServeHTTP(w, r)
	if !called || w.Code != http.StatusOK || len(w.Result().Cookies()) != 0 {
		t.Fatalf("called=%v status=%d cookies=%v", called, w.Code, w.Result().Cookies())
	}
}

func TestInboundRouteDisabled(t *testing.T) {
	s := &Server{Cfg: &config.Config{}}
	w := httptest.NewRecorder()
	NewRouter(s).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/inbound/forwardemail", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("status=%d", w.Code)
	}
}

func TestEmailLinkRoutesRetainCSRFWithoutIdentity(t *testing.T) {
	for _, path := range []string{"request", "verify"} {
		s := &Server{Cfg: &config.Config{EmailIntakeEnabled: true, CORSAllowedOrigin: "https://share.example.com"}}
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/auth/email-link/"+path, strings.NewReader(`{}`))
		NewRouter(s).ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s: status=%d body=%s", path, w.Code, w.Body.String())
		}
	}
}

func TestEmailLinkRateLimitFailsClosed(t *testing.T) {
	s := &Server{Cfg: &config.Config{EmailIntakeEnabled: true, RateLimitsEnabled: true}}
	called := false
	wrapped := s.emailLinkRequestLimit(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	w := httptest.NewRecorder()
	wrapped.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", nil))
	if called || w.Code != http.StatusServiceUnavailable {
		t.Fatalf("called=%v status=%d", called, w.Code)
	}
}
