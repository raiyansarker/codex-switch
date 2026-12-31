package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ChatGPT exposes Codex plan usage through an undocumented endpoint. It may
// change without notice, so treat every failure as a per-profile note rather
// than a command error.
const usageEndpoint = "https://chatgpt.com/backend-api/wham/usage"

// usageAddress is the endpoint the client calls; tests point it at a local
// server so no request leaves the machine.
var usageAddress = usageEndpoint

var errUsageExpired = errors.New("sign-in token was rejected")

type usageWindow struct {
	UsedPercent        *float64 `json:"used_percent"`
	LimitWindowSeconds int64    `json:"limit_window_seconds"`
	ResetAfterSeconds  int64    `json:"reset_after_seconds"`
}

type usageRateLimit struct {
	LimitReached bool         `json:"limit_reached"`
	Primary      *usageWindow `json:"primary_window"`
	Secondary    *usageWindow `json:"secondary_window"`
}

type usagePayload struct {
	RateLimit  *usageRateLimit `json:"rate_limit"`
	RateLimits *usageRateLimit `json:"rate_limits"`
}

// Older deployments returned camelCase keys; keep parsing them.
type usageWindowLegacy struct {
	UsedPercent        *float64 `json:"usedPercent"`
	LimitWindowSeconds int64    `json:"limitWindowSeconds"`
	ResetAfterSeconds  int64    `json:"resetAfterSeconds"`
}

type usageRateLimitLegacy struct {
	LimitReached bool               `json:"limitReached"`
	Primary      *usageWindowLegacy `json:"primaryWindow"`
	Secondary    *usageWindowLegacy `json:"secondaryWindow"`
}

type usagePayloadLegacy struct {
	RateLimit  *usageRateLimitLegacy `json:"rateLimit"`
	RateLimits *usageRateLimitLegacy `json:"rateLimits"`
}

type storedAuth struct {
	APIKey *string `json:"OPENAI_API_KEY"`
	Tokens *struct {
		AccessToken string `json:"access_token"`
		AccountID   string `json:"account_id"`
	} `json:"tokens"`
}

type profileUsage struct {
	Name         string       `json:"name"`
	Status       string       `json:"status"`
	Detail       string       `json:"detail,omitempty"`
	LimitReached bool         `json:"limit_reached,omitempty"`
	Primary      *usageWindow `json:"primary_window,omitempty"`
	Secondary    *usageWindow `json:"secondary_window,omitempty"`
}

func codexHomeFor(s Store, name string) string {
	if name == defaultProfile {
		if home := os.Getenv("CODEX_HOME"); home != "" {
			return home
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		return filepath.Join(home, ".codex")
	}
	return s.home(name)
}

func fetchUsage(client *http.Client, endpoint, accessToken, accountID string) (*usageRateLimit, error) {
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("ChatGPT-Account-Id", accountID)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errUsageExpired
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("usage request failed with status %d", resp.StatusCode)
	}
	limits := decodeRateLimit(body)
	if limits == nil {
		return nil, errors.New("usage response had no rate-limit windows")
	}
	return limits, nil
}

func decodeRateLimit(data []byte) *usageRateLimit {
	var payload usagePayload
	if err := json.Unmarshal(data, &payload); err == nil {
		for _, limits := range []*usageRateLimit{payload.RateLimit, payload.RateLimits} {
			if limits != nil && (limits.Primary != nil || limits.Secondary != nil) {
				return limits
			}
		}
	}
	var legacy usagePayloadLegacy
	if err := json.Unmarshal(data, &legacy); err == nil {
		for _, limits := range []*usageRateLimitLegacy{legacy.RateLimit, legacy.RateLimits} {
			if limits == nil || (limits.Primary == nil && limits.Secondary == nil) {
				continue
			}
			converted := &usageRateLimit{LimitReached: limits.LimitReached}
			convert := func(from *usageWindowLegacy) *usageWindow {
				if from == nil {
					return nil
				}
				return &usageWindow{
					UsedPercent:        from.UsedPercent,
					LimitWindowSeconds: from.LimitWindowSeconds,
					ResetAfterSeconds:  from.ResetAfterSeconds,
				}
			}
			converted.Primary = convert(limits.Primary)
			converted.Secondary = convert(limits.Secondary)
			return converted
		}
	}
	return nil
}

func collectUsage(s Store, names []string) []profileUsage {
	client := &http.Client{Timeout: 10 * time.Second}
	results := make([]profileUsage, len(names))
	var group sync.WaitGroup
	for i, name := range names {
		group.Add(1)
		go func(i int, name string) {
			defer group.Done()
			results[i] = profileUsageFor(s, client, usageAddress, name)
		}(i, name)
	}
	group.Wait()
	return results
}

func profileUsageFor(s Store, client *http.Client, endpoint, name string) profileUsage {
	result := profileUsage{Name: name}
	data, err := os.ReadFile(filepath.Join(codexHomeFor(s, name), "auth.json"))
	if errors.Is(err, os.ErrNotExist) {
		result.Status = "signed-out"
		return result
	}
	if err != nil {
		result.Status = "error"
		result.Detail = fmt.Sprintf("reading auth: %v", err)
		return result
	}
	var auth storedAuth
	if err := json.Unmarshal(data, &auth); err != nil {
		result.Status = "error"
		result.Detail = fmt.Sprintf("parsing auth: %v", err)
		return result
	}
	if auth.Tokens == nil || auth.Tokens.AccessToken == "" {
		result.Status = "api-key"
		return result
	}
	limits, err := fetchUsage(client, endpoint, auth.Tokens.AccessToken, auth.Tokens.AccountID)
	if errors.Is(err, errUsageExpired) {
		result.Status = "expired"
		return result
	}
	if err != nil {
		result.Status = "error"
		result.Detail = err.Error()
		return result
	}
	result.Status = "ok"
	result.LimitReached = limits.LimitReached
	result.Primary = limits.Primary
	result.Secondary = limits.Secondary
	return result
}

