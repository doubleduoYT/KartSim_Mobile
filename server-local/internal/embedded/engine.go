// Package embedded dispatches Android WebView messages without a listener.
package embedded

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"kartsim-mobile/server-local/internal/api"
	"kartsim-mobile/server-local/internal/store"
)

const (
	maxBody     = 1 << 20
	maxResponse = 2 << 20
)

type Request struct {
	Origin string `json:"origin"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Token  string `json:"token,omitempty"`
	Body   []byte `json:"body,omitempty"`
}

type Response struct {
	Status      int    `json:"status"`
	ContentType string `json:"contentType"`
	Body        []byte `json:"body"`
}

type Engine struct {
	mu      sync.RWMutex
	slots   chan struct{}
	handler http.Handler
	store   *store.Store
}

func Open(dataDir string) (*Engine, error) {
	if !filepath.IsAbs(dataDir) {
		return nil, errors.New("absolute save directory required")
	}
	st, err := store.Open(filepath.Join(dataDir, "save.json"))
	if err != nil {
		return nil, err
	}
	service, err := api.New(api.Config{
		Embedded: true,
		Origin:   api.EmbeddedOrigin,
		Rules:    api.DefaultRules(),
	}, st)
	if err != nil {
		st.Close()
		return nil, err
	}
	return &Engine{handler: service.Handler(), store: st, slots: make(chan struct{}, 4)}, nil
}

func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.handler != nil {
		e.handler = nil
		e.store.Close()
	}
}

// Dispatch accepts only authenticated-origin API messages. JNI callers must
// supply origin metadata from the main-frame WebView callback, not from page data.
func (e *Engine) Dispatch(message Request) Response {
	if message.Origin != api.EmbeddedOrigin {
		return errorResponse(403, "ORIGIN_NOT_ALLOWED")
	}
	if len(message.Body) > maxBody || len(message.Path) > 4096 || len(message.Token) > 4096 {
		return errorResponse(413, "MESSAGE_TOO_LARGE")
	}
	switch message.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut:
	default:
		return errorResponse(405, "METHOD_NOT_ALLOWED")
	}
	u, err := url.ParseRequestURI(message.Path)
	if err != nil || u.IsAbs() || u.Host != "" || u.RawPath != "" ||
		strings.Contains(u.Path, "\\") || path.Clean(u.Path) != u.Path ||
		!(strings.HasPrefix(u.Path, "/api/") || strings.HasPrefix(u.Path, "/multiplayer/")) {
		return errorResponse(400, "INVALID_API_PATH")
	}
	if strings.ContainsAny(message.Token, "\r\n") {
		return errorResponse(400, "INVALID_AUTHORIZATION")
	}
	select {
	case e.slots <- struct{}{}:
		defer func() { <-e.slots }()
	default:
		return errorResponse(503, "BACKEND_BUSY")
	}

	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.handler == nil {
		return errorResponse(503, "BACKEND_CLOSED")
	}
	req, err := http.NewRequest(message.Method, api.EmbeddedOrigin+message.Path, bytes.NewReader(message.Body))
	if err != nil {
		return errorResponse(400, "INVALID_API_PATH")
	}
	req.Header.Set("Origin", api.EmbeddedOrigin)
	if len(message.Body) != 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	if message.Token != "" {
		req.Header.Set("Authorization", "Bearer "+message.Token)
	}
	out := &boundedResponse{ResponseRecorder: httptest.NewRecorder()}
	e.handler.ServeHTTP(out, req)
	if out.overflow {
		return errorResponse(502, "RESPONSE_TOO_LARGE")
	}
	return Response{Status: out.Code, ContentType: out.Header().Get("Content-Type"), Body: out.Body.Bytes()}
}

type boundedResponse struct {
	*httptest.ResponseRecorder
	overflow bool
}

func (r *boundedResponse) Write(p []byte) (int, error) {
	if len(p) > maxResponse-r.Body.Len() {
		r.overflow = true
		return 0, errors.New("embedded response limit exceeded")
	}
	return r.ResponseRecorder.Write(p)
}

func (r *boundedResponse) WriteString(s string) (int, error) {
	return r.Write([]byte(s))
}

func errorResponse(status int, code string) Response {
	return Response{Status: status, ContentType: "application/json", Body: []byte(`{"error":"` + code + `"}`)}
}
