// Package api is a newly written, local-only implementation of the subset of
// the KartSim data-service HTTP contract that single-player time attack needs:
// local accounts, the account summary and inventory, the onboarding starter
// kit, and practice time-attack settlement and ranking. Everything else
// answers 404 OFFLINE_UNSUPPORTED and is counted in /local/diagnostics so
// device runs show which endpoints the client still needs.
//
// It contains no upstream code: request and response shapes were taken from
// the upstream protocol documentation and checked against a locally run
// upstream data service (see docs/SRV-001-offline-backend.md).
package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"kartsim-mobile/server-local/internal/auth"
	"kartsim-mobile/server-local/internal/store"
	"kartsim-mobile/server-local/internal/webfs"
)

// EmbeddedOrigin is the reserved Android WebView asset origin.
const EmbeddedOrigin = "https://appassets.androidplatform.net"

// Config configures one API instance.
type Config struct {
	// Origin is this listener's own origin, e.g. "http://127.0.0.1:41234".
	Origin string
	// Embedded enables only EmbeddedOrigin for direct, in-process dispatch.
	Embedded bool
	// AllowedOrigins may call the API cross-origin (e.g. a WebView asset
	// origin). Empty means same-origin only.
	AllowedOrigins []string
	Rules          Rules
	Levels         LevelTable
	// Tracks, when non-empty, is the set of track IDs that settle accepts.
	Tracks map[string]bool
	// WebDir, when set, is served for non-API paths (the built client).
	WebDir string
	// Web, when set, is served for non-API paths and takes precedence over
	// WebDir (e.g. the client inside the APK layered under a directory).
	Web fs.FS
	// LaunchKey, when set, lets the launcher authenticate this process: a
	// health check carrying X-KartSim-Launch-Challenge gets launchProof =
	// HMAC-SHA256(LaunchKey, "kartsim-local/health\n"+Origin+"\n"+challenge).
	LaunchKey  []byte
	Iterations int
	Now        func() time.Time
	Logger     *slog.Logger
}

// API is the HTTP handler set.
type API struct {
	cfg   Config
	port  string
	store *store.Store

	mu          sync.Mutex
	unsupported map[string]int
	failures    []time.Time
}

// New validates cfg and returns the API.
func New(cfg Config, st *store.Store) (*API, error) {
	u, err := url.Parse(cfg.Origin)
	if cfg.Embedded {
		if cfg.Origin != EmbeddedOrigin || cfg.Web != nil || cfg.WebDir != "" || len(cfg.AllowedOrigins) != 0 {
			return nil, errors.New("api: invalid embedded configuration")
		}
	} else if err != nil || u.Scheme != "http" || u.Port() == "" || u.Path != "" ||
		!IsLoopbackListen(u.Host) || u.Scheme+"://"+u.Host != cfg.Origin {
		return nil, fmt.Errorf("api: Origin must be an http loopback origin with a port, got %q", cfg.Origin)
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Iterations == 0 {
		cfg.Iterations = auth.DefaultIterations
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &API{cfg: cfg, port: u.Port(), store: st, unsupported: map[string]int{}}, nil
}

// Handler returns the guarded HTTP handler.
func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /multiplayer/healthz", a.healthz)
	mux.HandleFunc("GET /multiplayer-config.js", a.configScript)
	mux.HandleFunc("GET /multiplayer/auth/config", a.authConfig)
	mux.HandleFunc("POST /multiplayer/auth/register", a.register)
	mux.HandleFunc("POST /multiplayer/auth/login", a.login)
	mux.HandleFunc("POST /multiplayer/auth/logout", a.logout)
	mux.HandleFunc("POST /multiplayer/auth/nickname", a.authed(a.nickname))
	mux.HandleFunc("GET /api/account", a.authed(a.account))
	mux.HandleFunc("GET /api/inventory", a.authed(a.inventory))
	mux.HandleFunc("POST /api/account/starter", a.authed(a.starter))
	mux.HandleFunc("GET /api/account/profile", a.authed(a.getProfile))
	mux.HandleFunc("PUT /api/account/profile", a.authed(a.putProfile))
	mux.HandleFunc("POST /api/timeattack/settle", a.authed(a.onboarded(a.settle)))
	mux.HandleFunc("GET /api/timeattack/ranking", a.authed(a.ranking))
	mux.HandleFunc("GET /api/timeattack/missions", a.authed(a.missions))
	// Empty but well-formed answers for lobby panels that have no offline content.
	mux.HandleFunc("GET /api/notices", a.authed(func(w http.ResponseWriter, r *http.Request, _ string) {
		writeJSON(w, http.StatusOK, map[string]any{"notices": []any{}, "rewardBox": 0})
	}))
	mux.HandleFunc("GET /api/lobby/promos", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"interval": 5, "carousel": []any{}, "boards": []any{}})
	})
	mux.HandleFunc("GET /local/diagnostics", a.diagnostics)
	mux.HandleFunc("/api/", a.unsupportedPath)
	mux.HandleFunc("/multiplayer/", a.unsupportedPath)
	web := a.cfg.Web
	if web == nil && a.cfg.WebDir != "" {
		web = os.DirFS(a.cfg.WebDir)
	}
	if web != nil {
		mux.Handle("/", http.FileServerFS(webfs.NoListing(web)))
	} else {
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	}
	return a.guard(mux)
}

