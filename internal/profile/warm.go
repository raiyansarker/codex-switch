package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// ChatGPT starts a plan's 5-hour window at the first counted request, not on a
// wall clock. Until then the window reports its full length as its reset, so
// nothing counts down and the account sits on 100% indefinitely. Sending one
// minimal turn starts the clock.
const warmPrompt = "Reply with the single word: ready."

const warmTimeout = 60 * time.Second

type warmStep struct {
	Name    string
	Start   bool
	Detail  string
	Window  *usageWindow
	Failed  bool
	Started bool
}

// untouchedWindow reports whether a plan window has not started counting yet.
// An untouched window reports the whole window as its remaining reset.
func untouchedWindow(window *usageWindow) bool {
	if window == nil || window.LimitWindowSeconds <= 0 {
		return false
	}
	if window.UsedPercent != nil && *window.UsedPercent > 0 {
		return false
	}
	return window.ResetAfterSeconds >= window.LimitWindowSeconds
}

func usedPercent(window *usageWindow) float64 {
	if window == nil || window.UsedPercent == nil {
		return 0
	}
	return *window.UsedPercent
}

// planWarm decides, per profile, whether cx start should spend a request.
// Profiles named on the command line are forced, because usage data can lag or
// be unavailable while the account still has a window to start.
func planWarm(results []profileUsage, forced map[string]bool) []warmStep {
	steps := make([]warmStep, 0, len(results))
	for _, result := range results {
		step := warmStep{Name: result.Name, Window: result.Primary}
		switch result.Status {
		case "signed-out":
			step.Detail = "not signed in"
		case "api-key":
			step.Detail = "API key sign-in has no plan windows"
		case "expired":
			step.Detail = "sign-in expired; run " + loginCommand(result.Name)
		case "error":
			step.Detail = "usage unavailable: " + result.Detail
		case "ok":
			step.Detail = ""
			switch {
			case result.LimitReached:
				step.Detail = "limit already reached; wait for the reset"
			case result.Primary == nil:
				step.Detail = "no 5-hour window reported"
			case untouchedWindow(result.Primary):
				step.Start = true
			case forced[result.Name]:
				step.Start = true
			default:
				step.Detail = fmt.Sprintf("already counting; the 5-hour window resets in %s",
					humanizeSeconds(result.Primary.ResetAfterSeconds))
			}
		default:
			step.Detail = "usage unavailable"
		}
		steps = append(steps, step)
	}
	return steps
}

func loginCommand(name string) string {
	if name == defaultProfile {
		return "codex login"
	}
	return "cx login " + name
}

// warmProfile sends one minimal turn as the profile. The request goes through
// the Codex CLI because Codex refreshes and rewrites that profile's auth.json;
// a hand-rolled request to the usage endpoint cannot do that.
func (s Store) warmProfile(name string, timeout time.Duration) error {
	path, err := exec.LookPath("codex")
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("codex was not found on PATH; install the Codex CLI first")
	}
	if err != nil {
		return err
	}
	var lock *os.File
	if name != defaultProfile {
		lock, err = s.lock(name, syscall.LOCK_SH)
		if err != nil {
			return err
		}
		defer lock.Close()
		if err := s.require(name); err != nil {
			return err
		}
	}
	// Run somewhere harmless so a warm-up turn never sees a project checkout.
	dir, err := os.MkdirTemp("", "cx-start-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// The profile's own config.toml carries its credential-storage setting, so
	// user config stays enabled; only session files are skipped.
	cmd := exec.CommandContext(ctx, path,
		"exec", "--ephemeral", "--skip-git-repo-check",
		"-s", "read-only", "--color", "never", warmPrompt)
	cmd.Dir = dir
	cmd.Stdout = io.Discard
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if name != defaultProfile {
		cmd.Env = profileEnv(os.Environ(), s.home(name))
	}
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("no answer within %s", timeout)
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if detail := firstLine(stderr.String()); detail != "" {
				return errors.New(detail)
			}
			return fmt.Errorf("codex exec exited with status %d", exit.ExitCode())
		}
		return fmt.Errorf("launch Codex: %w", err)
	}
	return nil
}

func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

