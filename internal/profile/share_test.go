package profile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeProfileFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestShareMergesProfiles(t *testing.T) {
	s := Store{t.TempDir()}
	if err := s.Add("work"); err != nil {
		t.Fatal(err)
	}
	if err := s.Add("uni"); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, filepath.Join(s.home("work"), "sessions/2026/01/01/rollout-1-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee.jsonl"), "work chat\n")
	writeProfileFile(t, filepath.Join(s.home("work"), "history.jsonl"), "h1\nh2\n")
	writeProfileFile(t, filepath.Join(s.home("work"), "session_index.jsonl"), `{"id":"a","thread_name":"Work thread","updated_at":"2026-01-01T10:00:00Z"}`+"\n")
	writeProfileFile(t, filepath.Join(s.home("work"), "state_5.sqlite"), "work index")

	linked, already, err := s.shareProfile("work")
	if err != nil || already {
		t.Fatalf("shareProfile(work) = %v, %v, %v", linked, already, err)
	}
	// archived_sessions is absent here, so only sessions plus the files link.
	if len(linked) != 1+len(sharedChatFiles) {
		t.Fatalf("linked items = %v, want sessions and every chat file", linked)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(s.home("work"), "sessions"))
	want, _ := filepath.EvalSymlinks(filepath.Join(s.sharedRoot(), "sessions"))
	if err != nil || resolved != want {
		t.Fatalf("work sessions resolves to %q, %v; want %q", resolved, err, want)
	}
	if target, err := os.Readlink(filepath.Join(s.home("work"), "history.jsonl")); err != nil || target != filepath.Join("..", "..", "shared", "history.jsonl") {
		t.Fatalf("history.jsonl target = %q, %v", target, err)
	}
	// The sqlite index is intentionally not shared.
	if _, err := os.Lstat(filepath.Join(s.home("work"), "state_5.sqlite")); err != nil {
		t.Fatalf("state_5.sqlite should stay per-profile: %v", err)
	}

	writeProfileFile(t, filepath.Join(s.home("uni"), "sessions/2026/01/02/rollout-2-11111111-2222-3333-4444-555555555555.jsonl"), "uni chat\n")
	writeProfileFile(t, filepath.Join(s.home("uni"), "history.jsonl"), "h2\nh3\n")
	writeProfileFile(t, filepath.Join(s.home("uni"), "session_index.jsonl"), `{"id":"a","thread_name":"Work thread","updated_at":"2026-01-01T11:00:00Z"}`+"\n")
	if _, already, err := s.shareProfile("uni"); err != nil || already {
		t.Fatalf("shareProfile(uni) = _, %v, %v", already, err)
	}

	check := func(path, want string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Fatalf("%s = %q, want %q", path, data, want)
		}
	}
	check(filepath.Join(s.sharedRoot(), "sessions/2026/01/01/rollout-1-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee.jsonl"), "work chat\n")
	check(filepath.Join(s.sharedRoot(), "sessions/2026/01/02/rollout-2-11111111-2222-3333-4444-555555555555.jsonl"), "uni chat\n")
	check(filepath.Join(s.sharedRoot(), "history.jsonl"), "h1\nh2\nh3\n")
	check(filepath.Join(s.sharedRoot(), "session_index.jsonl"),
		`{"id":"a","thread_name":"Work thread","updated_at":"2026-01-01T10:00:00Z"}`+"\n"+
			`{"id":"a","thread_name":"Work thread","updated_at":"2026-01-01T11:00:00Z"}`+"\n")

	if _, already, err := s.shareProfile("work"); err != nil || !already {
		t.Fatalf("second share = already %v, err %v; want idempotent", already, err)
	}
}