// ---- helpers ----

type apiError struct {
	status int
	code   string
}

func (e *apiError) Error() string { return e.code }

func fail(status int, code string) error { return &apiError{status, code} }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func (a *API) writeErr(w http.ResponseWriter, err error) {
	var e *apiError
	if errors.As(err, &e) {
		writeError(w, e.status, e.code)
		return
	}
	a.cfg.Logger.Error("request failed", "error", err)
	writeError(w, http.StatusInternalServerError, "STORAGE_ERROR")
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return fail(http.StatusBadRequest, "INVALID_JSON")
	}
	return nil
}

func (a *API) nowMs() int64 { return a.cfg.Now().UnixMilli() }

func key(parts ...any) string {
	s := make([]string, len(parts))
	for i, p := range parts {
		s[i] = fmt.Sprint(p)
	}
	return strings.Join(s, "|")
}

// ---- auth ----

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{3,24}$`)

func validNickname(n string) bool {
	if n != strings.TrimSpace(n) || n == "" || utf8.RuneCountInString(n) > 16 {
		return false
	}
	for _, r := range n {
		if unicode.IsControl(r) || r == '\u200b' || r == '\ufeff' {
			return false
		}
	}
	return true
}

func validPassword(p string) bool {
	n := utf8.RuneCountInString(p)
	return n >= 8 && n <= 128
}

func (a *API) authConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"loginRequired": true, "backendOrigin": a.cfg.Origin, "registration": "open", "guests": false,
		"offline": true,
	})
}

// configScript is the page's window.__KART_MULTIPLAYER_CONFIG__ when the
// client is served from this same loopback origin.
func (a *API) configScript(w http.ResponseWriter, r *http.Request) {
	cfg, _ := json.Marshal(map[string]any{
		"backendOrigin": a.cfg.Origin, "frontendOrigins": []string{a.cfg.Origin}, "transport": "websocket",
	})
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	fmt.Fprintf(w, "window.__KART_MULTIPLAYER_CONFIG__ = %s;\n", cfg)
}

type credentials struct {
	Username string `json:"username"`
	Nickname string `json:"nickname"`
	Password string `json:"password"`
}

func credentialsBody(acc *store.Account, token string) map[string]any {
	return map[string]any{
		"account": map[string]any{"username": acc.Username, "nickname": acc.Nickname, "admin": false},
		"token":   token,
	}
}

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if err := readJSON(r, &in); err != nil {
		a.writeErr(w, err)
		return
	}
	if !usernamePattern.MatchString(in.Username) || !validPassword(in.Password) {
		writeError(w, http.StatusBadRequest, "INVALID_ACCOUNT_FIELDS")
		return
	}
	if !validNickname(in.Nickname) {
		writeError(w, http.StatusBadRequest, "INVALID_NICKNAME")
		return
	}
	hash, err := auth.HashPassword(in.Password, a.cfg.Iterations)
	if err != nil {
		a.writeErr(w, err)
		return
	}
	token, tokenHash, err := auth.NewToken()
	if err != nil {
		a.writeErr(w, err)
		return
	}
	var created *store.Account
	err = a.store.Update(func(s *store.State) error {
		id := strings.ToLower(in.Username)
		if s.Accounts[id] != nil {
			return fail(http.StatusConflict, "USERNAME_TAKEN")
		}
		for _, other := range s.Accounts {
			if strings.EqualFold(other.Nickname, in.Nickname) {
				return fail(http.StatusConflict, "NICKNAME_TAKEN")
			}
		}
		rules := a.cfg.Rules
		created = &store.Account{
			Username: in.Username, Nickname: in.Nickname, PasswordHash: hash, CreatedAt: a.nowMs(),
			Wallet: store.Wallet{Coupon: rules.StartingCoupon, Lucci: rules.StartingLucci, Koin: rules.StartingKoin},
			Items:  []store.Item{},
		}
		s.Accounts[id] = created
		s.Sessions[tokenHash] = store.Session{Username: id, CreatedAt: a.nowMs()}
		return nil
	})
	if err != nil {
		a.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, credentialsBody(created, token))
}

// tooManyFailures is a small brute-force brake: 10 failed logins per minute.
func (a *API) tooManyFailures(record bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.cfg.Now()
	kept := a.failures[:0]
	for _, t := range a.failures {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	a.failures = kept
	if record {
		a.failures = append(a.failures, now)
	}
	return len(a.failures) >= 10
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if err := readJSON(r, &in); err != nil {
		a.writeErr(w, err)
		return
	}
	if a.tooManyFailures(false) {
		writeError(w, http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS")
		return
	}
	var acc store.Account
	var found bool
	a.store.View(func(s *store.State) {
		if p := s.Accounts[strings.ToLower(in.Username)]; p != nil {
			acc, found = *p, true
		}
	})
	if !found || !auth.VerifyPassword(in.Password, acc.PasswordHash) {
		a.tooManyFailures(true)
		writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS")
		return
	}
	token, tokenHash, err := auth.NewToken()
	if err == nil {
		err = a.store.Update(func(s *store.State) error {
			s.Sessions[tokenHash] = store.Session{Username: strings.ToLower(acc.Username), CreatedAt: a.nowMs()}
			return nil
		})
	}
	if err != nil {
		a.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, credentialsBody(&acc, token))
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "Bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if token := bearer(r); token != "" {
		hash := auth.TokenHash(token)
		if err := a.store.Update(func(s *store.State) error { delete(s.Sessions, hash); return nil }); err != nil {
			a.writeErr(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type authedHandler func(w http.ResponseWriter, r *http.Request, user string)

func (a *API) authed(next authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearer(r)
		var user string
		if token != "" {
			hash := auth.TokenHash(token)
			a.store.View(func(s *store.State) {
				if sess, ok := s.Sessions[hash]; ok && s.Accounts[sess.Username] != nil {
					user = sess.Username
				}
			})
		}
		if user == "" {
			writeError(w, http.StatusUnauthorized, "LOGIN_REQUIRED")
			return
		}
		next(w, r, user)
	}
}

func (a *API) onboarded(next authedHandler) authedHandler {
	return func(w http.ResponseWriter, r *http.Request, user string) {
		var ok bool
		a.store.View(func(s *store.State) { ok = s.Accounts[user].Onboarded })
		if !ok {
			writeError(w, http.StatusForbidden, "ONBOARDING_REQUIRED")
			return
		}
		next(w, r, user)
	}
}

func (a *API) nickname(w http.ResponseWriter, r *http.Request, user string) {
	var in struct {
		Nickname string `json:"nickname"`
	}
	if err := readJSON(r, &in); err != nil {
		a.writeErr(w, err)
		return
	}
	if !validNickname(in.Nickname) {
		writeError(w, http.StatusBadRequest, "INVALID_NICKNAME")
		return
	}
	err := a.store.Update(func(s *store.State) error {
		for id, other := range s.Accounts {
			if id != user && strings.EqualFold(other.Nickname, in.Nickname) {
				return fail(http.StatusConflict, "NICKNAME_TAKEN")
			}
		}
		s.Accounts[user].Nickname = in.Nickname
		return nil
	})
	if err != nil {
		a.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nickname": in.Nickname})
}

// ---- account ----

func (a *API) summary(acc *store.Account) map[string]any {
	level, levelExp, next := a.cfg.Levels.progress(acc.Exp)
	maxLevel := len(a.cfg.Levels) + 1
	return map[string]any{
		"account": map[string]any{"username": acc.Username, "nickname": acc.Nickname, "admin": false,
			"createdAt": acc.CreatedAt},
		"progress": map[string]any{"level": level, "exp": acc.Exp, "levelExp": levelExp, "nextLevelExp": next,
			"glove": "", "gloveName": "", "maxLevel": maxLevel, "tryLevel": 1, "license": 0, "proUntil": 0},
		"wallet":    acc.Wallet,
		"stats":     map[string]int{"races": 0, "wins": 0, "podiums": 0, "points": 0},
		"onboarded": acc.Onboarded,
	}
}

func (a *API) account(w http.ResponseWriter, r *http.Request, user string) {
	var body map[string]any
	a.store.View(func(s *store.State) { body = a.summary(s.Accounts[user]) })
	writeJSON(w, http.StatusOK, body)
}

func (a *API) inventory(w http.ResponseWriter, r *http.Request, user string) {
	var items []store.Item
	a.store.View(func(s *store.State) { items = append([]store.Item{}, s.Accounts[user].Items...) })
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "serverTime": a.nowMs()})
}

func contains(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (a *API) starter(w http.ResponseWriter, r *http.Request, user string) {
	var in struct {
		Character int `json:"character"`
		Paint     int `json:"paint"`
		Dye       int `json:"dye"`
	}
	if err := readJSON(r, &in); err != nil {
		a.writeErr(w, err)
		return
	}
	rules := a.cfg.Rules
	if !contains(rules.StarterCharacters, in.Character) || !contains(rules.StarterPaints, in.Paint) ||
		!contains(rules.StarterDyes, in.Dye) {
		writeError(w, http.StatusBadRequest, "INVALID_STARTER")
		return
	}
	var body map[string]any
	err := a.store.Update(func(s *store.State) error {
		acc := s.Accounts[user]
		if acc.Onboarded {
			return fail(http.StatusConflict, "STARTER_ALREADY_CLAIMED")
		}
		acc.Items = append(acc.Items,
			store.Item{Category: categoryCharacter, ItemID: in.Character, Quantity: 1, Source: "starter"},
			store.Item{Category: categoryPaint, ItemID: in.Paint, Quantity: 1, Source: "starter"},
			store.Item{Category: categoryKart, ItemID: 0, SystemKey: "practiceKart", Quantity: 1, Source: "starter"},
			store.Item{Category: categoryDye, ItemID: in.Dye, Quantity: 1, Source: "starter"},
		)
		acc.Onboarded = true
		body = a.summary(acc)
		return nil
	})
	if err != nil {
		a.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// getProfile is GET /api/account/profile: the stored document, or 404
// PROFILE_NOT_FOUND before the client's first save (the client then builds
// its default profile and saves it).
func (a *API) getProfile(w http.ResponseWriter, r *http.Request, user string) {
	var doc json.RawMessage
	a.store.View(func(s *store.State) { doc = append(json.RawMessage(nil), s.Accounts[user].Profile...) })
	if len(doc) == 0 {
		writeError(w, http.StatusNotFound, "PROFILE_NOT_FOUND")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(doc)
}

// putProfile is PUT /api/account/profile. The document must be a JSON object
// with an equipment object. Upstream also checks that equipped shop items are
// owned; offline there is no shop, so the document is stored as sent.
func (a *API) putProfile(w http.ResponseWriter, r *http.Request, user string) {
	var doc map[string]json.RawMessage
	if err := readJSON(r, &doc); err != nil {
		a.writeErr(w, err)
		return
	}
	eq, ok := doc["equipment"]
	if !ok || len(eq) == 0 || eq[0] != '{' {
		writeError(w, http.StatusBadRequest, "INVALID_PROFILE")
		return
	}
	encoded, err := json.Marshal(doc)
	if err == nil {
		err = a.store.Update(func(s *store.State) error {
			s.Accounts[user].Profile = encoded
			return nil
		})
	}
	if err != nil {
		a.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- diagnostics ----

func (a *API) unsupportedPath(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if len(a.unsupported) < 512 {
		a.unsupported[r.Method+" "+r.URL.Path]++
	}
	a.mu.Unlock()
	writeError(w, http.StatusNotFound, "OFFLINE_UNSUPPORTED")
}

func (a *API) diagnostics(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	paths := make([]map[string]any, 0, len(a.unsupported))
	for p, n := range a.unsupported {
		paths = append(paths, map[string]any{"path": p, "count": n})
	}
	a.mu.Unlock()
	sort.Slice(paths, func(i, j int) bool { return paths[i]["path"].(string) < paths[j]["path"].(string) })
	writeJSON(w, http.StatusOK, map[string]any{"unsupported": paths})
}

// launchChallenge is 16–64 bytes of base64url without padding.
var launchChallenge = regexp.MustCompile(`^[A-Za-z0-9_-]{22,86}$`)

func (a *API) healthz(w http.ResponseWriter, r *http.Request) {
	body := map[string]any{"ok": true, "offline": true}
	if challenge := r.Header.Get("X-KartSim-Launch-Challenge"); challenge != "" && len(a.cfg.LaunchKey) > 0 {
		if !launchChallenge.MatchString(challenge) {
			writeError(w, http.StatusBadRequest, "INVALID_CHALLENGE")
			return
		}
		mac := hmac.New(sha256.New, a.cfg.LaunchKey)
		mac.Write([]byte("kartsim-local/health\n" + a.cfg.Origin + "\n" + challenge))
		body["launchProof"] = base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	}
	writeJSON(w, http.StatusOK, body)
}
