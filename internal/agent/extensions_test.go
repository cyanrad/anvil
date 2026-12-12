package agent

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseClaudeMCPList(t *testing.T) {
	raw := "\x1b[2mChecking MCP server health…\x1b[0m\n\n" +
		"claude.ai Claude Docs: https://api.anthropic.com/v1/pages/mcp - √ Connected\n" +
		"notes: uv --directory C:\\tools\\notes run python server.py - × Failed to connect — CONNECTION_CLOSED: Connection closed\n" +
		"warehouse: python C:\\tools\\warehouse\\server.py - √ Connected\n" +
		"untrusted: node srv.js - - Not checked (folder not trusted)\n" +
		"auth_srv: https://example.com/mcp - ! Needs authentication\n" +
		"cardivore: http://127.0.0.1:9999/mcp - √ Connected\n"

	got := parseClaudeMCPList(raw)
	if len(got) != 5 {
		t.Fatalf("expected 5 MCPs (cardivore skipped), got %d: %+v", len(got), got)
	}

	byName := map[string]MCPServerInfo{}
	for _, m := range got {
		byName[m.Name] = m
	}

	if m := byName["claude.ai Claude Docs"]; m.Status != ExtensionStatusActive || m.Transport != "http" || m.Source != "claude.ai" {
		t.Fatalf("unexpected claude docs MCP: %+v", m)
	}
	if m := byName["notes"]; m.Status != ExtensionStatusError || m.Transport != "stdio" {
		t.Fatalf("unexpected notes MCP: %+v", m)
	}
	if m := byName["warehouse"]; m.Status != ExtensionStatusActive || m.Transport != "stdio" {
		t.Fatalf("unexpected warehouse MCP: %+v", m)
	}
	if m := byName["untrusted"]; m.Status != ExtensionStatusUnknown {
		t.Fatalf("unexpected untrusted MCP: %+v", m)
	}
	if m := byName["auth_srv"]; m.Status != ExtensionStatusError {
		t.Fatalf("unexpected auth_srv MCP: %+v", m)
	}
}

func TestParseCursorMCPList(t *testing.T) {
	raw := "warehouse: ready\n" +
		"notes-vault: Error: Connection failed\n" +
		"memory: disabled\n" +
		"plugin-cursor-abc-cardivore: ready\n"

	got := parseCursorMCPList(raw)
	if len(got) != 3 {
		t.Fatalf("expected 3 cursor MCPs, got %d: %+v", len(got), got)
	}
	if got[0].Name != "warehouse" || got[0].Status != ExtensionStatusActive {
		t.Fatalf("expected warehouse active, got %+v", got[0])
	}
	if got[1].Name != "notes-vault" || got[1].Status != ExtensionStatusError {
		t.Fatalf("expected notes-vault error, got %+v", got[1])
	}
	if got[2].Name != "memory" || got[2].Status != ExtensionStatusDisabled {
		t.Fatalf("expected memory disabled, got %+v", got[2])
	}
}

func TestParseAgyMCPList(t *testing.T) {
	raw := "NAME            TYPE   STATUS    COMMAND/URL\n" +
		"local_db        stdio  disabled  C:\\python.exe C:\\server.py\n" +
		"remote_mcp      http   enabled   https://mcp.example.com/mcp\n" +
		"broken_srv      stdio  error     badcmd\n" +
		"cardivore       http   enabled   http://127.0.0.1:1234/mcp\n"

	got := parseAgyMCPList(raw)
	if len(got) != 3 {
		t.Fatalf("expected 3 agy MCPs, got %d: %+v", len(got), got)
	}
	if got[0].Name != "local_db" || got[0].Status != ExtensionStatusDisabled || got[0].Transport != "stdio" {
		t.Fatalf("unexpected first agy MCP: %+v", got[0])
	}
	if got[1].Name != "remote_mcp" || got[1].Status != ExtensionStatusActive || got[1].Transport != "http" {
		t.Fatalf("unexpected second agy MCP: %+v", got[1])
	}
	if got[2].Name != "broken_srv" || got[2].Status != ExtensionStatusError {
		t.Fatalf("unexpected third agy MCP: %+v", got[2])
	}
}

