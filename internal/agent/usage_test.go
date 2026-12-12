package agent

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseGeminiUsageJSONConvertsRemainingToUsed(t *testing.T) {
	raw := []byte(`{
		"status":"SUCCESS",
		"command":{
			"name":"usage",
			"data":{
				"groups":[
					{
						"name":"Gemini Models",
						"buckets":[
							{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.005459,"reset_time":"2026-12-13T13:25:28Z"},
							{"id":"gemini-5h","window":"5h","remaining_fraction":0.75,"reset_time":"2026-12-09T17:53:29Z"}
						]
					},
					{
						"name":"Claude and GPT models",
						"buckets":[
							{"id":"3p-weekly","window":"weekly","remaining_fraction":1},
							{"id":"3p-5h","window":"5h","remaining_fraction":1}
						]
					}
				]
			}
		}
	}`)

	u := parseGeminiUsageJSON(raw)
	if !u.Available || !u.DualRing {
		t.Fatalf("expected available dual-ring gemini usage, got %+v", u)
	}
	if u.SessionUsedPct != 25 {
		t.Fatalf("SessionUsedPct = %v, want 25", u.SessionUsedPct)
	}
	if u.WeeklyUsedPct != 99.5 {
		t.Fatalf("WeeklyUsedPct = %v, want 99.5", u.WeeklyUsedPct)
	}
	if u.SessionResetsAt != "2026-12-09T17:53:29Z" || u.WeeklyResetsAt != "2026-12-13T13:25:28Z" {
		t.Fatalf("unexpected reset times: session=%q weekly=%q", u.SessionResetsAt, u.WeeklyResetsAt)
	}
}

func TestParseClaudeUsageJSON(t *testing.T) {
	raw := []byte(`{
		"five_hour": {"utilization": 12.0, "utilization_precise": 12.4, "resets_at": "2026-12-09T18:00:00Z"},
		"seven_day": {"utilization": 27.0, "utilization_precise": 26.8, "resets_at": "2026-12-10T11:00:00Z"}
	}`)
	u := parseClaudeUsageJSON(raw)
	if !u.Available || !u.DualRing {
		t.Fatalf("expected available dual-ring claude usage, got %+v", u)
	}
	if u.SessionUsedPct != 12.4 || u.WeeklyUsedPct != 26.8 {
		t.Fatalf("unexpected percentages: session=%v weekly=%v", u.SessionUsedPct, u.WeeklyUsedPct)
	}

	// Also verify fallback to limits array when five_hour/seven_day are omitted.
	fallback := []byte(`{
		"limits": [
			{"kind":"session","group":"session","percent":40,"resets_at":"2026-12-09T19:00:00Z"},
			{"kind":"weekly_all","group":"weekly","percent_precise":62.5,"resets_at":"2026-12-11T00:00:00Z"}
		]
	}`)
	u2 := parseClaudeUsageJSON(fallback)
	if !u2.Available || u2.SessionUsedPct != 40 || u2.WeeklyUsedPct != 62.5 {
		t.Fatalf("unexpected limits fallback result: %+v", u2)
	}
}

func TestParseCursorUsageJSON(t *testing.T) {
	// Team / enterprise spendLimitUsage response
	teamRaw := []byte(`{
		"billingCycleStart": "1796083200000",
		"billingCycleEnd": "1798761600000",
		"planUsage": {"totalPercentUsed": 0},
		"spendLimitUsage": {"overallLimit": 20000, "overallUsed": 3921, "overallRemaining": 16079},
		"displayMessage": "You've used 20% of your included usage"
	}`)
	u := parseCursorUsageJSON(teamRaw)
	if !u.Available || u.DualRing {
		t.Fatalf("expected available single-ring cursor usage, got %+v", u)
	}
	if u.OverallUsedPct != 19.6 {
		t.Fatalf("OverallUsedPct = %v, want 19.6", u.OverallUsedPct)
	}
	if u.OverallResetsAt == "" || u.Summary != "You've used 20% of your included usage" {
		t.Fatalf("unexpected cursor metadata: resets=%q summary=%q", u.OverallResetsAt, u.Summary)
	}

	// Individual planUsage fallback
	indivRaw := []byte(`{
		"billingCycleEnd": "1798761600000",
		"planUsage": {"includedSpend": 1250, "limit": 2000, "totalPercentUsed": 62.5}
	}`)
	u2 := parseCursorUsageJSON(indivRaw)
	if !u2.Available || u2.OverallUsedPct != 62.5 {
		t.Fatalf("unexpected individual cursor usage: %+v", u2)
	}
}

func TestCursorDPAPIRoundTrip(t *testing.T) {
	secret := `{"accessToken":"tok_test_123","refreshToken":"ref_456"}`
	encrypted, err := dpapiProtect([]byte(secret))
	if err != nil {
		t.Fatalf("dpapiProtect: %v", err)
	}
	wrapped, _ := json.Marshal(map[string]any{
		"version": 1,
		"dpapi":   base64.StdEncoding.EncodeToString(encrypted),
	})
	tok, err := extractTokenFromCursorDPAPI(wrapped)
	if err != nil {
		t.Fatalf("extractTokenFromCursorDPAPI: %v", err)
	}
	if tok != "tok_test_123" {
		t.Fatalf("got token %q, want tok_test_123", tok)
	}
}

func TestGetProviderUsageDeduplicatesConcurrentCalls(t *testing.T) {
	r := NewRunner(nil)
	var calls atomic.Int32
	r.usageFetcher = func(providerID string) ProviderUsage {
		calls.Add(1)
		time.Sleep(40 * time.Millisecond)
		return ProviderUsage{
			ProviderID:     providerID,
			Available:      true,
			DualRing:       true,
			SessionUsedPct: 15,
			WeeklyUsedPct:  80,
		}
	}

	const concurrency = 20
	var wg sync.WaitGroup
	results := make([]ProviderUsage, concurrency)
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = r.GetProviderUsage("gemini", false)
		}(i)
	}
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 coalesced fetch for %d concurrent callers, got %d", concurrency, got)
	}
	for i, res := range results {
		if !res.Available || res.WeeklyUsedPct != 80 {
			t.Fatalf("caller %d got unexpected result: %+v", i, res)
		}
	}
}

func TestLiveProviderUsageOptIn(t *testing.T) {
	if os.Getenv("CARDIVORE_LIVE_USAGE_TEST") != "1" {
		t.Skip("set CARDIVORE_LIVE_USAGE_TEST=1 to run live usage probe")
	}
	r := NewRunner(nil)
	for _, id := range []string{"gemini", "claude", "cursor"} {
		u := r.GetProviderUsage(id, true)
		b, _ := json.Marshal(u)
		t.Logf("%s => %s", id, string(b))
		if !u.Available {
			t.Errorf("%s usage unavailable: %s", id, u.Error)
		}
	}
}
