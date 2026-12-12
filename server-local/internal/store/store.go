// Package store is the offline save: one JSON document on local storage,
// replaced atomically (write temp file, fsync, rename, fsync directory) on
// every committed change. It replaces the upstream MySQL + Redis pair for a
// single-device, single-player data set; it is not meant for many writers.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// SchemaVersion is the save format version written by this build.
const SchemaVersion = 1

// MaxSettlements bounds the remembered settle request IDs (idempotent retries).
const MaxSettlements = 512

// Wallet holds the three account currencies the client displays.
type Wallet struct {
	Coupon int64 `json:"coupon"`
	Lucci  int64 `json:"lucci"`
	Koin   int64 `json:"koin"`
}

// Item is one owned inventory row.
type Item struct {
	Category  int    `json:"category"`
	ItemID    int    `json:"itemId"`
	SystemKey string `json:"systemKey,omitempty"`
	Quantity  int    `json:"quantity"`
	ExpiresAt *int64 `json:"expiresAt"`
	Source    string `json:"source"`
}

// Account is one local profile.
type Account struct {
	Username     string `json:"username"`
	Nickname     string `json:"nickname"`
	PasswordHash string `json:"passwordHash"`
	CreatedAt    int64  `json:"createdAt"`
	Exp          int64  `json:"exp"`
	Wallet       Wallet `json:"wallet"`
	Onboarded    bool   `json:"onboarded"`
	Items        []Item `json:"items"`
	// Profile is the client's account-bound profile document (equipment,
	// favourites, My Room, garage builds), stored as the client sent it.
	Profile json.RawMessage `json:"profile,omitempty"`
}

// Session maps a stored token hash to an account.
type Session struct {
	Username  string `json:"username"`
	CreatedAt int64  `json:"createdAt"`
}

// Kart is the vehicle a run was driven with, as the client reports it.
type Kart struct {
	ItemID    int    `json:"itemId"`
	SystemKey string `json:"systemKey,omitempty"`
	Name      string `json:"name"`
}

// Record is one best time for (account, track, speed, booster, mode).
type Record struct {
	Username     string `json:"username"`
	TrackID      string `json:"trackId"`
	Speed        int    `json:"speed"`
	Booster      int    `json:"booster"`
	Mode         string `json:"mode"`
	BestMs       int64  `json:"bestMs"`
	Kart         Kart   `json:"kart"`
	CrashCount   int    `json:"crashCount"`
	BoosterCount int    `json:"boosterCount"`
	UpdatedAt    int64  `json:"updatedAt"`
}

// Settlement remembers a settle result so a retried request is not paid twice.
type Settlement struct {
	TrackID   string          `json:"trackId"`
	ElapsedMs int64           `json:"elapsedMs"`
	Response  json.RawMessage `json:"response"`
}

// State is the whole save document.
type State struct {
	Version         int                    `json:"version"`
	Accounts        map[string]*Account    `json:"accounts"`
	Sessions        map[string]Session     `json:"sessions"`
	Records         map[string]*Record     `json:"records"`
	TrackBest       map[string]int64       `json:"trackBest"`
	Daily           map[string]int         `json:"daily"`
	Settlements     map[string]*Settlement `json:"settlements"`
	SettlementOrder []string               `json:"settlementOrder"`
}

func newState() *State {
	s := &State{Version: SchemaVersion}
	s.normalize()
	return s
}

func (s *State) normalize() {
	if s.Accounts == nil {
		s.Accounts = map[string]*Account{}
	}
	if s.Sessions == nil {
		s.Sessions = map[string]Session{}
	}
	if s.Records == nil {
		s.Records = map[string]*Record{}
	}
	if s.TrackBest == nil {
		s.TrackBest = map[string]int64{}
	}
	if s.Daily == nil {
		s.Daily = map[string]int{}
	}
	if s.Settlements == nil {
		s.Settlements = map[string]*Settlement{}
	}
}

// RememberSettlement stores a result under key, dropping the oldest beyond MaxSettlements.
func (s *State) RememberSettlement(key string, value *Settlement) {
	if _, ok := s.Settlements[key]; !ok {
		s.SettlementOrder = append(s.SettlementOrder, key)
	}
	s.Settlements[key] = value
	for len(s.SettlementOrder) > MaxSettlements {
		delete(s.Settlements, s.SettlementOrder[0])
		s.SettlementOrder = s.SettlementOrder[1:]
	}
}

// Store guards the state and persists it. A zero path keeps it in memory.
type Store struct {
	mu    sync.Mutex
	path  string
	state *State
	lock  *os.File // held while open: one writer per save
}

// ErrNewerSchema means the save was written by a newer build.
var ErrNewerSchema = errors.New("store: save file has a newer schema version")

// ErrLocked means another open Store (in this or another process) owns the save.
var ErrLocked = errors.New("store: save is already open by another kartsim-local instance")

// Open loads path, or starts empty when it does not exist yet. A corrupt
// save is reported, never silently replaced. It holds an exclusive lock on
// path+".lock" until Close, so only one Store writes a given save; a second
// Open fails with ErrLocked.
func Open(path string) (st *Store, err error) {
	st = &Store{path: path, state: newState()}
	if path == "" {
		return st, nil
	}
	// The save directory does not exist on a fresh install (Android files/local-saves).
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if st.lock, err = lockFile(path + ".lock"); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			st.releaseLock()
			st = nil
		}
	}()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	var loaded State
	if err := json.Unmarshal(data, &loaded); err != nil {
		return st, fmt.Errorf("store: corrupt save %s: %w", path, err)
	}
	if loaded.Version > SchemaVersion {
		return st, ErrNewerSchema
	}
	loaded.Version = SchemaVersion
	loaded.normalize()
	st.state = &loaded
	return st, nil
}

// Close releases the writer lock. Every Update has already reached disk, so
// there is nothing to flush. The Store must not be used afterwards.
func (st *Store) Close() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.releaseLock()
}

func (st *Store) releaseLock() error {
	if st.lock == nil {
		return nil
	}
	err := st.lock.Close() // closing the descriptor drops the flock
	st.lock = nil
	return err
}

// View runs fn with read access to the state. fn must not keep references.
func (st *Store) View(fn func(*State)) {
	st.mu.Lock()
	defer st.mu.Unlock()
	fn(st.state)
}

// Update runs fn on a copy of the state; when fn succeeds the copy is
// persisted and then becomes current. A failed fn or write changes nothing.
func (st *Store) Update(fn func(*State) error) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	encoded, err := json.Marshal(st.state)
	if err != nil {
		return err
	}
	var draft State
	if err := json.Unmarshal(encoded, &draft); err != nil {
		return err
	}
	draft.normalize()
	if err := fn(&draft); err != nil {
		return err
	}
	if st.path != "" {
		if err := writeAtomic(st.path, &draft); err != nil {
			return err
		}
	}
	st.state = &draft
	return nil
}

func writeAtomic(path string, state *State) error {
	data, err := json.MarshalIndent(state, "", " ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".save-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync() // best effort: not every filesystem supports directory fsync
		d.Close()
	}
	return nil
}
