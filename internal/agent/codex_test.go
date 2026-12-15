package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"steel/internal/store"
)

func TestOpenAIProviderListingAndModelResolution(t *testing.T) {
	r := &Runner{}
	providers := r.ListProviders()
	var openai *ProviderOption
	for i := range providers {
		if providers[i].ID == "openai" {
			openai = &providers[i]
			break
		}
	}
	if openai == nil {
		t.Fatal("expected openai provider in ListProviders()")
	}
	if openai.Name != "OpenAI" {
		t.Fatalf("openai.Name = %q, want %q", openai.Name, "OpenAI")
	}
	if !openai.SupportsImageGeneration {
		t.Fatal("expected OpenAI provider to support native image generation")
	}
	if len(openai.Models) == 0 {
		t.Fatal("expected OpenAI models to be populated")
	}

	got, err := r.ResolveCLIModel("openai", "gpt-6.3-astra", EffortUltra)
	if err != nil || got != "gpt-6.3-astra" {
		t.Fatalf("ResolveCLIModel(gpt-6.3-astra, ultra) = %q, %v", got, err)
	}
	got, err = r.ResolveCLIModel("openai", "gpt-6.2-sol", EffortHigh)
	if err != nil || got != "gpt-6.2-sol" {
		t.Fatalf("ResolveCLIModel(gpt-6.2-sol, high) = %q, %v", got, err)
	}
	if _, err := r.ResolveCLIModel("openai", "gpt-6-luna", EffortUltra); err == nil {
		t.Fatal("expected ultra effort to be rejected for gpt-6-luna")
	}
	if _, err := r.ResolveCLIModel("openai", "nonexistent", EffortHigh); err == nil {
		t.Fatal("expected unknown model error")
	}
}

func TestBuildCodexExecArgsNewAndResume(t *testing.T) {
	mcpArgs := []string{"-c", `mcp_servers.steel.url="http://127.0.0.1:9999/mcp"`}

	// Fresh session: includes --add-dir, -i, effort, MCP args, and trailing stdin `-`.
	fresh := buildCodexExecArgs("gpt-6.3-astra", EffortXHigh, "", `C:\att`, `C:\comp`, []string{`C:\att\a.png`}, mcpArgs)
	if len(fresh) < 2 || fresh[0] != "exec" || fresh[1] == "resume" {
		t.Fatalf("expected fresh exec subcommand, got %v", fresh)
	}
	if !slices.Contains(fresh, "--json") || !slices.Contains(fresh, "--dangerously-bypass-approvals-and-sandbox") || !slices.Contains(fresh, "--dangerously-bypass-hook-trust") {
		t.Fatalf("missing required flags in fresh args: %v", fresh)
	}
	if !slices.Contains(fresh, `model_reasoning_effort="xhigh"`) {
		t.Fatalf("missing effort override in %v", fresh)
	}
	if !slices.Contains(fresh, "--add-dir") || !slices.Contains(fresh, `C:\att`) || !slices.Contains(fresh, `C:\comp`) {
		t.Fatalf("expected --add-dir args for fresh session: %v", fresh)
	}
	if !slices.Contains(fresh, "-i") || !slices.Contains(fresh, `C:\att\a.png`) {
		t.Fatalf("expected -i image arg: %v", fresh)
	}
	if fresh[len(fresh)-1] != "-" {
		t.Fatalf("expected trailing stdin '-' arg, got %v", fresh)
	}

	// Resumed session: uses `exec resume`, omits --add-dir, keeps -i, ends with `<sessionID> -`.
	resumed := buildCodexExecArgs("gpt-6.2-sol", EffortLow, "thread-123", `C:\att`, `C:\comp`, []string{`C:\att\a.png`}, mcpArgs)
	if len(resumed) < 3 || resumed[0] != "exec" || resumed[1] != "resume" {
		t.Fatalf("expected exec resume subcommand, got %v", resumed)
	}
	if slices.Contains(resumed, "--add-dir") {
		t.Fatalf("codex exec resume does not accept --add-dir: %v", resumed)
	}
	if !slices.Contains(resumed, "-i") {
		t.Fatalf("expected -i image arg on resume: %v", resumed)
	}
	if resumed[len(resumed)-2] != "thread-123" || resumed[len(resumed)-1] != "-" {
		t.Fatalf("expected trailing sessionID and '-', got %v", resumed)
	}
}

