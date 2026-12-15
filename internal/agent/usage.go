package agent

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const usageCacheTTL = 60 * time.Second

// ProviderUsage describes subscription quota usage for one CLI agent provider.
// For Claude and Gemini, DualRing is true with a 5-hour session outer ring and weekly limit inner ring.
// For Cursor, DualRing is false with a single overall billing-period usage ring.
type ProviderUsage struct {
	weeklyOnly      bool // Missing 5h window is distinct from a fresh session at 0%.
	ProviderID      string  `json:"providerId"`
	Available       bool    `json:"available"`
	DualRing        bool    `json:"dualRing"`
	SessionUsedPct  float64 `json:"sessionUsedPct"`
	SessionResetsAt string  `json:"sessionResetsAt"`
	WeeklyUsedPct   float64 `json:"weeklyUsedPct"`
	WeeklyResetsAt  string  `json:"weeklyResetsAt"`
	OverallUsedPct  float64 `json:"overallUsedPct"`
	OverallResetsAt string  `json:"overallResetsAt"`
	Summary         string  `json:"summary"`
	FetchedAt       string  `json:"fetchedAt"`
	Error           string  `json:"error,omitempty"`
}

type cachedUsage struct {
	usage     ProviderUsage
	fetchedAt time.Time
}

type usageFlight struct {
	done  chan struct{}
	usage ProviderUsage
}

func defaultFetchProviderUsage(id string) ProviderUsage {
	switch id {
	case "claude":
		return fetchClaudeUsage()
	case "cursor":
		return fetchCursorUsage()
	case "openai":
		return fetchOpenAIUsage()
	default:
		return fetchGeminiUsage()
	}
}

// GetProviderUsage fetches (or returns cached) subscription usage for gemini, claude, or cursor.
// Concurrent calls for the same provider share a single in-flight fetch so subprocesses/HTTP calls never stampede.
func (r *Runner) GetProviderUsage(providerID string, forceRefresh bool) ProviderUsage {
	id := strings.ToLower(strings.TrimSpace(providerID))
	if id == "" {
		id = "gemini"
	}

	r.usageMu.Lock()
	if !forceRefresh {
		if entry, ok := r.usageCache[id]; ok && time.Since(entry.fetchedAt) < usageCacheTTL {
			u := entry.usage
			r.usageMu.Unlock()
			return u
		}
	}
	if flight, ok := r.usageInFlight[id]; ok {
		r.usageMu.Unlock()
		<-flight.done
		return flight.usage
	}
	if r.usageInFlight == nil {
		r.usageInFlight = make(map[string]*usageFlight)
	}
	flight := &usageFlight{done: make(chan struct{})}
	r.usageInFlight[id] = flight
	fetcher := r.usageFetcher
	r.usageMu.Unlock()

	if fetcher == nil {
		fetcher = defaultFetchProviderUsage
	}
	u := fetcher(id)
	u.ProviderID = id
	u.FetchedAt = time.Now().UTC().Format(time.RFC3339)

	// Cache successful reads (and briefly cache errors to avoid tight retry loops).
	r.usageMu.Lock()
	if r.usageCache == nil {
		r.usageCache = make(map[string]cachedUsage)
	}
	ttlTime := time.Now()
	if !u.Available {
		// Retry errors sooner (~15s) than successful fetches (60s).
		ttlTime = ttlTime.Add(-(usageCacheTTL - 15*time.Second))
	}
	r.usageCache[id] = cachedUsage{usage: u, fetchedAt: ttlTime}
	flight.usage = u
	delete(r.usageInFlight, id)
	close(flight.done)
	r.usageMu.Unlock()

	return u
}

func clampPct(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return math.Round(v*10) / 10
}

// --- Gemini (agy usage --json) ---

func fetchGeminiUsage() ProviderUsage {
	base := ProviderUsage{ProviderID: "gemini", DualRing: true}
	agyBin, err := findAgyBinary()
	if err != nil {
		base.Error = err.Error()
		return base
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, agyBin, "usage", "--json")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	out, err := cmd.Output()
	if err != nil {
		base.Error = fmt.Sprintf("agy usage failed: %v", err)
		return base
	}
	return parseGeminiUsageJSON(out)
}

