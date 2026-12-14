package agent

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"steel/internal/store"
)

func TestPromptRequestsComputerUse(t *testing.T) {
	yes := []string{
		"#Computer open notepad",
		`@"Add #Image support" #Computer test the UI`,
		"check the dialog (#computer)",
		"#Image #COMPUTER",
		"#Computer Use open notepad",
		`#"Computer Use" click the button`,
		"please use #Computer Use to test the UI.",
		"(#computer use) check the dialog",
		"run #computer-use now!",
		"enable #computer_use",
	}
	for _, p := range yes {
		if !PromptRequestsComputerUse(p) {
			t.Fatalf("expected PromptRequestsComputerUse(%q) == true", p)
		}
	}

	no := []string{
		"#Image generate a landscape",
		"https://example.com/#Computer",
		"#computer-science",
		"open the computer settings",
		"https://example.com#computer-use",
		"foo#Computer Use",
		"#ComputerUser",
		"#OtherTool test",
		`@"Computer Use" implement this ticket`,
		`Implement @"Add #Computer support"`,
	}
	for _, p := range no {
		if PromptRequestsComputerUse(p) {
			t.Fatalf("expected PromptRequestsComputerUse(%q) == false", p)
		}
	}
}

func TestComputerUseMCPToolsGatingAndScreenshot(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "steel.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	runner := NewRunner(st)
	runner.computer.SetHeadless(true)
	defer runner.CancelAll()

	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", runner.handleMCP)
	mux.HandleFunc("/mcp/computer", runner.handleMCP)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	callRPC := func(endpoint string, headers map[string]string, method string, params any) map[string]any {
		t.Helper()
		payload := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
		if params != nil {
			payload["params"] = params
		}
		b, _ := json.Marshal(payload)
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(b))
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("http do: %v", err)
		}
		defer resp.Body.Close()
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode rpc response: %v", err)
		}
		return out
	}

	toolNames := func(resp map[string]any) map[string]bool {
		res, _ := resp["result"].(map[string]any)
		list, _ := res["tools"].([]any)
		names := map[string]bool{}
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if n, ok := m["name"].(string); ok {
					names[n] = true
				}
			}
		}
		return names
	}

	// 1. Standard /mcp without computerUse=1 must NOT expose computer_* tools.
	stdURL := buildMCPEndpointURL(srv.URL, "proj-1", "run-plain", "chat-1")
	stdNames := toolNames(callRPC(stdURL, buildMCPHeaders("proj-1", "run-plain", "chat-1"), "tools/list", nil))
	if stdNames["computer_screenshot"] {
		t.Fatal("standard /mcp without computerUse should not expose computer_screenshot")
	}
	if !stdNames["list_tickets"] {
		t.Fatal("standard /mcp should expose list_tickets")
	}

	// 2. /mcp with computerUse=1 exposes both standard Steel tools and computer_* tools.
	cuURL := buildMCPEndpointURLWithOptions(srv.URL, "/mcp", "proj-1", "run-cu", "chat-1", true)
	cuHeaders := buildMCPHeadersWithOptions("proj-1", "run-cu", "chat-1", true)
	cuNames := toolNames(callRPC(cuURL, cuHeaders, "tools/list", nil))
	for _, want := range []string{"list_tickets", "computer_screenshot", "computer_click", "computer_type", "computer_key", "computer_windows"} {
		if !cuNames[want] {
			t.Fatalf("expected %q in computer-enabled /mcp tools/list", want)
		}
	}

	// 3. Dedicated /mcp/computer exposes ONLY computer_* tools (used by Gemini's steel_computer server).
	onlyURL := buildMCPEndpointURLWithOptions(srv.URL, "/mcp/computer", "proj-1", "run-cu", "chat-1", true)
	onlyNames := toolNames(callRPC(onlyURL, cuHeaders, "tools/list", nil))
	if onlyNames["list_tickets"] {
		t.Fatal("/mcp/computer should not duplicate standard Steel tools")
	}
	if !onlyNames["computer_screenshot"] || !onlyNames["computer_click"] {
		t.Fatal("/mcp/computer should expose computer_* tools")
	}

	// 4. Calling computer_screenshot before BeginRun must fail with isError=true.
	denied := callRPC(stdURL, buildMCPHeaders("proj-1", "run-plain", "chat-1"), "tools/call", map[string]any{
		"name":      "computer_screenshot",
		"arguments": map[string]any{},
	})
	if res, _ := denied["result"].(map[string]any); res["isError"] != true {
		t.Fatalf("expected denied computer_screenshot to return isError=true, got %+v", denied)
	}

	if runtime.GOOS != "windows" {
		return
	}

	// 5. After BeginRun, calling computer_screenshot via MCP returns both text metadata and an inline MCP image block.
	runner.computer.BeginRun(tmp, "run-cu", "chat-1", "test", nil)
	defer runner.computer.EndRun("run-cu")

	okResp := callRPC(onlyURL, cuHeaders, "tools/call", map[string]any{
		"name":      "computer_screenshot",
		"arguments": map[string]any{"monitor": 0},
	})
	res, _ := okResp["result"].(map[string]any)
	if res["isError"] == true {
		t.Fatalf("expected computer_screenshot to succeed, got %+v", okResp)
	}
	content, _ := res["content"].([]any)
	if len(content) < 2 {
		t.Fatalf("expected text + image content items, got %d items: %+v", len(content), content)
	}
	first, _ := content[0].(map[string]any)
	second, _ := content[1].(map[string]any)
	if first["type"] != "text" || !strings.Contains(first["text"].(string), "screenshot_path") {
		t.Fatalf("unexpected text content item: %+v", first)
	}
	if second["type"] != "image" || second["mimeType"] != "image/jpeg" || len(second["data"].(string)) < 100 {
		t.Fatalf("unexpected image content item: type=%v mime=%v", second["type"], second["mimeType"])
	}
}