func TestParseCodexStreamEventsAndDeduplication(t *testing.T) {
	state := newCodexStreamState()

	// 1) thread.started -> init
	evs, isJSON := parseCodexStreamLinesWithStatus("r1", `{"type":"thread.started","thread_id":"th-abc"}`, state)
	if !isJSON || len(evs) != 1 || evs[0].Kind != "init" || evs[0].ConversationID != "th-abc" {
		t.Fatalf("unexpected init events: %+v (isJSON=%v)", evs, isJSON)
	}

	// 2) Incremental reasoning updated then completed -> only suffix delta emitted, no duplication
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"item.updated","item":{"id":"item_r","type":"reasoning","text":"Checking "}}`, state)
	if len(evs) != 2 || evs[0].Kind != "block_start" || evs[1].Kind != "thinking" || evs[1].Delta != "Checking " {
		t.Fatalf("unexpected reasoning update: %+v", evs)
	}
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"item.completed","item":{"id":"item_r","type":"reasoning","text":"Checking files."}}`, state)
	if len(evs) != 1 || evs[0].Kind != "thinking" || evs[0].Delta != "files." {
		t.Fatalf("expected only incremental suffix 'files.', got %+v", evs)
	}

	// 3) command_execution started + completed with PowerShell wrapper stripped
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"\"C:\\\\Windows\\\\System32\\\\WindowsPowerShell\\\\v1.0\\\\powershell.exe\" -Command 'go test ./...'","status":"in_progress"}}`, state)
	if len(evs) != 1 || evs[0].Kind != "tool_start" || evs[0].ToolName != "shell" || evs[0].ToolSummary != "go test ./..." {
		t.Fatalf("unexpected command start: %+v", evs)
	}
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"go test ./...","aggregated_output":"\u001b[32mok\u001b[0m\n","exit_code":0,"status":"completed"}}`, state)
	if len(evs) != 1 || evs[0].Kind != "tool_done" || evs[0].ToolOutput != "ok" {
		t.Fatalf("unexpected command done: %+v", evs)
	}

	// 4) file_change
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"item.completed","item":{"id":"item_2","type":"file_change","changes":[{"path":"C:\\repo\\main.go","kind":"update"}],"status":"completed"}}`, state)
	if len(evs) != 1 || evs[0].Kind != "tool_done" || evs[0].ToolName != "edit" || evs[0].ToolSummary != "main.go" {
		t.Fatalf("unexpected file_change: %+v", evs)
	}

	// 5) mcp_tool_call normal + suppressed rich Steel tools
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"item.started","item":{"id":"item_3","type":"mcp_tool_call","server":"steel","tool":"get_project","arguments":{"project_id":"p1"}}}`, state)
	if len(evs) != 1 || evs[0].Kind != "tool_start" || evs[0].ToolName != "steel:get_project" {
		t.Fatalf("unexpected mcp start: %+v", evs)
	}
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"item.completed","item":{"id":"item_3","type":"mcp_tool_call","server":"steel","tool":"get_project","result":{"content":[{"type":"text","text":"{\"name\":\"Cardivore\"}"}]}}}`, state)
	if len(evs) != 1 || evs[0].Kind != "tool_done" || !strings.Contains(evs[0].ToolOutput, "Cardivore") {
		t.Fatalf("unexpected mcp done: %+v", evs)
	}
	evs, isJSON = parseCodexStreamLinesWithStatus("r1", `{"type":"item.started","item":{"id":"item_4","type":"mcp_tool_call","server":"steel","tool":"ask_user","arguments":{}}}`, state)
	if !isJSON || len(evs) != 0 {
		t.Fatalf("expected steel:ask_user to be suppressed, got %+v", evs)
	}

	// 6) todo_list -> checklist
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"item.completed","item":{"id":"item_5","type":"todo_list","items":[{"text":"Step 1","completed":true},{"text":"Step 2","completed":false}]}}`, state)
	if len(evs) != 1 || evs[0].Kind != "checklist" || evs[0].Checklist == nil || len(evs[0].Checklist.Items) != 2 {
		t.Fatalf("unexpected checklist: %+v", evs)
	}
	if evs[0].Checklist.Items[0].Status != "completed" || evs[0].Checklist.Items[1].Status != "pending" {
		t.Fatalf("unexpected checklist statuses: %+v", evs[0].Checklist.Items)
	}

	// 7) agent_message + turn.completed
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"item.completed","item":{"id":"item_6","type":"agent_message","text":"All done."}}`, state)
	if len(evs) != 2 || evs[0].Kind != "block_start" || evs[1].Kind != "text" || evs[1].Delta != "All done." {
		t.Fatalf("unexpected agent_message: %+v", evs)
	}
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"turn.completed","usage":{"input_tokens":10,"output_tokens":5}}`, state)
	if len(evs) != 1 || evs[0].Kind != "done" || evs[0].ConversationID != "th-abc" {
		t.Fatalf("unexpected turn.completed: %+v", evs)
	}

	// 8) turn.failed -> error
	evs, _ = parseCodexStreamLinesWithStatus("r1", `{"type":"turn.failed","error":{"message":"rate limit exceeded"}}`, state)
	if len(evs) != 1 || evs[0].Kind != "error" || evs[0].Error != "rate limit exceeded" {
		t.Fatalf("unexpected turn.failed: %+v", evs)
	}
}

