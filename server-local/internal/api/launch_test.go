package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestLaunchProof(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	hs := newHarness(t, filepath.Join(t.TempDir(), "save.json"), func(c *Config) { c.LaunchKey = key })
	challenge := "AAECAwQFBgcICQoLDA0ODw"

	code, body := hs.do("GET", "/multiplayer/healthz", "", nil)
	if code != 200 || body["launchProof"] != nil {
		t.Fatalf("plain health must not carry a proof: %d %v", code, body)
	}
	code, body = hs.do("GET", "/multiplayer/healthz", "", nil, "X-KartSim-Launch-Challenge", challenge)
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("kartsim-local/health\n" + origin + "\n" + challenge))
	if want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil)); code != 200 || body["launchProof"] != want || body["ok"] != true {
		t.Fatalf("proof %d %v, want %s", code, body, want)
	}
	code, other := hs.do("GET", "/multiplayer/healthz", "", nil, "X-KartSim-Launch-Challenge", "BBECAwQFBgcICQoLDA0ODw")
	if code != 200 || other["launchProof"] == body["launchProof"] {
		t.Fatal("proof must depend on the challenge")
	}
	for _, bad := range []string{"short", "not base64 !!!!!!!!!!!!!!!", string(make([]byte, 100))} {
		req := httptest.NewRequest("GET", origin+"/multiplayer/healthz", nil)
		req.Header.Set("X-KartSim-Launch-Challenge", bad)
		rec := httptest.NewRecorder()
		hs.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("challenge %q: %d", bad, rec.Code)
		}
	}

	nokey := newHarness(t, filepath.Join(t.TempDir(), "save.json"))
	if _, b := nokey.do("GET", "/multiplayer/healthz", "", nil, "X-KartSim-Launch-Challenge", challenge); b["launchProof"] != nil {
		t.Fatal("no key configured, yet a proof was returned")
	}
}
