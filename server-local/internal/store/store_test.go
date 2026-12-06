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
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	again.View(func(s *State) {
		if s.Accounts["a"] == nil || s.Accounts["a"].Wallet.Lucci != 5 {
			t.Fatalf("not persisted: %+v", s.Accounts)
		}
	})
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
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