func TestOpenAIMCPConfigAndRefCountedHooks(t *testing.T) {
	tmp := t.TempDir()
	hooksPath := filepath.Join(tmp, "hooks.json")

	// Pre-populate an existing user hook to confirm we preserve it.
	existing := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []map[string]any{
				{
					"matcher": "Bash",
					"hooks":   []map[string]any{{"type": "command", "command": "echo user-hook"}},
				},
			},
		},
	}
	if err := writeJSONFileAtomic(hooksPath, existing); err != nil {
		t.Fatal(err)
	}

	origFn := codexHooksPathFn
	codexHooksPathFn = func() (string, error) { return hooksPath, nil }
	defer func() {
		cleanupAllCodexHooks()
		codexHooksPathFn = origFn
	}()

	args1, cleanup1, err := prepareProviderMCPWithComputer(tmp, "openai", "http://127.0.0.1:4321", "proj1", "run1", "chat1", true)
	if err != nil {
		t.Fatalf("prepareProviderMCPWithComputer run1: %v", err)
	}
	joined := strings.Join(args1, " ")
	if !strings.Contains(joined, `mcp_servers.steel.url="http://127.0.0.1:4321/mcp?`) || !strings.Contains(joined, "computerUse=1") {
		t.Fatalf("expected steel MCP URL with computerUse=1 in args: %v", args1)
	}
	if !strings.Contains(joined, `mcp_servers.steel.http_headers.X-Steel-Computer-Use="1"`) {
		t.Fatalf("expected X-Steel-Computer-Use header in args: %v", args1)
	}

	_, cleanup2, err := prepareProviderMCPWithComputer(tmp, "openai", "http://127.0.0.1:4321", "proj1", "run2", "chat2", false)
	if err != nil {
		t.Fatalf("prepareProviderMCPWithComputer run2: %v", err)
	}

	// Ending run1 should keep hooks active because run2 is still running.
	cleanup1()
	raw, err := os.ReadFile(hooksPath)
	if err != nil || !strings.Contains(string(raw), "steel-hook.mjs") || !strings.Contains(string(raw), "echo user-hook") {
		t.Fatalf("expected both steel and user hooks while run2 active, got %q (err=%v)", string(raw), err)
	}

	// Ending run2 should remove only steel hooks while keeping the user hook intact.
	cleanup2()
	raw, err = os.ReadFile(hooksPath)
	if err != nil {
		t.Fatalf("expected user hooks.json to remain: %v", err)
	}
	if strings.Contains(string(raw), "steel-hook.mjs") {
		t.Fatalf("expected steel hook removed after last run, got %s", string(raw))
	}
	if !strings.Contains(string(raw), "echo user-hook") {
		t.Fatalf("expected user hook preserved, got %s", string(raw))
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("hooks.json invalid JSON: %v", err)
	}
}

