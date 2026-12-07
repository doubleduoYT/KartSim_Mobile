package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(func(s *State) error {
		s.Accounts["a"] = &Account{Username: "a", Wallet: Wallet{Lucci: 5}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("save mode %v, want 0600", info.Mode().Perm())
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	again.View(func(s *State) {
		if s.Accounts["a"] == nil || s.Accounts["a"].Wallet.Lucci != 5 {
			t.Fatalf("not persisted: %+v", s.Accounts)
		}
	})
	again.Close()
	entries, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range entries { // the lock file is kept on purpose; removing it would race
		if e.Name() != "save.json" && e.Name() != "save.json.lock" {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

func TestFailedUpdateChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.json")
	st, _ := Open(path)
	boom := errors.New("boom")
	err := st.Update(func(s *State) error {
		s.Accounts["a"] = &Account{Username: "a"}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	st.View(func(s *State) {
		if len(s.Accounts) != 0 {
			t.Fatal("failed update leaked into memory")
		}
	})
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed update was written")
	}
}

func TestCorruptAndNewerSaveAreReported(t *testing.T) {
	dir := t.TempDir()
	corrupt := filepath.Join(dir, "corrupt.json")
	os.WriteFile(corrupt, []byte("{not json"), 0o600)
	if _, err := Open(corrupt); err == nil {
		t.Fatal("corrupt save opened")
	}
	newer := filepath.Join(dir, "newer.json")
	os.WriteFile(newer, []byte(`{"version":99}`), 0o600)
	if _, err := Open(newer); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("got %v", err)
	}
}

func TestSettlementsAreBounded(t *testing.T) {
	st, _ := Open("")
	st.Update(func(s *State) error {
		for i := 0; i < MaxSettlements+10; i++ {
			s.RememberSettlement(string(rune('a'+i%26))+string(rune(i)), &Settlement{})
		}
		if len(s.Settlements) != MaxSettlements || len(s.SettlementOrder) != MaxSettlements {
			t.Fatalf("kept %d/%d", len(s.Settlements), len(s.SettlementOrder))
		}
		return nil
	})
}

func TestSingleWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "save.json")
	first, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := Open(path); !errors.Is(err, ErrLocked) || second != nil {
		t.Fatalf("second open: %v %v, want ErrLocked", second, err)
	}
	if err := first.Update(func(s *State) error { s.Accounts["a"] = &Account{Username: "a"}; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	third, err := Open(path)
	if err != nil {
		t.Fatalf("open after close: %v", err)
	}
	defer third.Close()
	third.View(func(s *State) {
		if s.Accounts["a"] == nil {
			t.Fatal("write before close was lost")
		}
	})
}

func TestFailedOpenReleasesLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "save.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("corrupt save opened")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path) // the failed Open must not keep the lock
	if err != nil {
		t.Fatalf("open after failed open: %v", err)
	}
	st.Close()
}

func TestMemoryStoreHasNoLock(t *testing.T) {
	a, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	b.Close()
}

func TestOpenCreatesMissingSaveDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "files", "local-saves") // fresh install: nothing exists yet
	st, err := Open(filepath.Join(dir, "save.json"))
	if err != nil {
		t.Fatalf("first launch: %v", err)
	}
	defer st.Close()
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("save directory %v %v", info, err)
	}
}
