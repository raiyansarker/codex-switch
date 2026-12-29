package profile

import (
	"slices"
	"testing"
)

func TestProfileEnvIsolatesCredentials(t *testing.T) {
	env := []string{
		"PATH=/usr/bin",
		"CODEX_HOME=/default",
		"CODEX_ACCESS_TOKEN=sample",
		"CODEX_API_KEY=sample",
		"OPENAI_API_KEY=sample",
		"OPENAI_IDENTITY_TOKEN_FILE=/default/token",
		"TERM=xterm",
	}
	got := profileEnv(env, "/profiles/work")
	want := []string{"PATH=/usr/bin", "TERM=xterm", "CODEX_HOME=/profiles/work"}
	if !slices.Equal(got, want) {
		t.Fatalf("profileEnv() = %v, want %v", got, want)
	}
	if env[1] != "CODEX_HOME=/default" {
		t.Fatal("profileEnv modified its input")
	}
}
