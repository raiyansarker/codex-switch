package profile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestProfileLifecycle(t *testing.T) {
	s := Store{t.TempDir()}
	for _, name := range []string{"../escape", "default", "Work", ""} {
		if err := s.Add(name); err == nil {
			t.Fatalf("add accepted invalid profile name %q", name)
		}
	}
	if err := s.Add("work"); err != nil {
		t.Fatal(err)
	}
	if err := s.Add("personal"); err != nil {
		t.Fatal(err)
	}
	if err := s.Add("work"); err == nil {
		t.Fatal("duplicate profile was accepted")
	}
	config, err := os.ReadFile(filepath.Join(s.home("work"), "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(config) != "cli_auth_credentials_store = \"file\"\n" {
		t.Fatalf("unexpected profile config: %q", config)
	}
	info, err := os.Stat(s.home("work"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0700 {
		t.Fatalf("profile directory permissions: %o, want 700", info.Mode().Perm())
	}
	checkList := func(want ...string) {
		t.Helper()
		got, err := s.List()
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("list() = %v, %v; want %v", got, err, want)
		}
	}
	checkList("default", "personal", "work")
	if err := s.Remove("work"); err != nil {
		t.Fatal(err)
	}
	if err := s.require("work"); err == nil {
		t.Fatal("deleted profile still exists")
	}
	checkList("default", "personal")
}

func TestProfileLockPreventsDeletionWhileInUse(t *testing.T) {
	s := Store{t.TempDir()}
	if err := s.Add("work"); err != nil {
		t.Fatal(err)
	}
	first, err := s.lock("work", syscall.LOCK_SH)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := s.lock("work", syscall.LOCK_SH)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := s.Remove("work"); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("remove while two launches are active: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("work"); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("remove while one launch is active: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("work"); err != nil {
		t.Fatalf("remove after both launches exit: %v", err)
	}
}
