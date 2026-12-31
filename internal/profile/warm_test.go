package profile

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func writeAuth(t *testing.T, home, token string) {
	t.Helper()
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	auth := `{"tokens":{"access_token":"` + token + `","account_id":"account-1"}}`
	if err := os.WriteFile(filepath.Join(home, "auth.json"), []byte(auth), 0600); err != nil {
		t.Fatal(err)
	}
}

// fakeCodex puts a stub codex first on PATH and returns a path the stub
// records its arguments to.
func fakeCodex(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\n"+script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return filepath.Join(dir, "record")
}

func captureStdout(t *testing.T, run func() error) string {
	t.Helper()
	old := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	runErr := run()
	writer.Close()
	os.Stdout = old
	out, readErr := io.ReadAll(reader)
	reader.Close()
	if runErr != nil {
		t.Fatalf("command failed: %v", runErr)
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(out)
}

func TestUntouchedWindow(t *testing.T) {
	zero, used := 0.0, 43.0
	for _, test := range []struct {
		name   string
		window *usageWindow
		want   bool
	}{
		{"missing", nil, false},
		{"full reset", &usageWindow{UsedPercent: &zero, LimitWindowSeconds: 18000, ResetAfterSeconds: 18000}, true},
		{"clock running, nothing spent", &usageWindow{UsedPercent: &zero, LimitWindowSeconds: 18000, ResetAfterSeconds: 14066}, false},
		{"partly spent", &usageWindow{UsedPercent: &used, LimitWindowSeconds: 18000, ResetAfterSeconds: 14069}, false},
		{"unknown length", &usageWindow{UsedPercent: &zero}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := untouchedWindow(test.window); got != test.want {
				t.Fatalf("untouchedWindow() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestPlanWarm(t *testing.T) {
	zero, used := 0.0, 43.0
	untouched := &usageWindow{UsedPercent: &zero, LimitWindowSeconds: 18000, ResetAfterSeconds: 18000}
	running := &usageWindow{UsedPercent: &zero, LimitWindowSeconds: 18000, ResetAfterSeconds: 14066}
	for _, test := range []struct {
		name        string
		result      profileUsage
		forced      bool
		wantStart   bool
		wantDetail  string
		detailCheck string
	}{
		{name: "untouched window", result: profileUsage{Name: "a", Status: "ok", Primary: untouched}, wantStart: true},
		{name: "already counting", result: profileUsage{Name: "a", Status: "ok", Primary: running}, wantDetail: "already counting"},
		{name: "forced while counting", result: profileUsage{Name: "a", Status: "ok", Primary: running}, forced: true, wantStart: true},
		{
			name:       "partly spent",
			result:     profileUsage{Name: "a", Status: "ok", Primary: &usageWindow{UsedPercent: &used, LimitWindowSeconds: 18000, ResetAfterSeconds: 14069}},
			wantDetail: "already counting",
		},
		{
			name:       "limit reached",
			result:     profileUsage{Name: "a", Status: "ok", LimitReached: true, Primary: untouched},
			wantDetail: "limit already reached",
		},
		{name: "api key", result: profileUsage{Name: "a", Status: "api-key"}, wantDetail: "no plan windows"},
		{name: "signed out", result: profileUsage{Name: "a", Status: "signed-out"}, wantDetail: "not signed in"},
		{name: "expired", result: profileUsage{Name: "uni", Status: "expired"}, wantDetail: "cx login uni"},
		{name: "expired default", result: profileUsage{Name: "default", Status: "expired"}, wantDetail: "codex login"},
		{name: "unreachable", result: profileUsage{Name: "a", Status: "error", Detail: "boom"}, wantDetail: "boom"},
		{name: "no window", result: profileUsage{Name: "a", Status: "ok"}, wantDetail: "no 5-hour window"},
	} {
		t.Run(test.name, func(t *testing.T) {
			forced := map[string]bool{}
			if test.forced {
				forced[test.result.Name] = true
			}
			steps := planWarm([]profileUsage{test.result}, forced)
			if len(steps) != 1 {
				t.Fatalf("planWarm() returned %d steps, want 1", len(steps))
			}
			if steps[0].Start != test.wantStart {
				t.Fatalf("start = %v, want %v (detail %q)", steps[0].Start, test.wantStart, steps[0].Detail)
			}
			if test.wantDetail != "" && !strings.Contains(steps[0].Detail, test.wantDetail) {
				t.Fatalf("detail = %q, want it to mention %q", steps[0].Detail, test.wantDetail)
			}
		})
	}
}

func TestWarmProfileSendsEphemeralTurn(t *testing.T) {
	record := fakeCodex(t, "printf '%s\\n' \"$@\" > \"$RECORD.args\"\nenv > \"$RECORD.env\"\n")
	t.Setenv("RECORD", record)
	t.Setenv("CODEX_ACCESS_TOKEN", "inherited-secret")
	t.Setenv("OPENAI_API_KEY", "inherited-secret")

	s := Store{t.TempDir()}
	if err := s.Add("work"); err != nil {
		t.Fatal(err)
	}
	writeAuth(t, s.home("work"), "token-1")

	if err := s.warmProfile("work", 5*time.Second); err != nil {
		t.Fatal(err)
	}

	args, err := os.ReadFile(record + ".args")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"exec", "--ephemeral", "--skip-git-repo-check", "-s\nread-only", "--color\nnever", warmPrompt} {
		if !strings.Contains(string(args), want) {
			t.Fatalf("codex args = %q, want it to contain %q", args, want)
		}
	}
	env, err := os.ReadFile(record + ".env")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env), "CODEX_HOME="+s.home("work")) {
		t.Fatalf("environment is missing this profile's CODEX_HOME: %q", env)
	}
	for _, leak := range []string{"CODEX_ACCESS_TOKEN=", "OPENAI_API_KEY="} {
		if strings.Contains(string(env), leak) {
			t.Fatalf("warm-up inherited %s from the caller", leak)
		}
	}
}

func TestWarmProfileReportsCodexFailure(t *testing.T) {
	fakeCodex(t, "echo 'error: not logged in' >&2\nexit 1\n")
	s := Store{t.TempDir()}
	if err := s.Add("work"); err != nil {
		t.Fatal(err)
	}
	writeAuth(t, s.home("work"), "token-1")

	err := s.warmProfile("work", 5*time.Second)
	if err == nil || !strings.Contains(err.Error(), "not logged in") {
		t.Fatalf("warmProfile() error = %v, want the CLI's own message", err)
	}
}

func TestWarmProfileTimesOut(t *testing.T) {
	fakeCodex(t, "sleep 5\n")
	s := Store{t.TempDir()}
	if err := s.Add("work"); err != nil {
		t.Fatal(err)
	}
	writeAuth(t, s.home("work"), "token-1")

	err := s.warmProfile("work", 100*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "no answer within") {
		t.Fatalf("warmProfile() error = %v, want a timeout", err)
	}
}

func TestWarmProfileRefusesBusyProfile(t *testing.T) {
	record := fakeCodex(t, "touch \"$RECORD.ran\"\n")
	t.Setenv("RECORD", record)
	s := Store{t.TempDir()}
	if err := s.Add("work"); err != nil {
		t.Fatal(err)
	}
	writeAuth(t, s.home("work"), "token-1")

	lock, err := s.lock("work", syscall.LOCK_EX)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()

	if err := s.warmProfile("work", 5*time.Second); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("warmProfile() error = %v, want the profile to be reported in use", err)
	}
	if _, err := os.Stat(record + ".ran"); err == nil {
		t.Fatal("a warm-up ran for a profile that was already in use")
	}
}

// usageServer answers with the rate-limit payload from the given windows and
// counts the requests it served.
type usageServer struct {
	*httptest.Server
	mu    sync.Mutex
	calls int
}

func newUsageServer(t *testing.T, windowFor func(call int) string) *usageServer {
	t.Helper()
	server := &usageServer{}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		server.mu.Lock()
		server.calls++
		call := server.calls
		server.mu.Unlock()
		io.WriteString(w, windowFor(call))
	}))
	t.Cleanup(server.Close)
	old := usageAddress
	usageAddress = server.URL
	t.Cleanup(func() { usageAddress = old })
	return server
}