func TestScanSkillsDirAndValidation(t *testing.T) {
	root := t.TempDir()

	// Hidden dir should be ignored.
	if err := os.MkdirAll(filepath.Join(root, ".kits"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Valid skill with folded multiline description.
	validDir := filepath.Join(root, "minimal")
	if err := os.MkdirAll(validDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(validDir, "SKILL.md"), []byte("---\nname: minimal\ndescription: >-\n  Minimalist coding mode.\n  Always prefer stdlib.\n---\n# Body\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Broken skill missing SKILL.md.
	missingDir := filepath.Join(root, "brainstorming")
	if err := os.MkdirAll(missingDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Broken skill missing description in frontmatter.
	noDescDir := filepath.Join(root, "no-desc")
	if err := os.MkdirAll(noDescDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(noDescDir, "SKILL.md"), []byte("---\nname: no-desc\n---\n# Body\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Broken skill without frontmatter.
	noFmDir := filepath.Join(root, "no-fm")
	if err := os.MkdirAll(noFmDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(noFmDir, "SKILL.md"), []byte("# Just markdown\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	skills := scanSkillsDir(root, "test")
	if len(skills) != 4 {
		t.Fatalf("expected 4 skills (.kits skipped), got %d: %+v", len(skills), skills)
	}

	byName := map[string]SkillInfo{}
	for _, s := range skills {
		byName[s.Name] = s
	}

	if s := byName["minimal"]; s.Status != ExtensionStatusActive || s.Description != "Minimalist coding mode. Always prefer stdlib." {
		t.Fatalf("unexpected minimal skill: %+v", s)
	}
	if s := byName["brainstorming"]; s.Status != ExtensionStatusError || s.Detail != "Missing SKILL.md" {
		t.Fatalf("unexpected brainstorming skill: %+v", s)
	}
	if s := byName["no-desc"]; s.Status != ExtensionStatusError || s.Detail != "Missing description in frontmatter" {
		t.Fatalf("unexpected no-desc skill: %+v", s)
	}
	if s := byName["no-fm"]; s.Status != ExtensionStatusError || s.Detail != "Missing YAML frontmatter" {
		t.Fatalf("unexpected no-fm skill: %+v", s)
	}
}

func TestGetProviderExtensionsSingleflightCacheAndSort(t *testing.T) {
	r := NewRunner(nil)
	var calls atomic.Int32
	r.extFetcher = func(providerID string) ProviderExtensions {
		calls.Add(1)
		time.Sleep(25 * time.Millisecond)
		return ProviderExtensions{
			ProviderID: providerID,
			MCPs: []MCPServerInfo{
				{Name: "zebra", Status: ExtensionStatusDisabled},
				{Name: "alpha", Status: ExtensionStatusActive},
				{Name: "broken", Status: ExtensionStatusError, Detail: "Failed"},
			},
			Skills: []SkillInfo{
				{Name: "ok-skill", Status: ExtensionStatusActive},
				{Name: "bad-skill", Status: ExtensionStatusError, Detail: "Missing SKILL.md"},
			},
		}
	}

	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := r.GetProviderExtensions("claude", false)
			if len(got.MCPs) != 3 || got.MCPs[0].Name != "broken" || got.MCPs[1].Name != "alpha" || got.MCPs[2].Name != "zebra" {
				t.Errorf("unexpected MCP sort order: %+v", got.MCPs)
			}
			if len(got.Skills) != 2 || got.Skills[0].Name != "bad-skill" {
				t.Errorf("unexpected Skill sort order: %+v", got.Skills)
			}
		}()
	}
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("expected 1 singleflight fetch, got %d", calls.Load())
	}

	// Cached hit should not re-fetch.
	_ = r.GetProviderExtensions("claude", false)
	if calls.Load() != 1 {
		t.Fatalf("expected cache hit (1 fetch total), got %d", calls.Load())
	}

	// forceRefresh should re-fetch.
	_ = r.GetProviderExtensions("claude", true)
	if calls.Load() != 2 {
		t.Fatalf("expected 2 fetches after forceRefresh, got %d", calls.Load())
	}
}
