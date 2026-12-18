package api

import (
	"net"
	"net/http"
	"strings"
)

// guard rejects requests that did not come from this device's game page:
// a Host header that is not this loopback listener (DNS rebinding), an
// Origin outside the allowed set (other web pages in a browser on the same
// device) and oversized bodies. CORS is answered only for AllowedOrigins.
func (a *API) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.hostAllowed(r.Host) {
			writeError(w, http.StatusMisdirectedRequest, "HOST_NOT_ALLOWED")
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" && origin != a.cfg.Origin && !a.corsOrigin(origin) {
			writeError(w, http.StatusForbidden, "ORIGIN_NOT_ALLOWED")
			return
		}
		if origin != "" && origin != a.cfg.Origin {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
			if r.Method == http.MethodOptions {
				h.Set("Access-Control-Allow-Methods", "GET, POST")
				h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				h.Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		limit := int64(maxBodyBytes)
		if r.URL.Path == "/api/account/profile" {
			limit = maxProfileBytes
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

const (
	maxBodyBytes    = 64 << 10
	maxProfileBytes = 1 << 20
)

func (a *API) corsOrigin(origin string) bool {
	for _, allowed := range a.cfg.AllowedOrigins {
		if origin == allowed {
			return true
		}
	}
	return false
}

func (a *API) hostAllowed(host string) bool {
	if a.cfg.Embedded {
		return host == "appassets.androidplatform.net"
	}
	h, port, err := net.SplitHostPort(host)
	if err != nil || port != a.port {
		return false
	}
	switch strings.ToLower(h) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

// IsLoopbackListen reports whether addr ("host:port") only binds loopback.
func IsLoopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