const untouchedPayload = `{"rate_limit":{"limit_reached":false,"primary_window":{"used_percent":0,"limit_window_seconds":18000,"reset_after_seconds":18000}}}`

const runningPayload = `{"rate_limit":{"limit_reached":false,"primary_window":{"used_percent":0,"limit_window_seconds":18000,"reset_after_seconds":17900}}}`

func startTestStore(t *testing.T) Store {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	s := Store{t.TempDir()}
	if err := s.Add("fresh"); err != nil {
		t.Fatal(err)
	}
	if err := s.Add("busy"); err != nil {
		t.Fatal(err)
	}
	writeAuth(t, s.home("fresh"), "token-1")
	writeAuth(t, s.home("busy"), "token-1")
	return s
}

func TestRunStartDryRunSendsNothing(t *testing.T) {
	record := fakeCodex(t, "touch \"$RECORD.ran\"\n")
	t.Setenv("RECORD", record)
	newUsageServer(t, func(int) string { return untouchedPayload })
	s := startTestStore(t)

	out := captureStdout(t, func() error { return s.RunStart([]string{"--dry-run"}) })
	if !strings.Contains(out, "would send one request to start the 5-hour window") {
		t.Fatalf("output = %q, want a dry-run notice", out)
	}
	if _, err := os.Stat(record + ".ran"); err == nil {
		t.Fatal("--dry-run sent a request")
	}
}

func TestRunStartStartsWindowAndConfirmsIt(t *testing.T) {
	record := fakeCodex(t, "touch \"$RECORD.ran\"\n")
	t.Setenv("RECORD", record)
	server := newUsageServer(t, func(call int) string {
		// The first read is the pre-flight check; later reads confirm the
		// request started the clock.
		if call <= 2 {
			return untouchedPayload
		}
		return runningPayload
	})
	s := startTestStore(t)

	out := captureStdout(t, func() error { return s.RunStart(nil) })
	if !strings.Contains(out, "started the 5-hour window – resets in 4h 58m") {
		t.Fatalf("output = %q, want the started window and its reset", out)
	}
	if _, err := os.Stat(record + ".ran"); err != nil {
		t.Fatal("no warm-up request was sent")
	}
	if server.calls < 3 {
		t.Fatalf("usage was read %d times, want a pre-flight and a confirmation read", server.calls)
	}
}

func TestRunStartSkipsProfilesThatAreAlreadyCounting(t *testing.T) {
	record := fakeCodex(t, "touch \"$RECORD.ran\"\n")
	t.Setenv("RECORD", record)
	newUsageServer(t, func(int) string {
		return `{"rate_limit":{"primary_window":{"used_percent":0,"limit_window_seconds":18000,"reset_after_seconds":14066}}}`
	})
	s := startTestStore(t)

	out := captureStdout(t, func() error { return s.RunStart(nil) })
	if !strings.Contains(out, "already counting; the 5-hour window resets in 3h 54m") {
		t.Fatalf("output = %q, want the running window to be reported", out)
	}
	if _, err := os.Stat(record + ".ran"); err == nil {
		t.Fatal("a warm-up ran for a profile that was already counting")
	}
}