func parseGeminiUsageJSON(raw []byte) ProviderUsage {
	u := ProviderUsage{ProviderID: "gemini", DualRing: true}

	var payload struct {
		Command *struct {
			Name string `json:"name"`
			Data *struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						ID                string  `json:"id"`
						Name              string  `json:"name"`
						Window            string  `json:"window"`
						RemainingFraction float64 `json:"remaining_fraction"`
						ResetTime         string  `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}

	trimmed := bytes.TrimSpace(raw)
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		// Fall back to scanning the last JSON line if stdout included warnings.
		lines := bytes.Split(trimmed, []byte("\n"))
		parsed := false
		for i := len(lines) - 1; i >= 0; i-- {
			line := bytes.TrimSpace(lines[i])
			if len(line) > 0 && line[0] == '{' && json.Unmarshal(line, &payload) == nil {
				parsed = true
				break
			}
		}
		if !parsed {
			u.Error = "failed to parse agy usage JSON"
			return u
		}
	}

	if payload.Command == nil || payload.Command.Data == nil || len(payload.Command.Data.Groups) == 0 {
		u.Error = "no quota groups in agy usage response"
		return u
	}

	// Prefer the Gemini Models group; otherwise fall back to the first group.
	chosen := payload.Command.Data.Groups[0]
	for _, g := range payload.Command.Data.Groups {
		if strings.Contains(strings.ToLower(g.Name), "gemini") {
			chosen = g
			break
		}
	}

	var sawBucket, sawSession bool
	for _, b := range chosen.Buckets {
		usedPct := clampPct((1.0 - b.RemainingFraction) * 100.0)
		win := strings.ToLower(strings.TrimSpace(b.Window))
		bid := strings.ToLower(strings.TrimSpace(b.ID))
		switch {
		case win == "5h" || strings.Contains(bid, "5h"):
			sawSession = true
			u.SessionUsedPct = usedPct
			u.SessionResetsAt = strings.TrimSpace(b.ResetTime)
			sawBucket = true
		case win == "weekly" || strings.Contains(bid, "weekly"):
			u.WeeklyUsedPct = usedPct
			u.WeeklyResetsAt = strings.TrimSpace(b.ResetTime)
			sawBucket = true
		}
	}
	if !sawBucket {
		u.Error = "no 5h or weekly buckets in agy usage response"
		return u
	}
	u.weeklyOnly = !sawSession
	u.Available = true
	return u
}

// --- Claude (GET https://api.anthropic.com/api/oauth/usage) ---

func readClaudeOAuthToken() (string, error) {
	if tok := strings.TrimSpace(os.Getenv("CLAUDE_CODE_OAUTH_TOKEN")); tok != "" {
		return tok, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(filepath.Join(home, ".claude", ".credentials.json"))
	if err != nil {
		return "", fmt.Errorf("read claude credentials: %w", err)
	}
	var creds struct {
		ClaudeAiOauth *struct {
			AccessToken string `json:"accessToken"`
		} `json:"claudeAiOauth"`
	}
	if err := json.Unmarshal(raw, &creds); err != nil {
		return "", fmt.Errorf("parse claude credentials: %w", err)
	}
	if creds.ClaudeAiOauth == nil || strings.TrimSpace(creds.ClaudeAiOauth.AccessToken) == "" {
		return "", errors.New("claude OAuth token not found in ~/.claude/.credentials.json")
	}
	return strings.TrimSpace(creds.ClaudeAiOauth.AccessToken), nil
}

func fetchClaudeUsage() ProviderUsage {
	base := ProviderUsage{ProviderID: "claude", DualRing: true}
	token, err := readClaudeOAuthToken()
	if err != nil {
		base.Error = err.Error()
		return base
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.anthropic.com/api/oauth/usage", nil)
	if err != nil {
		base.Error = err.Error()
		return base
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("User-Agent", "claude-code/2.0.0")
	req.Header.Set("Accept", "application/json")

	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		base.Error = fmt.Sprintf("claude usage request failed: %v", err)
		return base
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		base.Error = err.Error()
		return base
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		base.Error = fmt.Sprintf("claude usage HTTP %d", resp.StatusCode)
		return base
	}
	return parseClaudeUsageJSON(body)
}

func parseClaudeUsageJSON(raw []byte) ProviderUsage {
	u := ProviderUsage{ProviderID: "claude", DualRing: true}

	type claudeWindow struct {
		Utilization        *float64 `json:"utilization"`
		UtilizationPrecise *float64 `json:"utilization_precise"`
		ResetsAt           string   `json:"resets_at"`
	}
	var payload struct {
		FiveHour *claudeWindow `json:"five_hour"`
		SevenDay *claudeWindow `json:"seven_day"`
		Limits   []struct {
			Kind           string   `json:"kind"`
			Group          string   `json:"group"`
			Percent        *float64 `json:"percent"`
			PercentPrecise *float64 `json:"percent_precise"`
			ResetsAt       string   `json:"resets_at"`
		} `json:"limits"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		u.Error = "failed to parse claude usage JSON"
		return u
	}

	pickWindowPct := func(w *claudeWindow) (float64, bool) {
		if w == nil {
			return 0, false
		}
		if w.UtilizationPrecise != nil {
			return clampPct(*w.UtilizationPrecise), true
		}
		if w.Utilization != nil {
			return clampPct(*w.Utilization), true
		}
		return 0, false
	}

	var sawSession, sawWeekly bool
	if pct, ok := pickWindowPct(payload.FiveHour); ok {
		u.SessionUsedPct = pct
		u.SessionResetsAt = strings.TrimSpace(payload.FiveHour.ResetsAt)
		sawSession = true
	}
	if pct, ok := pickWindowPct(payload.SevenDay); ok {
		u.WeeklyUsedPct = pct
		u.WeeklyResetsAt = strings.TrimSpace(payload.SevenDay.ResetsAt)
		sawWeekly = true
	}

	// Fall back to the limits array when five_hour/seven_day fields are absent.
	for _, lim := range payload.Limits {
		var pct float64
		var hasPct bool
		if lim.PercentPrecise != nil {
			pct, hasPct = clampPct(*lim.PercentPrecise), true
		} else if lim.Percent != nil {
			pct, hasPct = clampPct(*lim.Percent), true
		}
		if !hasPct {
			continue
		}
		grp := strings.ToLower(strings.TrimSpace(lim.Group))
		kind := strings.ToLower(strings.TrimSpace(lim.Kind))
		if !sawSession && (grp == "session" || kind == "session") {
			u.SessionUsedPct = pct
			u.SessionResetsAt = strings.TrimSpace(lim.ResetsAt)
			sawSession = true
		}
		if !sawWeekly && (grp == "weekly" || kind == "weekly_all") {
			u.WeeklyUsedPct = pct
			u.WeeklyResetsAt = strings.TrimSpace(lim.ResetsAt)
			sawWeekly = true
		}
	}

	if !sawSession && !sawWeekly {
		u.Error = "no usage windows in claude response"
		return u
	}
	u.weeklyOnly = !sawSession
	u.Available = true
	return u
}

// --- Cursor (POST https://api2.cursor.sh/aiserver.v1.DashboardService/GetCurrentPeriodUsage) ---

func readCursorAccessToken() (string, error) {
	if tok := strings.TrimSpace(os.Getenv("CURSOR_AUTH_TOKEN")); tok != "" {
		return tok, nil
	}
	appData := os.Getenv("APPDATA")
	if appData == "" {
		if dir, err := os.UserConfigDir(); err == nil {
			appData = dir
		}
	}
	cursorDir := filepath.Join(appData, "Cursor")

	// 1) Try DPAPI-encrypted auth.dpapi (standard on Windows Cursor installations).
	dpapiPath := filepath.Join(cursorDir, "auth.dpapi")
	if raw, err := os.ReadFile(dpapiPath); err == nil {
		if tok, err := extractTokenFromCursorDPAPI(raw); err == nil && tok != "" {
			return tok, nil
		}
	}

	// 2) Fallback to plaintext auth.json if present.
	if raw, err := os.ReadFile(filepath.Join(cursorDir, "auth.json")); err == nil {
		var plain struct {
			AccessToken string `json:"accessToken"`
		}
		if json.Unmarshal(raw, &plain) == nil && strings.TrimSpace(plain.AccessToken) != "" {
			return strings.TrimSpace(plain.AccessToken), nil
		}
	}

	return "", errors.New("cursor access token not found in %APPDATA%\\Cursor")
}

func extractTokenFromCursorDPAPI(raw []byte) (string, error) {
	var wrapper struct {
		Version int    `json:"version"`
		DPAPI   string `json:"dpapi"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return "", err
	}
	if strings.TrimSpace(wrapper.DPAPI) == "" {
		return "", errors.New("empty dpapi field in auth.dpapi")
	}
	cipherBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(wrapper.DPAPI))
	if err != nil {
		return "", err
	}
	plainBytes, err := dpapiUnprotect(cipherBytes)
	if err != nil {
		return "", err
	}
	var creds struct {
		AccessToken string `json:"accessToken"`
	}
	if err := json.Unmarshal(plainBytes, &creds); err != nil {
		return "", err
	}
	return strings.TrimSpace(creds.AccessToken), nil
}

func fetchCursorUsage() ProviderUsage {
	base := ProviderUsage{ProviderID: "cursor", DualRing: false}
	token, err := readCursorAccessToken()
	if err != nil {
		base.Error = err.Error()
		return base
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"https://api2.cursor.sh/aiserver.v1.DashboardService/GetCurrentPeriodUsage",
		bytes.NewBufferString(`{"includePooledUsage":true}`),
	)
	if err != nil {
		base.Error = err.Error()
		return base
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")

	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		base.Error = fmt.Sprintf("cursor usage request failed: %v", err)
		return base
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		base.Error = err.Error()
		return base
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		base.Error = fmt.Sprintf("cursor usage HTTP %d", resp.StatusCode)
		return base
	}
	return parseCursorUsageJSON(body)
}

func parseCursorUsageJSON(raw []byte) ProviderUsage {
	u := ProviderUsage{ProviderID: "cursor", DualRing: false}

	var payload struct {
		BillingCycleEnd json.RawMessage `json:"billingCycleEnd"`
		DisplayMessage  string          `json:"displayMessage"`
		PlanUsage       *struct {
			TotalSpend       float64 `json:"totalSpend"`
			IncludedSpend    float64 `json:"includedSpend"`
			Limit            float64 `json:"limit"`
			AutoPercentUsed  float64 `json:"autoPercentUsed"`
			APIPercentUsed   float64 `json:"apiPercentUsed"`
			TotalPercentUsed float64 `json:"totalPercentUsed"`
		} `json:"planUsage"`
		SpendLimitUsage *struct {
			OverallLimit     float64 `json:"overallLimit"`
			OverallUsed      float64 `json:"overallUsed"`
			OverallRemaining float64 `json:"overallRemaining"`
			PooledLimit      float64 `json:"pooledLimit"`
			PooledUsed       float64 `json:"pooledUsed"`
			LimitType        string  `json:"limitType"`
		} `json:"spendLimitUsage"`
	}

	if err := json.Unmarshal(raw, &payload); err != nil {
		u.Error = "failed to parse cursor usage JSON"
		return u
	}

	u.OverallResetsAt = parseUnixMillisField(payload.BillingCycleEnd)
	u.Summary = strings.TrimSpace(payload.DisplayMessage)

	switch {
	case payload.SpendLimitUsage != nil && payload.SpendLimitUsage.OverallLimit > 0:
		u.OverallUsedPct = clampPct((payload.SpendLimitUsage.OverallUsed / payload.SpendLimitUsage.OverallLimit) * 100.0)
		if u.Summary == "" {
			u.Summary = fmt.Sprintf("$%.2f / $%.2f", payload.SpendLimitUsage.OverallUsed/100.0, payload.SpendLimitUsage.OverallLimit/100.0)
		}
		u.Available = true

	case payload.SpendLimitUsage != nil && payload.SpendLimitUsage.PooledLimit > 0:
		u.OverallUsedPct = clampPct((payload.SpendLimitUsage.PooledUsed / payload.SpendLimitUsage.PooledLimit) * 100.0)
		u.Available = true

	case payload.PlanUsage != nil && payload.PlanUsage.Limit > 0:
		spent := payload.PlanUsage.IncludedSpend
		if spent == 0 && payload.PlanUsage.TotalSpend > 0 {
			spent = payload.PlanUsage.TotalSpend
		}
		u.OverallUsedPct = clampPct((spent / payload.PlanUsage.Limit) * 100.0)
		u.Available = true

	case payload.PlanUsage != nil:
		pct := payload.PlanUsage.TotalPercentUsed
		if pct == 0 {
			pct = math.Max(payload.PlanUsage.AutoPercentUsed, payload.PlanUsage.APIPercentUsed)
		}
		u.OverallUsedPct = clampPct(pct)
		u.Available = true

	default:
		u.Error = "no usage data in cursor response"
	}

	return u
}

func parseUnixMillisField(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return ""
	}
	s = strings.Trim(s, `"`)
	ms, err := strconv.ParseInt(s, 10, 64)
	if err != nil || ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

// --- OpenAI Codex (GET https://chatgpt.com/backend-api/wham/usage) ---

func readCodexAuthTokens() (accessToken, accountID string, err error) {
	dir := codexHomeDir()
	if dir == "" {
		return "", "", errors.New("could not resolve ~/.codex directory")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "auth.json"))
	if err != nil {
		return "", "", fmt.Errorf("read codex auth: %w", err)
	}
	var auth struct {
		Tokens *struct {
			AccessToken string `json:"access_token"`
			AccountID   string `json:"account_id"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(raw, &auth); err != nil {
		return "", "", fmt.Errorf("parse codex auth: %w", err)
	}
	if auth.Tokens == nil || strings.TrimSpace(auth.Tokens.AccessToken) == "" {
		return "", "", errors.New("codex OAuth token not found in ~/.codex/auth.json; run codex login")
	}
	return strings.TrimSpace(auth.Tokens.AccessToken), strings.TrimSpace(auth.Tokens.AccountID), nil
}

func fetchOpenAIUsage() ProviderUsage {
	base := ProviderUsage{ProviderID: "openai", DualRing: true}
	token, accountID, err := readCodexAuthTokens()
	if err != nil {
		base.Error = err.Error()
		return base
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://chatgpt.com/backend-api/wham/usage", nil)
	if err != nil {
		base.Error = err.Error()
		return base
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("User-Agent", "codex-cli")
	req.Header.Set("Accept", "application/json")
	if accountID != "" {
		req.Header.Set("ChatGPT-Account-Id", accountID)
	}

	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		base.Error = fmt.Sprintf("openai usage request failed: %v", err)
		return base
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		base.Error = err.Error()
		return base
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		base.Error = fmt.Sprintf("openai usage HTTP %d", resp.StatusCode)
		return base
	}
	return parseOpenAIUsageJSON(body)
}

func parseOpenAIUsageJSON(raw []byte) ProviderUsage {
	u := ProviderUsage{ProviderID: "openai", DualRing: true}

	type codexWindow struct {
		UsedPercent        *float64 `json:"used_percent"`
		LimitWindowSeconds int64    `json:"limit_window_seconds"`
		ResetAfterSeconds  int64    `json:"reset_after_seconds"`
		ResetAt            int64    `json:"reset_at"`
	}
	var payload struct {
		PlanType  string `json:"plan_type"`
		RateLimit *struct {
			PrimaryWindow   *codexWindow `json:"primary_window"`
			SecondaryWindow *codexWindow `json:"secondary_window"`
		} `json:"rate_limit"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		u.Error = "failed to parse openai usage JSON"
		return u
	}
	if payload.RateLimit == nil {
		u.Error = "no rate_limit data in openai usage response"
		return u
	}

	formatReset := func(w *codexWindow) string {
		if w == nil {
			return ""
		}
		if w.ResetAt > 0 {
			return time.Unix(w.ResetAt, 0).UTC().Format(time.RFC3339)
		}
		if w.ResetAfterSeconds > 0 {
			return time.Now().UTC().Add(time.Duration(w.ResetAfterSeconds) * time.Second).Format(time.RFC3339)
		}
		return ""
	}

	var sawSession, sawWeekly bool
	if w := payload.RateLimit.PrimaryWindow; w != nil && w.UsedPercent != nil {
		u.SessionUsedPct = clampPct(*w.UsedPercent)
		u.SessionResetsAt = formatReset(w)
		sawSession = true
	}
	if w := payload.RateLimit.SecondaryWindow; w != nil && w.UsedPercent != nil {
		u.WeeklyUsedPct = clampPct(*w.UsedPercent)
		u.WeeklyResetsAt = formatReset(w)
		sawWeekly = true
	}

	if !sawSession && !sawWeekly {
		u.Error = "no usage windows in openai response"
		return u
	}
	u.weeklyOnly = !sawSession
	u.Available = true
	return u
}
