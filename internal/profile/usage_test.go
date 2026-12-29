package profile

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFetchUsageParsesWindows(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token-1" {
			t.Errorf("Authorization = %q, want bearer token", r.Header.Get("Authorization"))
		}
		if r.Header.Get("ChatGPT-Account-Id") != "account-1" {
			t.Errorf("ChatGPT-Account-Id = %q, want account-1", r.Header.Get("ChatGPT-Account-Id"))
		}
		fmt.Fprint(w, `{"rate_limit":{"limit_reached":true,`+
			`"primary_window":{"used_percent":74,"limit_window_seconds":18000,"reset_after_seconds":6198},`+
			`"secondary_window":{"used_percent":27,"limit_window_seconds":604800,"reset_after_seconds":11991}}}`)
	}))
	defer server.Close()

	limits, err := fetchUsage(server.Client(), server.URL, "token-1", "account-1")
	if err != nil {
		t.Fatal(err)
	}
	if !limits.LimitReached {
		t.Error("limit_reached was not parsed")
	}
	if limits.Primary == nil || limits.Primary.UsedPercent == nil || *limits.Primary.UsedPercent != 74 {
		t.Fatalf("primary window = %+v, want 74%% used", limits.Primary)
	}
	if limits.Secondary == nil || limits.Secondary.LimitWindowSeconds != 604800 {
		t.Fatalf("secondary window = %+v, want a weekly window", limits.Secondary)
	}
}

func TestFetchUsageExpiredToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	if _, err := fetchUsage(server.Client(), server.URL, "token-1", "account-1"); !errors.Is(err, errUsageExpired) {
		t.Fatalf("fetchUsage() error = %v, want errUsageExpired", err)
	}
}

func TestDecodeRateLimitFallbacks(t *testing.T) {
	snake := []byte(`{"rate_limits":{"primary_window":{"used_percent":10}}}`)
	if limits := decodeRateLimit(snake); limits == nil || limits.Primary == nil {
		t.Fatalf("decodeRateLimit(%s) = %+v, want a primary window", snake, limits)
	}
	camel := []byte(`{"rateLimit":{"limitReached":true,"primaryWindow":{"usedPercent":10}}}`)
	limits := decodeRateLimit(camel)
	if limits == nil || limits.Primary == nil || limits.Primary.UsedPercent == nil || *limits.Primary.UsedPercent != 10 {
		t.Fatalf("decodeRateLimit(%s) = %+v, want a camelCase primary window", camel, limits)
	}
	if limits := decodeRateLimit([]byte(`{}`)); limits != nil {
		t.Fatalf("decodeRateLimit(empty) = %+v, want nil", limits)
	}
}

func TestProfileUsageClassification(t *testing.T) {
	s := Store{t.TempDir()}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"rate_limit":{"primary_window":{"used_percent":50,"limit_window_seconds":18000,"reset_after_seconds":100}}}`)
	}))
	defer server.Close()

	if got := profileUsageFor(s, server.Client(), server.URL, "work").Status; got != "signed-out" {
		t.Fatalf("profile without auth.json: status = %q, want signed-out", got)
	}
	if err := s.Add("work"); err != nil {
		t.Fatal(err)
	}
	writeAuth := func(content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(s.home("work"), "auth.json"), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeAuth(`{"OPENAI_API_KEY":"sk-test","tokens":null}`)
	if got := profileUsageFor(s, server.Client(), server.URL, "work").Status; got != "api-key" {
		t.Fatalf("API key profile: status = %q, want api-key", got)
	}
	writeAuth(`{"tokens":{"access_token":"token-1","account_id":"account-1"}}`)
	usage := profileUsageFor(s, server.Client(), server.URL, "work")
	if usage.Status != "ok" || usage.Primary == nil {
		t.Fatalf("ChatGPT profile: %+v, want ok with a primary window", usage)
	}
	t.Setenv("CODEX_HOME", filepath.Join(s.root, "elsewhere"))
	if got := profileUsageFor(s, server.Client(), server.URL, defaultProfile).Status; got != "signed-out" {
		t.Fatalf("default profile with empty CODEX_HOME: status = %q, want signed-out", got)
	}
}

func TestRenderUsage(t *testing.T) {
	used := func(percent float64, reset int64) *usageWindow {
		return &usageWindow{UsedPercent: &percent, LimitWindowSeconds: 18000, ResetAfterSeconds: reset}
	}
	results := []profileUsage{
		{
			Name:         "personal",
			Status:       "ok",
			LimitReached: true,
			Primary:      used(74, 1980),
			Secondary:    &usageWindow{UsedPercent: floatPtr(27), LimitWindowSeconds: 604800, ResetAfterSeconds: 11991},
		},
		{Name: "work", Status: "signed-out"},
	}
	output := renderUsage(results, false)
	if strings.Contains(output, "\x1b[") {
		t.Fatalf("renderUsage emitted ANSI codes with color disabled:\n%s", output)
	}
	for _, want := range []string{
		"personal",
		"5h    resets in 33m",
		strings.Repeat("█", 14),
		"26% left",
		"limit reached",
		"week  resets in 3h 19m",
		"73% left",
		"work: not signed in; run cx login work",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("renderUsage() missing %q in:\n%s", want, output)
		}
	}
	colored := renderUsage(results, true)
	if !strings.Contains(colored, ansiRed) || !strings.Contains(colored, ansiBold+ansiYellow) {
		t.Fatalf("renderUsage(color) missing ANSI styling:\n%s", colored)
	}
}

func floatPtr(value float64) *float64 {
	return &value
}