func TestPrepareProviderMCPWithComputerAllProviders(t *testing.T) {
	tmp := t.TempDir()
	dataDir := filepath.Join(tmp, "steel")
	bridgeURL := "http://127.0.0.1:43210"

	// Claude: includes computerUse=1 in URL and X-Steel-Computer-Use header.
	claudeArgs, claudeCleanup, err := prepareProviderMCPWithComputer(dataDir, "claude", bridgeURL, "proj-1", "run-c-cu", "chat-1", true)
	if err != nil {
		t.Fatalf("claude prepare: %v", err)
	}
	defer claudeCleanup()
	claudeCfgRaw, err := os.ReadFile(claudeArgs[1])
	if err != nil {
		t.Fatalf("read claude cfg: %v", err)
	}
	if !strings.Contains(string(claudeCfgRaw), "computerUse=1") || !strings.Contains(string(claudeCfgRaw), "X-Steel-Computer-Use") {
		t.Fatalf("claude config missing computer use markers: %s", string(claudeCfgRaw))
	}

	// Cursor: includes computerUse=1 in plugin .mcp.json.
	cursorArgs, cursorCleanup, err := prepareProviderMCPWithComputer(dataDir, "cursor", bridgeURL, "proj-1", "run-k-cu", "chat-1", true)
	if err != nil {
		t.Fatalf("cursor prepare: %v", err)
	}
	defer cursorCleanup()
	cursorCfgRaw, err := os.ReadFile(filepath.Join(cursorArgs[1], ".mcp.json"))
	if err != nil {
		t.Fatalf("read cursor cfg: %v", err)
	}
	if !strings.Contains(string(cursorCfgRaw), "computerUse=1") || !strings.Contains(string(cursorCfgRaw), "X-Steel-Computer-Use") {
		t.Fatalf("cursor config missing computer use markers: %s", string(cursorCfgRaw))
	}

	// Gemini: registers dedicated ref-counted "steel_computer" alongside "steel", without affecting non-CU runs.
	origCfgFn := agyConfigPathFn
	origHooksFn := agyHooksPathFn
	cfgPath := filepath.Join(tmp, "gemini", "mcp_config.json")
	hooksPath := filepath.Join(tmp, "gemini", "hooks.json")
	agyConfigPathFn = func() (string, error) { return cfgPath, nil }
	agyHooksPathFn = func() (string, error) { return hooksPath, nil }
	defer func() {
		cleanupAllAgyMCPServers()
		agyConfigPathFn = origCfgFn
		agyHooksPathFn = origHooksFn
	}()

	_, cleanupPlain, err := prepareProviderMCPWithComputer(dataDir, "gemini", bridgeURL, "proj-1", "run-g-plain", "chat-1", false)
	if err != nil {
		t.Fatalf("gemini plain prepare: %v", err)
	}
	root := readJSONObject(cfgPath)
	servers, _ := root["mcpServers"].(map[string]any)
	if _, ok := servers[mcpComputerServerName]; ok {
		t.Fatal("non-computer-use Gemini run must not register steel_computer")
	}

	_, cleanupCU, err := prepareProviderMCPWithComputer(dataDir, "gemini", bridgeURL, "proj-1", "run-g-cu", "chat-2", true)
	if err != nil {
		t.Fatalf("gemini computer prepare: %v", err)
	}
	root = readJSONObject(cfgPath)
	servers, _ = root["mcpServers"].(map[string]any)
	compSrv, ok := servers[mcpComputerServerName].(map[string]any)
	if !ok || !strings.Contains(compSrv["serverUrl"].(string), "/mcp/computer") {
		t.Fatalf("expected steel_computer entry pointing to /mcp/computer, got %+v", servers)
	}

	// Ending the computer-use run removes steel_computer while keeping steel alive for run-g-plain.
	cleanupCU()
	root = readJSONObject(cfgPath)
	servers, _ = root["mcpServers"].(map[string]any)
	if _, exists := servers[mcpComputerServerName]; exists {
		t.Fatal("expected steel_computer to be removed after computer-use run ended")
	}
	if _, exists := servers[mcpServerName]; !exists {
		t.Fatal("expected steel server to remain active while run-g-plain is still running")
	}

	cleanupPlain()
	root = readJSONObject(cfgPath)
	servers, _ = root["mcpServers"].(map[string]any)
	if _, exists := servers[mcpServerName]; exists {
		t.Fatal("expected steel server to be cleaned up when all runs ended")
	}

	if !isInternalSteelMCPName(mcpComputerServerName) {
		t.Fatal("expected steel_computer to be filtered as an internal Steel MCP server")
	}
}
