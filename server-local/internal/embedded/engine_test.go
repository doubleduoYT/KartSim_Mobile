package embedded

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"kartsim-mobile/server-local/internal/api"
	"kartsim-mobile/server-local/internal/store"
)

func TestLoopbackAndEmbeddedShareSaves(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "saves")
	st, err := store.Open(filepath.Join(dir, "save.json"))
	if err != nil {
		t.Fatal(err)
	}
	loopback := "http://127.0.0.1:12345"
	service, err := api.New(api.Config{Origin: loopback, Rules: api.DefaultRules()}, st)
	if err != nil {
		t.Fatal(err)
	}
	register := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, loopback+"/multiplayer/auth/register",
		strings.NewReader(`{"username":"bridge_driver","nickname":"Bridge Driver","password":"test-only-password"}`))
	req.Header.Set("Content-Type", "application/json")
	service.Handler().ServeHTTP(register, req)
	var session struct{ Token string }
	if register.Code != 200 || json.Unmarshal(register.Body.Bytes(), &session) != nil || session.Token == "" {
		t.Fatalf("register: %d %s", register.Code, register.Body)
	}
	if _, err := Open(dir); err == nil {
		t.Fatal("embedded opened the same save directory while loopback held its lock")
	}
	st.Close()

	e, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	message := Request{Origin: api.EmbeddedOrigin, Method: http.MethodGet, Path: "/api/account", Token: session.Token}
	account := e.Dispatch(message)
	if account.Status != 200 || !bytes.Contains(account.Body, []byte("bridge_driver")) {
		t.Fatalf("account: %d %s", account.Status, account.Body)
	}
	message.Method, message.Path = http.MethodPost, "/api/account/starter"
	message.Body = []byte(`{"character":2,"paint":6,"dye":4}`)
	if starter := e.Dispatch(message); starter.Status != 200 {
		t.Fatalf("starter: %d %s", starter.Status, starter.Body)
	}
	message.Path = "/api/timeattack/settle"
	message.Body = []byte(`{"trackId":"ci_track","elapsedMs":95000,"requestId":"bridge-timeattack","mode":"practice","speed":0,"booster":0}`)
	settlement := e.Dispatch(message)
	if settlement.Status != 200 || !bytes.Contains(settlement.Body, []byte(`"bestMs":95000`)) {
		t.Fatalf("settle: %d %s", settlement.Status, settlement.Body)
	}
	e.Close()
	if got := e.Dispatch(message); got.Status != 503 {
		t.Fatalf("closed response: %d", got.Status)
	}

	st, err = store.Open(filepath.Join(dir, "save.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	service, err = api.New(api.Config{Origin: loopback, Rules: api.DefaultRules()}, st)
	if err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest(http.MethodGet, loopback+"/api/timeattack/ranking?trackId=ci_track&speed=0&booster=0", nil)
	req.Header.Set("Authorization", "Bearer "+session.Token)
	ranking := httptest.NewRecorder()
	service.Handler().ServeHTTP(ranking, req)
	if ranking.Code != 200 || !bytes.Contains(ranking.Body.Bytes(), []byte(`"bestMs":95000`)) {
		t.Fatalf("ranking: %d %s", ranking.Code, ranking.Body)
	}
}

func TestRejectsUnsupportedMessages(t *testing.T) {
	e, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	for _, path := range []string{"https://other.example/api/account", "//other.example/api/account",
		"/api/../multiplayer/auth/config", "/api/%2e%2e/x", "/assets/client/index.html",
		"/api/evil\\path"} {
		if r := e.Dispatch(Request{Origin: api.EmbeddedOrigin, Method: "GET", Path: path}); r.Status != 400 {
			t.Errorf("%q status %d", path, r.Status)
		}
	}
	r := e.Dispatch(Request{Origin: "https://other.example", Method: "GET", Path: "/api/account"})
	if r.Status != 403 {
		t.Errorf("foreign origin status %d", r.Status)
	}
	r = e.Dispatch(Request{Origin: api.EmbeddedOrigin, Method: "POST", Path: "/api/account", Body: make([]byte, maxBody+1)})
	if r.Status != 413 {
		t.Errorf("oversized status %d", r.Status)
	}
}