func (r profileUsage) fallbackText() string {
	login := "codex login"
	if r.Name != defaultProfile {
		login = "cx login " + r.Name
	}
	switch r.Status {
	case "signed-out":
		return "not signed in; run " + login
	case "api-key":
		return "API key sign-in; pay-as-you-go, with no ChatGPT plan windows"
	case "expired":
		return "sign-in expired; run " + login
	case "error":
		return "error: " + r.Detail
	}
	return r.Detail
}

func windowLabel(seconds int64) string {
	switch seconds {
	case 18000:
		return "5h"
	case 604800:
		return "week"
	case 0:
		return "usage"
	}
	return humanizeSeconds(seconds)
}

func humanizeSeconds(total int64) string {
	if total <= 0 {
		return "now"
	}
	days := total / 86400
	hours := (total % 86400) / 3600
	minutes := (total % 3600) / 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %02dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm", minutes)
	default:
		return "<1m"
	}
}

const usageBarWidth = 20

// Eighth-block rungs let the bar end mid-cell: '░' is empty, '█' is full.
var usageBarRungs = []rune{'░', '▏', '▎', '▍', '▌', '▋', '▊', '▉', '█'}

const (
	ansiReset  = "\x1b[0m"
	ansiRed    = "\x1b[31m"
	ansiYellow = "\x1b[33m"
	ansiGreen  = "\x1b[32m"
	ansiBold   = "\x1b[1m"
)

func paint(code, text string, color bool) string {
	if !color {
		return text
	}
	return code + text + ansiReset
}

func usageBar(used float64) string {
	if used < 0 {
		used = 0
	}
	if used > 100 {
		used = 100
	}
	position := used / 100 * usageBarWidth
	full := int(position)
	fraction := position - float64(full)
	var bar strings.Builder
	for i := 0; i < usageBarWidth; i++ {
		switch {
		case i < full:
			bar.WriteRune('█')
		case i == full:
			rung := int(fraction*8 + 0.5)
			if rung > 8 {
				rung = 8
			}
			bar.WriteRune(usageBarRungs[rung])
		default:
			bar.WriteRune('░')
		}
	}
	return bar.String()
}

func barColor(used float64, limitReached bool) string {
	switch {
	case limitReached || used >= 80:
		return ansiRed
	case used >= 50:
		return ansiYellow
	default:
		return ansiGreen
	}
}

func stdoutColor() bool {
	if _, ok := os.LookupEnv("NO_COLOR"); ok {
		return false
	}
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func renderUsage(results []profileUsage, color bool) string {
	lines := make([]string, 0, len(results))
	for _, result := range results {
		if result.Status != "ok" {
			lines = append(lines, result.Name+": "+result.fallbackText())
			continue
		}
		block := make([]string, 0, 2)
		for _, window := range []*usageWindow{result.Primary, result.Secondary} {
			if window == nil {
				continue
			}
			used := 0.0
			if window.UsedPercent != nil {
				used = *window.UsedPercent
			}
			left := 100 - used
			if left < 0 {
				left = 0
			}
			// Reset time is the number people act on, so it comes first and
			// is highlighted when the window turns over within the hour.
			reset := fmt.Sprintf("resets in %-6s", humanizeSeconds(window.ResetAfterSeconds))
			if color && window.ResetAfterSeconds > 0 && window.ResetAfterSeconds < 3600 {
				reset = ansiBold + ansiYellow + reset + ansiReset
			}
			bar := usageBar(used)
			limitHere := result.LimitReached && window == result.Primary
			if color {
				bar = paint(barColor(used, limitHere), bar, true)
			}
			note := ""
			if limitHere {
				note = "  " + paint(ansiRed, "limit reached", color)
			}
			block = append(block, fmt.Sprintf("  %-5s %s %s %3.0f%% left%s",
				windowLabel(window.LimitWindowSeconds), reset, bar, left, note))
		}
		if len(block) == 0 {
			lines = append(lines, result.Name+": no usage windows reported")
			continue
		}
		lines = append(append(lines, result.Name), block...)
	}
	return strings.Join(lines, "\n")
}

func (s Store) RunUsage(args []string) error {
	name := ""
	asJSON := false
	for _, arg := range args {
		switch {
		case arg == "--json":
			asJSON = true
		case name == "":
			name = arg
		default:
			return errors.New("usage: cx usage [name] [--json]")
		}
	}
	names, err := s.List()
	if name != "" {
		if name != defaultProfile {
			if err := s.require(name); err != nil {
				return err
			}
		}
		names = []string{name}
	} else if err != nil {
		return err
	}
	results := collectUsage(s, names)
	if asJSON {
		encoded, err := json.MarshalIndent(results, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(encoded))
		return nil
	}
	fmt.Println(renderUsage(results, stdoutColor()))
	return nil
}
