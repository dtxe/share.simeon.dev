package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"share/backend/internal/config"
)

func TestDecodeEmailLinkBody(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"token":"secret"}`, true},
		{`{"token":"secret","billId":"foreign"}`, false},
		{`{"token":"secret"} {"token":"other"}`, false},
		{`{"token":"` + strings.Repeat("x", 3000) + `"}`, false},
		{`not json`, false},
	} {
		t.Run(tc.body[:min(len(tc.body), 40)], func(t *testing.T) {
			var body struct {
				Token string `json:"token"`
			}
			r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			if got := decodeEmailLinkBody(httptest.NewRecorder(), r, &body); got != tc.valid {
				t.Fatalf("decode=%v want %v", got, tc.valid)
			}
		})
	}
}

func TestEmailLinkHandlersFeatureGateAndValidation(t *testing.T) {
	s := &Server{Cfg: &config.Config{}}
	for _, handler := range []func(*httptest.ResponseRecorder){
		func(w *httptest.ResponseRecorder) {
			s.handleEmailLinkRequest(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"email":"a@example.com"}`)))
		},
		func(w *httptest.ResponseRecorder) {
			s.handleEmailLinkVerify(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"token":"invalid"}`)))
		},
	} {
		w := httptest.NewRecorder()
		handler(w)
		if w.Code != 404 {
			t.Fatal("feature gate bypassed")
		}
	}
	s.Cfg.EmailIntakeEnabled = true
	for _, body := range []string{`{"email":"a@example.com","billId":"foreign"}`, `{"email":"not-an-email"}`} {
		w := httptest.NewRecorder()
		s.handleEmailLinkRequest(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatalf("unsafe request accepted: %s", body)
		}
	}
	w := httptest.NewRecorder()
	s.handleEmailLinkVerify(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"token":"invalid"}`)))
	if w.Code != 400 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("invalid token not rejected safely")
	}
}

func TestEmailLinkRequestGenericResponseWithoutDelivery(t *testing.T) {
	s := &Server{Cfg: &config.Config{EmailIntakeEnabled: true}}
	for _, body := range []string{`{"email":"new@example.com"}`, `{"email":"existing@example.com"}`, `{"priorToken":"` + strings.Repeat("a", 43) + `"}`} {
		w := httptest.NewRecorder()
		s.handleEmailLinkRequest(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != 202 || w.Body.String() != "{}\n" || len(w.Result().Cookies()) != 0 {
			t.Fatalf("non-generic response: %d %s", w.Code, w.Body.String())
		}
	}
}