func (s Store) RunStart(args []string) error {
	var names []string
	dryRun, asJSON := false, false
	for _, arg := range args {
		switch {
		case arg == "--dry-run":
			dryRun = true
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "-"):
			return errors.New("usage: cx start [name...] [--dry-run] [--json]")
		default:
			names = append(names, arg)
		}
	}
	forced := make(map[string]bool, len(names))
	if len(names) == 0 {
		listed, err := s.List()
		if err != nil {
			return err
		}
		names = listed
	} else {
		for _, name := range names {
			forced[name] = true
			if name != defaultProfile {
				if err := s.require(name); err != nil {
					return err
				}
			}
		}
	}

	steps := planWarm(collectUsage(s, names), forced)
	if !dryRun {
		if err := s.runWarmSteps(steps); err != nil {
			return err
		}
		steps = refreshWarmSteps(s, steps)
	}

	if asJSON {
		encoded, err := json.MarshalIndent(warmReport(steps, dryRun), "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(encoded))
		return nil
	}
	fmt.Println(renderWarm(steps, dryRun, stdoutColor()))
	for _, step := range steps {
		if step.Failed {
			return fmt.Errorf("%s could not start the 5-hour window", step.Name)
		}
	}
	return nil
}

func (s Store) runWarmSteps(steps []warmStep) error {
	any := false
	for _, step := range steps {
		if step.Start {
			any = true
		}
	}
	if !any {
		return nil
	}
	if _, err := exec.LookPath("codex"); err != nil {
		return errors.New("codex was not found on PATH; install the Codex CLI first")
	}
	// One at a time: a warm-up is a real request, and serial output keeps the
	// per-profile result readable.
	for i := range steps {
		if !steps[i].Start {
			continue
		}
		if err := s.warmProfile(steps[i].Name, warmTimeout); err != nil {
			steps[i].Failed = true
			steps[i].Detail = err.Error()
		}
	}
	return nil
}

// refreshWarmSteps re-reads usage for the profiles it just warmed so the report
// shows the window's new state rather than the stale one.
func refreshWarmSteps(s Store, steps []warmStep) []warmStep {
	started := make([]string, 0, len(steps))
	for _, step := range steps {
		if step.Start && !step.Failed {
			started = append(started, step.Name)
		}
	}
	if len(started) == 0 {
		return steps
	}
	after := make(map[string]profileUsage, len(started))
	for _, result := range collectUsage(s, started) {
		after[result.Name] = result
	}
	for i := range steps {
		result, ok := after[steps[i].Name]
		if !steps[i].Start || !ok {
			continue
		}
		steps[i].Window = result.Primary
		if result.Status == "ok" && result.Primary != nil && !untouchedWindow(result.Primary) {
			steps[i].Started = true
			steps[i].Detail = fmt.Sprintf("started the 5-hour window – resets in %s",
				humanizeSeconds(result.Primary.ResetAfterSeconds))
		} else {
			steps[i].Detail = "request sent, but the window still reports untouched; recheck with cx usage"
		}
	}
	return steps
}

type warmEntry struct {
	Name    string       `json:"name"`
	Action  string       `json:"action"`
	Detail  string       `json:"detail,omitempty"`
	Window  *usageWindow `json:"primary_window,omitempty"`
	Percent *float64     `json:"used_percent,omitempty"`
}

func warmAction(step warmStep, dryRun bool) string {
	switch {
	case step.Failed:
		return "failed"
	case step.Started:
		return "started"
	case step.Start && dryRun:
		return "would-start"
	case step.Start:
		return "sent"
	}
	return "skipped"
}

func warmReport(steps []warmStep, dryRun bool) []warmEntry {
	entries := make([]warmEntry, 0, len(steps))
	for _, step := range steps {
		entry := warmEntry{Name: step.Name, Action: warmAction(step, dryRun), Detail: step.Detail, Window: step.Window}
		if step.Window != nil {
			percent := usedPercent(step.Window)
			entry.Percent = &percent
		}
		entries = append(entries, entry)
	}
	return entries
}

func renderWarm(steps []warmStep, dryRun bool, color bool) string {
	width := 0
	for _, step := range steps {
		width = max(width, len(step.Name))
	}
	lines := make([]string, 0, len(steps))
	for _, step := range steps {
		var note string
		switch {
		case step.Failed:
			note = paint(ansiRed, "could not start: "+step.Detail, color)
		case step.Started:
			note = paint(ansiGreen, step.Detail, color)
		case step.Start && dryRun:
			note = "would send one request to start the 5-hour window"
		case step.Start:
			note = step.Detail
		default:
			note = step.Detail
		}
		if note == "" {
			note = "nothing to do"
		}
		lines = append(lines, fmt.Sprintf("%-*s  %s", width, step.Name, note))
	}
	return strings.Join(lines, "\n")
}