func TestParseOpenAIUsageJSON(t *testing.T) {
	raw := []byte(`{
		"plan_type": "plus",
		"rate_limit": {
			"primary_window": {
				"used_percent": 18.4,
				"limit_window_seconds": 18000,
				"reset_after_seconds": 12000,
				"reset_at": 1797331580
			},
			"secondary_window": {
				"used_percent": 42.6,
				"limit_window_seconds": 604800,
				"reset_after_seconds": 500000,
				"reset_at": 1797918380
			}
		}
	}`)
	u := parseOpenAIUsageJSON(raw)
	if !u.Available || !u.DualRing {
		t.Fatalf("expected available dual-ring openai usage, got %+v", u)
	}
	if u.SessionUsedPct != 18.4 || u.WeeklyUsedPct != 42.6 {
		t.Fatalf("unexpected percentages: session=%v weekly=%v", u.SessionUsedPct, u.WeeklyUsedPct)
	}
	if u.SessionResetsAt == "" || u.WeeklyResetsAt == "" {
		t.Fatalf("expected RFC3339 reset timestamps, got session=%q weekly=%q", u.SessionResetsAt, u.WeeklyResetsAt)
	}
}

func TestParseCodexMCPListJSONAndTOMLFallback(t *testing.T) {
	raw := []byte(`[
		{"name":"steel","enabled":true,"transport":{"type":"streamable_http","url":"http://127.0.0.1:9999/mcp"},"auth_status":"unknown"},
		{"name":"codex_app","enabled":false,"disabled_reason":"disabled by user","transport":{"type":"stdio","command":"cmd.exe","args":["/c","run"]},"auth_status":"unsupported"},
		{"name":"remote_docs","enabled":true,"transport":{"type":"streamable_http","url":"https://docs.example.com/mcp"},"auth_status":"not_logged_in"},
		{"name":"local_srv","enabled":true,"transport":{"type":"stdio","command":"node","args":["srv.js"]},"auth_status":"unsupported"}
	]`)
	got, err := parseCodexMCPListJSON(raw)
	if err != nil {
		t.Fatalf("parseCodexMCPListJSON: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 MCPs (steel skipped), got %d: %+v", len(got), got)
	}
	byName := map[string]MCPServerInfo{}
	for _, m := range got {
		byName[m.Name] = m
	}
	if m := byName["codex_app"]; m.Status != ExtensionStatusDisabled || m.Detail != "disabled by user" {
		t.Fatalf("unexpected codex_app: %+v", m)
	}
	if m := byName["remote_docs"]; m.Status != ExtensionStatusError || m.Transport != "http" {
		t.Fatalf("unexpected remote_docs: %+v", m)
	}
	if m := byName["local_srv"]; m.Status != ExtensionStatusActive || m.Transport != "stdio" || m.Target != "node srv.js" {
		t.Fatalf("unexpected local_srv: %+v", m)
	}

	// Verify TOML fallback parser
	tomlPath := filepath.Join(t.TempDir(), "config.toml")
	tomlSrc := `
[mcp_servers.node_repl]
command = 'C:\bin\node_repl.exe'

[mcp_servers.docs]
url = "https://example.com/mcp"
enabled = false
`
	if err := os.WriteFile(tomlPath, []byte(tomlSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	fb := readCodexConfigTOMLMCPs(tomlPath, "~/.codex/config.toml")
	if len(fb) != 2 {
		t.Fatalf("expected 2 TOML MCPs, got %+v", fb)
	}
	if fb["node_repl"].Transport != "stdio" || fb["docs"].Status != ExtensionStatusDisabled {
		t.Fatalf("unexpected TOML MCPs: %+v", fb)
	}
}

func TestOpenAILiveE2E(t *testing.T) {
	if os.Getenv("STEEL_E2E_OPENAI") != "1" {
		t.Skip("set STEEL_E2E_OPENAI=1 to run live OpenAI Codex E2E verification")
	}

	dataDir := t.TempDir()
	projDir := t.TempDir()
	st, err := store.Open(filepath.Join(dataDir, "steel.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	proj, err := st.CreateProject(store.CreateProjectInput{
		Name:        "CodexSmokeProject",
		Folder:      projDir,
		Description: "E2E smoke project for OpenAI Codex",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	r := NewRunner(st)
	defer r.CancelAll()

	// 1) Live usage fetch
	usage := r.GetProviderUsage("openai", true)
	t.Logf("OpenAI usage: available=%v dual=%v session=%.1f%% weekly=%.1f%% err=%q", usage.Available, usage.DualRing, usage.SessionUsedPct, usage.WeeklyUsedPct, usage.Error)
	if !usage.Available || !usage.DualRing {
		t.Fatalf("expected available dual-ring OpenAI usage, got %+v", usage)
	}

	// 2) Live extensions discovery
	ext := r.GetProviderExtensions("openai", true)
	t.Logf("OpenAI extensions: mcps=%d skills=%d err=%q", len(ext.MCPs), len(ext.Skills), ext.Error)
	if ext.Error != "" {
		t.Fatalf("unexpected OpenAI extensions error: %s", ext.Error)
	}
	if len(ext.Skills) == 0 {
		t.Fatalf("expected built-in/plugin skills discovered for OpenAI")
	}

	// 3) Live title generation
	titleCtx, cancelTitle := context.WithTimeout(context.Background(), 45*time.Second)
	title := runTitleAgent(titleCtx, titleModel{provider: "openai", model: "gpt-6.2-sol", effort: EffortLow}, "Return only a plain chat title of at most 25 characters describing: Fix login timeout bug")
	cancelTitle()
	t.Logf("OpenAI generated title: %q", title)
	if strings.TrimSpace(title) == "" {
		t.Fatalf("expected non-empty OpenAI title")
	}

	// 4) Live StartProjectPrompt with MCP tool call + stream events
	var mu sync.Mutex
	var events []StreamEvent
	doneCh := make(chan StreamEvent, 4)
	BindEmitter(r, func(ev StreamEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		if ev.Kind == "done" || ev.Kind == "error" {
			select {
			case doneCh <- ev:
			default:
			}
		}
	})

	started, err := r.StartProjectPrompt(
		proj.ID, "openai", "gpt-6.2-sol", EffortLow,
		"Call the steel MCP tool get_project and reply ONLY with the exact project name returned.",
		"", "", nil, nil, projDir,
	)
	if err != nil {
		t.Fatalf("StartProjectPrompt turn 1: %v", err)
	}
	var turn1Done StreamEvent
	select {
	case turn1Done = <-doneCh:
	case <-time.After(90 * time.Second):
		t.Fatal("timed out waiting for OpenAI turn 1")
	}
	if turn1Done.Kind != "done" {
		t.Fatalf("turn 1 failed: %+v", turn1Done)
	}
	if turn1Done.ConversationID == "" {
		t.Fatalf("expected non-empty ConversationID after turn 1")
	}
	if !strings.Contains(turn1Done.Delta, "CodexSmokeProject") {
		t.Fatalf("expected turn 1 reply to contain CodexSmokeProject, got %q", turn1Done.Delta)
	}
	mu.Lock()
	sawMCPTool := false
	for _, ev := range events {
		if (ev.Kind == "tool_start" || ev.Kind == "tool_done") && strings.Contains(strings.ToLower(ev.ToolName), "get_project") {
			sawMCPTool = true
		}
	}
	mu.Unlock()
	t.Logf("Turn 1 complete: convID=%s sawMCPTool=%v duration=%.2fs reply=%q", turn1Done.ConversationID, sawMCPTool, turn1Done.DurationSeconds, turn1Done.Delta)
	if !sawMCPTool {
		t.Fatalf("expected to observe steel:get_project MCP tool call in stream events")
	}

	// 5) Live follow-up turn via `codex exec resume` (pass empty workDir for main project folder, matching Home.svelte)
	_, err = r.StartProjectPrompt(
		proj.ID, "openai", "gpt-6.2-sol", EffortLow,
		"What project name did you just tell me? Reply with just the name.",
		started.ChatID, turn1Done.ConversationID, nil, nil, "",
	)
	if err != nil {
		t.Fatalf("StartProjectPrompt turn 2 (resume): %v", err)
	}
	var turn2Done StreamEvent
	select {
	case turn2Done = <-doneCh:
	case <-time.After(90 * time.Second):
		t.Fatal("timed out waiting for OpenAI turn 2")
	}
	t.Logf("Turn 2 complete: convID=%s duration=%.2fs reply=%q", turn2Done.ConversationID, turn2Done.DurationSeconds, turn2Done.Delta)
	if turn2Done.Kind != "done" {
		t.Fatalf("turn 2 failed: %+v", turn2Done)
	}
	if turn2Done.ConversationID != turn1Done.ConversationID {
		t.Fatalf("expected native resume to keep convID %q, got %q", turn1Done.ConversationID, turn2Done.ConversationID)
	}
	if !strings.Contains(turn2Done.Delta, "CodexSmokeProject") {
		t.Fatalf("expected resumed turn 2 to remember CodexSmokeProject, got %q", turn2Done.Delta)
	}
}
