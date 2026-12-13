package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"kartsim-mobile/server-local/internal/store"
)

const origin = "http://127.0.0.1:41234"

type harness struct {
	t   *testing.T
	h   http.Handler
	now time.Time
	api *API
	st  *store.Store
}

func newHarness(t *testing.T, path string, mutate ...func(*Config)) *harness {
	t.Helper()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hs := &harness{t: t, st: st, now: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	cfg := Config{Origin: origin, Rules: DefaultRules(), Iterations: 1000, Now: func() time.Time { return hs.now }}
	for _, m := range mutate {
		m(&cfg)
	}
	a, err := New(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	hs.api, hs.h = a, a.Handler()
	return hs
}

func (hs *harness) do(method, path, token string, body any, headers ...string) (int, map[string]any) {
	hs.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, rd)
	req.Host = "127.0.0.1:41234"
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (hs *harness) onboard(username, nickname string) string {
	hs.t.Helper()
	code, body := hs.do("POST", "/multiplayer/auth/register", "",
		map[string]string{"username": username, "nickname": nickname, "password": "password123"})
	if code != 200 {
		hs.t.Fatalf("register %d %v", code, body)
	}
	token := body["token"].(string)
	if code, body := hs.do("POST", "/api/account/starter", token, map[string]int{"character": 2, "paint": 6, "dye": 4}); code != 200 {
		hs.t.Fatalf("starter %d %v", code, body)
	}
	return token
}

func keys(v any) []string {
	m, _ := v.(map[string]any)
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func requireKeys(t *testing.T, what string, v any, want ...string) {
	t.Helper()
	got := strings.Join(keys(v), ",")
	for _, k := range want {
		if !strings.Contains(","+got+",", ","+k+",") {
			t.Errorf("%s: missing key %q in {%s}", what, k, got)
		}
	}
}

// TestContractShapes checks that responses carry every key the upstream
// data service returned for the same calls (captured from a locally run
// upstream kart-data at ca6a07c; only key names are recorded here).
func TestContractShapes(t *testing.T) {
	hs := newHarness(t, "")
	_, cfg := hs.do("GET", "/multiplayer/auth/config", "", nil)
	requireKeys(t, "config", cfg, "loginRequired", "backendOrigin", "registration", "guests")
	if cfg["backendOrigin"] != origin || cfg["loginRequired"] != true {
		t.Fatalf("config %v", cfg)
	}

	_, reg := hs.do("POST", "/multiplayer/auth/register", "",
		map[string]string{"username": "offline_1", "nickname": "테스터", "password": "password123"})
	requireKeys(t, "register", reg, "account", "token")
	requireKeys(t, "register.account", reg["account"], "username", "nickname", "admin")
	token := reg["token"].(string)

	_, acc := hs.do("GET", "/api/account", token, nil)
	requireKeys(t, "account", acc, "account", "progress", "wallet", "stats", "onboarded")
	requireKeys(t, "account.account", acc["account"], "username", "nickname", "admin", "createdAt")
	requireKeys(t, "account.progress", acc["progress"], "level", "exp", "levelExp", "nextLevelExp", "glove",
		"gloveName", "maxLevel", "tryLevel", "license", "proUntil")
	requireKeys(t, "account.wallet", acc["wallet"], "coupon", "lucci", "koin")
	requireKeys(t, "account.stats", acc["stats"], "races", "wins", "podiums", "points")
	if acc["onboarded"] != false {
		t.Fatal("new account must not be onboarded")
	}

	_, inv := hs.do("GET", "/api/inventory", token, nil)
	requireKeys(t, "inventory", inv, "items", "serverTime")

	_, starter := hs.do("POST", "/api/account/starter", token, map[string]int{"character": 2, "paint": 6, "dye": 4})
	requireKeys(t, "starter", starter, "account", "progress", "wallet", "onboarded")
	_, inv = hs.do("GET", "/api/inventory", token, nil)
	items := inv["items"].([]any)
	if len(items) != 4 {
		t.Fatalf("starter kit %v", items)
	}
	for _, it := range items {
		requireKeys(t, "inventory.item", it, "category", "itemId", "quantity", "expiresAt", "source")
	}

	_, settle := hs.do("POST", "/api/timeattack/settle", token, map[string]any{"trackId": "forest_I01",
		"elapsedMs": 95123, "requestId": "11111111-2222-4333-8444-555555555555", "mode": "practice",
		"speed": 0, "booster": 0, "crashCount": 2, "boosterCount": 5})
	requireKeys(t, "settle", settle, "exp", "lucci", "newRecord", "capped", "bestMs", "levelUps",
		"modeBestMs", "modeNewRecord", "rank", "topTen", "summary")
	if settle["exp"].(float64) != 30 || settle["lucci"].(float64) != 70 || settle["newRecord"] != true {
		t.Fatalf("first run rewards %v", settle)
	}

	_, ranking := hs.do("GET", "/api/timeattack/ranking?trackId=forest_I01&speed=0&booster=0", token, nil)
	requireKeys(t, "ranking", ranking, "trackId", "speed", "booster", "rows", "ranked", "practice", "myRank", "fee")
	requireKeys(t, "ranking.practice", ranking["practice"], "bestMs", "kart", "crashCount", "boosterCount", "updatedAt")
	rows := ranking["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("rows %v", rows)
	}
	requireKeys(t, "ranking.row", rows[0], "rank", "accountId", "nickname", "kartName", "bestMs", "updatedAt",
		"hasReplay", "self")
}

func TestSettleRules(t *testing.T) {
	hs := newHarness(t, "")
	token := hs.onboard("player", "Player")
	settle := func(id string, ms int64) (int, map[string]any) {
		hs.now = hs.now.Add(time.Minute)
		return hs.do("POST", "/api/timeattack/settle", token,
			map[string]any{"trackId": "forest_I01", "elapsedMs": ms, "requestId": id, "mode": "practice"})
	}
	if _, b := settle("run-000001", 90000); b["exp"].(float64) != 30 {
		t.Fatalf("first %v", b)
	}
	if _, b := settle("run-000002", 95000); b["exp"].(float64) != 10 || b["newRecord"] != false || b["bestMs"].(float64) != 90000 {
		t.Fatalf("slower run %v", b)
	}
	// Retrying the same request returns the same answer and pays once.
	code, again := settle("run-000002", 95000)
	if code != 200 || again["exp"].(float64) != 10 {
		t.Fatalf("retry %d %v", code, again)
	}
	_, acc := hs.do("GET", "/api/account", token, nil)
	if acc["wallet"].(map[string]any)["lucci"].(float64) != 20000+70+20 {
		t.Fatalf("wallet %v", acc["wallet"])
	}
	if code, b := settle("run-000002", 80000); code != 409 || b["error"] != "REQUEST_ID_CONFLICT" {
		t.Fatalf("conflict %d %v", code, b)
	}
	for _, tc := range []struct {
		body map[string]any
		code int
		err  string
	}{
		{map[string]any{"trackId": "forest_I01", "elapsedMs": 5000, "requestId": "run-x00001"}, 400, "INVALID_ELAPSED_MS"},
		{map[string]any{"trackId": "../etc", "elapsedMs": 50000, "requestId": "run-x00002"}, 400, "INVALID_TRACK"},
		{map[string]any{"trackId": "forest_I01", "elapsedMs": 50000, "requestId": "x"}, 400, "INVALID_REQUEST_ID"},
		{map[string]any{"trackId": "forest_I01", "elapsedMs": 50000, "requestId": "run-x00003", "mode": "ranked"}, 409, "NO_RANKED_ENTRY"},
		{map[string]any{"trackId": "forest_I01", "elapsedMs": 50000, "requestId": "run-x00004", "mode": "practice", "speed": 12}, 400, "INVALID_SPEED_MODE"},
	} {
		code, b := hs.do("POST", "/api/timeattack/settle", token, tc.body)
		if code != tc.code || b["error"] != tc.err {
			t.Errorf("%v: got %d %v, want %d %s", tc.body, code, b, tc.code, tc.err)
		}
	}
}

func TestDailyCap(t *testing.T) {
	hs := newHarness(t, "", func(c *Config) { c.Rules.DailyRewardedRuns = 2 })
	token := hs.onboard("player", "Player")
	var last map[string]any
	for i, id := range []string{"cap-000001", "cap-000002", "cap-000003"} {
		_, last = hs.do("POST", "/api/timeattack/settle", token,
			map[string]any{"trackId": "forest_I01", "elapsedMs": 90000 - i*1000, "requestId": id})
	}
	if last["capped"] != true || last["exp"].(float64) != 0 || last["newRecord"] != true {
		t.Fatalf("third run %v", last)
	}
}

func TestOnboardingAndAuth(t *testing.T) {
	hs := newHarness(t, "")
	if code, b := hs.do("GET", "/api/account", "", nil); code != 401 || b["error"] != "LOGIN_REQUIRED" {
		t.Fatalf("anonymous %d %v", code, b)
	}
	if code, b := hs.do("GET", "/api/account", strings.Repeat("A", 43), nil); code != 401 {
		t.Fatalf("forged token %d %v", code, b)
	}
	_, reg := hs.do("POST", "/multiplayer/auth/register", "",
		map[string]string{"username": "player", "nickname": "Player", "password": "password123"})
	token := reg["token"].(string)
	if code, b := hs.do("POST", "/api/timeattack/settle", token,
		map[string]any{"trackId": "forest_I01", "elapsedMs": 50000, "requestId": "run-000001"}); code != 403 || b["error"] != "ONBOARDING_REQUIRED" {
		t.Fatalf("before starter %d %v", code, b)
	}
	if code, b := hs.do("POST", "/api/account/starter", token, map[string]int{"character": 99, "paint": 6, "dye": 4}); code != 400 || b["error"] != "INVALID_STARTER" {
		t.Fatalf("bad starter %d %v", code, b)
	}
	hs.do("POST", "/api/account/starter", token, map[string]int{"character": 3, "paint": 5, "dye": 7})
	if code, b := hs.do("POST", "/api/account/starter", token, map[string]int{"character": 3, "paint": 5, "dye": 7}); code != 409 || b["error"] != "STARTER_ALREADY_CLAIMED" {
		t.Fatalf("second starter %d %v", code, b)
	}
	if code, b := hs.do("POST", "/multiplayer/auth/register", "",
		map[string]string{"username": "PLAYER", "nickname": "Other", "password": "password123"}); code != 409 || b["error"] != "USERNAME_TAKEN" {
		t.Fatalf("duplicate %d %v", code, b)
	}
	if code, b := hs.do("POST", "/multiplayer/auth/register", "",
		map[string]string{"username": "p2", "nickname": "x", "password": "short"}); code != 400 || b["error"] != "INVALID_ACCOUNT_FIELDS" {
		t.Fatalf("invalid fields %d %v", code, b)
	}
	if code, b := hs.do("POST", "/multiplayer/auth/login", "",
		map[string]string{"username": "player", "password": "wrongpass1"}); code != 401 || b["error"] != "INVALID_CREDENTIALS" {
		t.Fatalf("wrong password %d %v", code, b)
	}
	code, login := hs.do("POST", "/multiplayer/auth/login", "", map[string]string{"username": "Player", "password": "password123"})
	if code != 200 || login["token"] == token {
		t.Fatalf("login %d %v", code, login)
	}
	hs.do("POST", "/multiplayer/auth/logout", token, nil)
	if code, _ := hs.do("GET", "/api/account", token, nil); code != 401 {
		t.Fatal("token valid after logout")
	}
	if code, _ := hs.do("GET", "/api/account", login["token"].(string), nil); code != 200 {
		t.Fatal("other session revoked by logout")
	}
}

func TestLoginBrake(t *testing.T) {
	hs := newHarness(t, "")
	hs.onboard("player", "Player")
	for i := 0; i < 10; i++ {
		hs.do("POST", "/multiplayer/auth/login", "", map[string]string{"username": "player", "password": "nope-nope"})
	}
	if code, b := hs.do("POST", "/multiplayer/auth/login", "", map[string]string{"username": "player", "password": "password123"}); code != 429 || b["error"] != "TOO_MANY_ATTEMPTS" {
		t.Fatalf("brake %d %v", code, b)
	}
	hs.now = hs.now.Add(61 * time.Second)
	if code, _ := hs.do("POST", "/multiplayer/auth/login", "", map[string]string{"username": "player", "password": "password123"}); code != 200 {
		t.Fatal("brake did not release")
	}
}

func TestGuard(t *testing.T) {
	hs := newHarness(t, "", func(c *Config) { c.AllowedOrigins = []string{"https://appassets.androidplatform.net"} })
	if code, b := hs.do("GET", "/multiplayer/auth/config", "", nil, "Host", "evil.example:41234"); code != 421 || b["error"] != "HOST_NOT_ALLOWED" {
		t.Fatalf("rebinding host %d %v", code, b)
	}
	if code, _ := hs.do("GET", "/multiplayer/auth/config", "", nil, "Host", "127.0.0.1:9999"); code != 421 {
		t.Fatal("wrong port accepted")
	}
	if code, b := hs.do("GET", "/multiplayer/auth/config", "", nil, "Origin", "https://evil.example"); code != 403 || b["error"] != "ORIGIN_NOT_ALLOWED" {
		t.Fatalf("foreign origin %d %v", code, b)
	}
	if code, _ := hs.do("GET", "/multiplayer/auth/config", "", nil, "Origin", origin); code != 200 {
		t.Fatal("same origin refused")
	}
	req := httptest.NewRequest("OPTIONS", "/api/account", nil)
	req.Host = "localhost:41234"
	req.Header.Set("Origin", "https://appassets.androidplatform.net")
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "https://appassets.androidplatform.net" {
		t.Fatalf("preflight %d %v", rec.Code, rec.Header())
	}
	big := map[string]string{"username": strings.Repeat("a", 70<<10)}
	if code, _ := hs.do("POST", "/multiplayer/auth/register", "", big); code != 400 {
		t.Fatalf("oversized body %d", code)
	}
}

func TestNewRejectsNonLoopbackOrigin(t *testing.T) {
	for _, o := range []string{"http://0.0.0.0:1", "http://192.168.0.2:8787", "https://127.0.0.1:1", "http://127.0.0.1", "http://127.0.0.1:1/x"} {
		if _, err := New(Config{Origin: o}, nil); err == nil {
			t.Errorf("accepted %q", o)
		}
	}
	for _, addr := range []string{"0.0.0.0:80", ":80", "192.168.1.1:80"} {
		if IsLoopbackListen(addr) {
			t.Errorf("%q treated as loopback", addr)
		}
	}
}

func TestUnsupportedEndpointsAreCounted(t *testing.T) {
	hs := newHarness(t, "")
	token := hs.onboard("player", "Player")
	if code, b := hs.do("GET", "/api/quests", token, nil); code != 404 || b["error"] != "OFFLINE_UNSUPPORTED" {
		t.Fatalf("quests %d %v", code, b)
	}
	hs.do("GET", "/api/quests", token, nil)
	_, diag := hs.do("GET", "/local/diagnostics", "", nil)
	list := diag["unsupported"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["count"].(float64) != 2 {
		t.Fatalf("diagnostics %v", diag)
	}
}

func TestLevelTable(t *testing.T) {
	table := LevelTable{70, 200, 500}
	for _, tc := range []struct {
		exp      int64
		level    int
		levelExp int64
		next     int64
		hasNext  bool
	}{{0, 1, 0, 70, true}, {69, 1, 69, 70, true}, {70, 2, 0, 130, true}, {499, 3, 299, 300, true}, {900, 4, 400, 0, false}} {
		level, levelExp, next := table.progress(tc.exp)
		if level != tc.level || levelExp != tc.levelExp || (next != nil) != tc.hasNext || (next != nil && *next != tc.next) {
			t.Errorf("exp %d: got %d %d %v", tc.exp, level, levelExp, next)
		}
	}
}

func TestSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.json")
	hs := newHarness(t, path)
	token := hs.onboard("player", "Player")
	hs.do("POST", "/api/timeattack/settle", token,
		map[string]any{"trackId": "forest_I01", "elapsedMs": 88000, "requestId": "run-000001", "mode": "practice"})

	hs.st.Close() // a restart: the old process releases the save first
	restarted := newHarness(t, path)
	code, acc := restarted.do("GET", "/api/account", token, nil)
	if code != 200 || acc["progress"].(map[string]any)["exp"].(float64) != 30 {
		t.Fatalf("after restart %d %v", code, acc)
	}
	_, ranking := restarted.do("GET", "/api/timeattack/ranking?trackId=forest_I01&speed=0&booster=0", token, nil)
	if ranking["practice"].(map[string]any)["bestMs"].(float64) != 88000 || ranking["myRank"].(float64) != 1 {
		t.Fatalf("ranking after restart %v", ranking)
	}
}

func TestConfigScript(t *testing.T) {
	hs := newHarness(t, "")
	req := httptest.NewRequest("GET", "/multiplayer-config.js", nil)
	req.Host = "127.0.0.1:41234"
	rec := httptest.NewRecorder()
	hs.h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `"backendOrigin":"`+origin+`"`) ||
		!strings.Contains(body, `"frontendOrigins":["`+origin+`"]`) {
		t.Fatalf("config script %d %s", rec.Code, body)
	}
}

func TestAccountProfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.json")
	hs := newHarness(t, path)
	token := hs.onboard("player", "Player")
	if code, b := hs.do("GET", "/api/account/profile", token, nil); code != 404 || b["error"] != "PROFILE_NOT_FOUND" {
		t.Fatalf("empty profile %d %v", code, b)
	}
	if code, b := hs.do("PUT", "/api/account/profile", token, map[string]any{"favoriteTracks": []string{}}); code != 400 || b["error"] != "INVALID_PROFILE" {
		t.Fatalf("no equipment %d %v", code, b)
	}
	doc := map[string]any{"equipment": map[string]any{"3": 0}, "favoriteTracks": []string{"forest_I01"},
		"garage": strings.Repeat("x", 200<<10)}
	if code, b := hs.do("PUT", "/api/account/profile", token, doc); code != 200 {
		t.Fatalf("put %d %v", code, b)
	}
	hs.st.Close()
	restarted := newHarness(t, path)
	code, got := restarted.do("GET", "/api/account/profile", token, nil)
	if code != 200 || got["favoriteTracks"].([]any)[0] != "forest_I01" || len(got["garage"].(string)) != 200<<10 {
		t.Fatalf("get after restart %d", code)
	}
	if code, _ := hs.do("GET", "/api/account/profile", "", nil); code != 401 {
		t.Fatal("profile readable without login")
	}
}

func TestLobbyStubs(t *testing.T) {
	hs := newHarness(t, "")
	token := hs.onboard("player", "Player")
	_, m := hs.do("GET", "/api/timeattack/missions?trackId=village_R01", token, nil)
	requireKeys(t, "missions", m, "trackId", "goals", "duel", "recordGoalMs")
	if len(m["goals"].([]any)) != 0 || m["duel"] != nil {
		t.Fatalf("missions %v", m)
	}
	if code, _ := hs.do("GET", "/api/timeattack/missions?trackId=../x", token, nil); code != 400 {
		t.Fatal("bad track accepted")
	}
	_, n := hs.do("GET", "/api/notices", token, nil)
	requireKeys(t, "notices", n, "notices", "rewardBox")
	_, p := hs.do("GET", "/api/lobby/promos", "", nil)
	requireKeys(t, "promos", p, "interval", "carousel", "boards")
	if code, _ := hs.do("GET", "/api/notices", "", nil); code != 401 {
		t.Fatal("notices without login")
	}
}
