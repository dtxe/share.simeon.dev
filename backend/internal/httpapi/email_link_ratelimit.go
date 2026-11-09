package httpapi

import (
	"net/http"

	"share/backend/internal/auth"
)

// Unlike generic browse limits, login admission fails closed if Redis is
// unavailable: a dependency outage must not become an unlimited mail sender.
func (s *Server) emailLinkRequestLimit(next http.Handler) http.Handler {
	return s.emailLinkLimit(next, true)
}

func (s *Server) emailLinkVerifyLimit(next http.Handler) http.Handler {
	return s.emailLinkLimit(next, false)
}

func (s *Server) emailLinkLimit(next http.Handler, request bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.Cfg.EmailIntakeEnabled {
			http.NotFound(w, r)
			return
		}
		if !s.Cfg.RateLimitsEnabled {
			next.ServeHTTP(w, r)
			return
		}
		if s.RL == nil {
			writeJSONError(w, http.StatusServiceUnavailable, "sign-in temporarily unavailable")
			return
		}
		ip := auth.ClientIP(r, s.Cfg.TrustedProxy, s.Cfg.RealIPHeader)
		var allowed bool
		var err error
		if request {
			allowed, err = s.RL.AllowOTPRequestPerIP(r.Context(), ip, s.Cfg.OTPRequestRatePerIPPerHr)
		} else {
			allowed, err = s.RL.AllowOTPVerifyPerIP(r.Context(), ip, s.Cfg.OTPVerifyRatePerIPPerHr)
		}
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, "sign-in temporarily unavailable")
			return
		}
		if !allowed {
			writeJSONError(w, http.StatusTooManyRequests, "too many requests")
			return
		}
		next.ServeHTTP(w, r)
	})
}