func TestShareDefaultUsesAbsoluteTarget(t *testing.T) {
	s := Store{t.TempDir()}
	codexHome := filepath.Join(t.TempDir(), "codexhome")
	writeProfileFile(t, filepath.Join(codexHome, "sessions/2026/03/04/rollout-3-99999999-8888-7777-6666-555555555555.jsonl"), "default chat\n")
	t.Setenv("CODEX_HOME", codexHome)

	if _, already, err := s.shareProfile(defaultProfile); err != nil || already {
		t.Fatalf("shareProfile(default) = _, %v, %v", already, err)
	}
	target, err := os.Readlink(filepath.Join(codexHome, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(target) || target != filepath.Join(s.sharedRoot(), "sessions") {
		t.Fatalf("default sessions target = %q, want %q", target, filepath.Join(s.sharedRoot(), "sessions"))
	}
}

func TestAddLinksNewProfileWhenPoolExists(t *testing.T) {
	s := Store{t.TempDir()}
	if err := s.Add("work"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(s.home("work"), "sessions")); err == nil {
		t.Fatal("profile should not be shared before the pool exists")
	}
	if err := os.MkdirAll(filepath.Join(s.sharedRoot(), "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.Add("uni"); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(s.home("uni"), "sessions"))
	want, _ := filepath.EvalSymlinks(filepath.Join(s.sharedRoot(), "sessions"))
	if err != nil || resolved != want {
		t.Fatalf("uni sessions = %q, %v; want auto-linked to the pool", resolved, err)
	}
}

func TestDeleteKeepsSharedChats(t *testing.T) {
	s := Store{t.TempDir()}
	if err := s.Add("work"); err != nil {
		t.Fatal(err)
	}
	writeProfileFile(t, filepath.Join(s.home("work"), "sessions/2026/05/06/rollout-4-12121212-3434-5656-7878-909090909090.jsonl"), "keep me\n")
	if _, _, err := s.shareProfile("work"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("work"); err != nil {
		t.Fatal(err)
	}
	if err := s.require("work"); err == nil {
		t.Fatal("profile still exists after delete")
	}
	data, err := os.ReadFile(filepath.Join(s.sharedRoot(), "sessions/2026/05/06/rollout-4-12121212-3434-5656-7878-909090909090.jsonl"))
	if err != nil || string(data) != "keep me\n" {
		t.Fatalf("shared chat lost after delete: %q, %v", data, err)
	}
}

func TestChatsOutput(t *testing.T) {
	s := Store{t.TempDir()}
	if err := os.MkdirAll(filepath.Join(s.sharedRoot(), "sessions"), 0700); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(s.sharedRoot(), "session_index.jsonl")
	writeProfileFile(t, index, strings.Join([]string{
		`{"id":"old","thread_name":"Old chat","updated_at":"2026-01-01T08:00:00Z"}`,
		`{"id":"new","thread_name":"Fix login flow","updated_at":"2026-06-01T12:00:00Z"}`,
		`{"id":"new","thread_name":"Fix login flow","updated_at":"2026-06-01T13:00:00Z"}`,
		"not json",
		`{"id":"quiet","thread_name":"","updated_at":""}`,
	}, "\n")+"\n")

	output, err := chatsOutput(s, "")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) != 3 {
		t.Fatalf("chats listed %d lines, want 3:\n%s", len(lines), output)
	}
	if !strings.HasPrefix(lines[0], "2026-06-01 13:00  new  Fix login flow") {
		t.Fatalf("newest chat first: %q", lines[0])
	}
	if !strings.HasSuffix(lines[2], "(unnamed)") {
		t.Fatalf("unnamed chat: %q", lines[2])
	}

	filtered, err := chatsOutput(s, "login")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(filtered, "\n") != 1 || !strings.Contains(filtered, "new") {
		t.Fatalf("query filter output = %q", filtered)
	}
	if _, err := chatsOutput(s, "no-match-xyz"); err == nil {
		t.Fatal("expected an error for a query with no matches")
	}
}

func TestChatsFallsBackToRolloutNames(t *testing.T) {
	s := Store{t.TempDir()}
	sessions := filepath.Join(s.sharedRoot(), "sessions/2026/02/03")
	writeProfileFile(t, filepath.Join(sessions, "rollout-2026-02-03T10-11-12-abcdefab-1234-5678-9abc-def012345678.jsonl"), "{}\n")

	output, err := chatsOutput(s, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "abcdefab-1234-5678-9abc-def012345678") {
		t.Fatalf("rollout fallback output = %q", output)
	}
}
