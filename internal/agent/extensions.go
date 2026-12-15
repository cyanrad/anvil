package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

const extensionsCacheTTL = 60 * time.Second

// ExtensionStatus represents the live health or enablement state of an MCP server or skill.
type ExtensionStatus string

const (
	ExtensionStatusActive   ExtensionStatus = "active"
	ExtensionStatusError    ExtensionStatus = "error"
	ExtensionStatusDisabled ExtensionStatus = "disabled"
	ExtensionStatusUnknown  ExtensionStatus = "unknown"
)

// MCPServerInfo describes one MCP server configured for a provider and its health status.
type MCPServerInfo struct {
	Name      string          `json:"name"`
	Transport string          `json:"transport,omitempty"`
	Target    string          `json:"target,omitempty"`
	Source    string          `json:"source,omitempty"`
	Status    ExtensionStatus `json:"status"`
	Detail    string          `json:"detail,omitempty"`
}

// SkillInfo describes one skill available to a provider and whether it is valid/active or erroring.
type SkillInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Source      string          `json:"source,omitempty"`
	Path        string          `json:"path,omitempty"`
	Status      ExtensionStatus `json:"status"`
	Detail      string          `json:"detail,omitempty"`
}

// ProviderExtensions holds all discovered MCP servers and skills for a single CLI provider.
type ProviderExtensions struct {
	ProviderID string          `json:"providerId"`
	MCPs       []MCPServerInfo `json:"mcps"`
	Skills     []SkillInfo     `json:"skills"`
	FetchedAt  string          `json:"fetchedAt"`
	Error      string          `json:"error,omitempty"`
}

type cachedExtensions struct {
	ext       ProviderExtensions
	fetchedAt time.Time
}

type extensionsFlight struct {
	done chan struct{}
	ext  ProviderExtensions
}

var ansiEscapeRE = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func stripANSI(s string) string {
	return ansiEscapeRE.ReplaceAllString(s, "")
}

func defaultFetchProviderExtensions(providerID string) ProviderExtensions {
	home, err := os.UserHomeDir()
	if err != nil {
		return ProviderExtensions{
			ProviderID: providerID,
			MCPs:       []MCPServerInfo{},
			Skills:     []SkillInfo{},
			Error:      fmt.Sprintf("resolve home dir: %v", err),
		}
	}
	switch providerID {
	case "claude":
		return inspectClaudeExtensions(home)
	case "cursor":
		return inspectCursorExtensions(home)
	case "openai":
		return inspectOpenAIExtensions(home)
	default:
		return inspectGeminiExtensions(home)
	}
}

// GetProviderExtensions discovers MCP servers and skills for gemini, claude, or cursor and checks their health.
// Concurrent requests for the same provider share one in-flight probe via singleflight deduplication.
func (r *Runner) GetProviderExtensions(providerID string, forceRefresh bool) ProviderExtensions {
	id := strings.ToLower(strings.TrimSpace(providerID))
	if id == "" {
		id = "gemini"
	}

	r.extMu.Lock()
	if !forceRefresh {
		if entry, ok := r.extCache[id]; ok && time.Since(entry.fetchedAt) < extensionsCacheTTL {
			ext := entry.ext
			r.extMu.Unlock()
			return ext
		}
	}
	if flight, ok := r.extInFlight[id]; ok {
		r.extMu.Unlock()
		<-flight.done
		return flight.ext
	}
	if r.extInFlight == nil {
		r.extInFlight = make(map[string]*extensionsFlight)
	}
	flight := &extensionsFlight{done: make(chan struct{})}
	r.extInFlight[id] = flight
	fetcher := r.extFetcher
	r.extMu.Unlock()

	if fetcher == nil {
		fetcher = defaultFetchProviderExtensions
	}
	ext := fetcher(id)
	ext.ProviderID = id
	if ext.MCPs == nil {
		ext.MCPs = []MCPServerInfo{}
	}
	if ext.Skills == nil {
		ext.Skills = []SkillInfo{}
	}
	sortMCPs(ext.MCPs)
	sortSkills(ext.Skills)
	ext.FetchedAt = time.Now().UTC().Format(time.RFC3339)

	r.extMu.Lock()
	if r.extCache == nil {
		r.extCache = make(map[string]cachedExtensions)
	}
	r.extCache[id] = cachedExtensions{ext: ext, fetchedAt: time.Now()}
	flight.ext = ext
	delete(r.extInFlight, id)
	close(flight.done)
	r.extMu.Unlock()

	return ext
}

func statusSortRank(s ExtensionStatus) int {
	switch s {
	case ExtensionStatusError:
		return 0
	case ExtensionStatusActive:
		return 1
	case ExtensionStatusUnknown:
		return 2
	case ExtensionStatusDisabled:
		return 3
	default:
		return 4
	}
}

func sortMCPs(items []MCPServerInfo) {
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := statusSortRank(items[i].Status), statusSortRank(items[j].Status)
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
}

func sortSkills(items []SkillInfo) {
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := statusSortRank(items[i].Status), statusSortRank(items[j].Status)
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
}

func runHiddenCommand(timeout time.Duration, dir, bin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	return cmd.CombinedOutput()
}

// --- Claude ---

func inspectClaudeExtensions(home string) ProviderExtensions {
	res := ProviderExtensions{
		ProviderID: "claude",
		MCPs:       []MCPServerInfo{},
		Skills:     []SkillInfo{},
	}

	// 1) MCPs via `claude mcp list` run from home dir (so user-level stdio MCPs are health-checked).
	configMCPs := readMCPConfigFile(filepath.Join(home, ".claude.json"), "~/.claude.json")
	if bin, err := findProviderBinary("claude"); err == nil {
		out, cmdErr := runHiddenCommand(20*time.Second, home, bin, "mcp", "list")
		parsed := parseClaudeMCPList(string(out))
		if len(parsed) > 0 {
			for i := range parsed {
				if cfg, ok := configMCPs[parsed[i].Name]; ok {
					if parsed[i].Transport == "" {
						parsed[i].Transport = cfg.Transport
					}
					if parsed[i].Source == "" {
						parsed[i].Source = cfg.Source
					}
				}
			}
			res.MCPs = parsed
		} else if cmdErr != nil {
			res.Error = fmt.Sprintf("claude mcp list failed: %v", cmdErr)
		}
	} else {
		res.Error = err.Error()
	}

	// Fall back to ~/.claude.json if CLI returned no rows.
	if len(res.MCPs) == 0 && len(configMCPs) > 0 {
		for _, m := range configMCPs {
			m.Status = ExtensionStatusUnknown
			m.Detail = "Configured (health not checked)"
			res.MCPs = append(res.MCPs, m)
		}
	}

	// 2) Skills from ~/.claude/skills and enabled Claude plugins.
	seenSkills := map[string]struct{}{}
	for _, sk := range scanSkillsDir(filepath.Join(home, ".claude", "skills"), "~/.claude/skills") {
		key := strings.ToLower(sk.Name)
		if _, dup := seenSkills[key]; !dup {
			seenSkills[key] = struct{}{}
			res.Skills = append(res.Skills, sk)
		}
	}
	for _, sk := range scanClaudePluginSkills(home) {
		key := strings.ToLower(sk.Name)
		if _, dup := seenSkills[key]; !dup {
			seenSkills[key] = struct{}{}
			res.Skills = append(res.Skills, sk)
		}
	}

	return res
}

func isInternalSteelMCPName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == mcpServerName || lower == mcpComputerServerName {
		return true
	}
	return strings.HasPrefix(lower, "plugin-") && strings.HasSuffix(lower, "-"+mcpServerName)
}

func parseClaudeMCPList(raw string) []MCPServerInfo {
	var out []MCPServerInfo
	for _, line := range strings.Split(stripANSI(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(strings.ToLower(trimmed), "checking mcp") || strings.HasPrefix(strings.ToLower(trimmed), "no mcp") {
			continue
		}
		colonIdx := strings.Index(trimmed, ": ")
		if colonIdx <= 0 {
			continue
		}
		name := strings.TrimSpace(trimmed[:colonIdx])
		if isInternalSteelMCPName(name) {
			continue
		}
		rest := strings.TrimSpace(trimmed[colonIdx+2:])

		target, statusText := splitClaudeMCPTargetStatus(rest)
		status, detail := classifyClaudeMCPStatus(statusText)
		transport := inferTransport(target)
		source := "~/.claude.json"
		if strings.HasPrefix(strings.ToLower(name), "claude.ai ") {
			source = "claude.ai"
		}

		out = append(out, MCPServerInfo{
			Name:      name,
			Transport: transport,
			Target:    target,
			Source:    source,
			Status:    status,
			Detail:    detail,
		})
	}
	return out
}

func splitClaudeMCPTargetStatus(rest string) (target, statusText string) {
	// Claude prints `<target> - <marker> <status>`, e.g. `https://... - √ Connected` or `uv ... - × Failed to connect`.
	// Search from the right for ` - ` preceding a known status symbol or keyword.
	search := rest
	for {
		idx := strings.LastIndex(search, " - ")
		if idx < 0 {
			return strings.TrimSpace(rest), ""
		}
		cand := strings.TrimSpace(rest[idx+3:])
		if looksLikeClaudeStatus(cand) {
			return strings.TrimSpace(rest[:idx]), cand
		}
		search = search[:idx]
	}
}

func looksLikeClaudeStatus(s string) bool {
	if s == "" {
		return false
	}
	for _, prefix := range []string{"√", "✓", "✔", "×", "✗", "✘", "!", "-"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	low := strings.ToLower(s)
	for _, kw := range []string{"connected", "failed", "error", "needs auth", "not checked", "disabled", "disconnected"} {
		if strings.HasPrefix(low, kw) {
			return true
		}
	}
	return false
}

func classifyClaudeMCPStatus(rawStatus string) (ExtensionStatus, string) {
	cleaned := strings.TrimSpace(rawStatus)
	// Strip leading marker runes like √, ✓, ×, ✗, !, -.
	for _, prefix := range []string{"√", "✓", "✔", "×", "✗", "✘", "!", "-"} {
		if strings.HasPrefix(cleaned, prefix) {
			cleaned = strings.TrimSpace(strings.TrimPrefix(cleaned, prefix))
			break
		}
	}
	low := strings.ToLower(cleaned)
	switch {
	case strings.Contains(low, "connected") && !strings.Contains(low, "disconnected") && !strings.Contains(low, "failed"):
		return ExtensionStatusActive, cleaned
	case strings.Contains(low, "disabled"):
		return ExtensionStatusDisabled, cleaned
	case strings.Contains(low, "not checked"):
		return ExtensionStatusUnknown, cleaned
	case strings.Contains(low, "failed") || strings.Contains(low, "error") || strings.Contains(low, "needs auth") || strings.Contains(low, "disconnected"):
		return ExtensionStatusError, cleaned
	case cleaned == "":
		return ExtensionStatusUnknown, "Status unknown"
	default:
		return ExtensionStatusUnknown, cleaned
	}
}

func scanClaudePluginSkills(home string) []SkillInfo {
	settings := readJSONObject(filepath.Join(home, ".claude", "settings.json"))
	enabledMap, _ := settings["enabledPlugins"].(map[string]any)
	if len(enabledMap) == 0 {
		return nil
	}
	installed := readJSONObject(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"))
	pluginsMap, _ := installed["plugins"].(map[string]any)
	if len(pluginsMap) == 0 {
		return nil
	}
	var out []SkillInfo
	for pluginID, enabledVal := range enabledMap {
		enabled, _ := enabledVal.(bool)
		if !enabled {
			continue
		}
		entries, _ := pluginsMap[pluginID].([]any)
		if len(entries) == 0 {
			continue
		}
		first, _ := entries[0].(map[string]any)
		installPath, _ := first["installPath"].(string)
		if strings.TrimSpace(installPath) == "" {
			continue
		}
		shortName := strings.SplitN(pluginID, "@", 2)[0]
		out = append(out, scanSkillsDir(filepath.Join(installPath, "skills"), "plugin:"+shortName)...)
	}
	return out
}

// --- Cursor ---

func inspectCursorExtensions(home string) ProviderExtensions {
	res := ProviderExtensions{
		ProviderID: "cursor",
		MCPs:       []MCPServerInfo{},
		Skills:     []SkillInfo{},
	}

	configMCPs := readMCPConfigFile(filepath.Join(home, ".cursor", "mcp.json"), "~/.cursor/mcp.json")
	seenMCP := map[string]struct{}{}

	if bin, prefixArgs, err := findCursorCommand(); err == nil {
		args := append(append([]string(nil), prefixArgs...), "mcp", "list")
		out, cmdErr := runHiddenCommand(20*time.Second, home, bin, args...)
		parsed := parseCursorMCPList(string(out))
		if len(parsed) > 0 {
			for i := range parsed {
				if cfg, ok := configMCPs[parsed[i].Name]; ok {
					parsed[i].Transport = cfg.Transport
					parsed[i].Target = cfg.Target
					parsed[i].Source = cfg.Source
				}
				seenMCP[strings.ToLower(parsed[i].Name)] = struct{}{}
			}
			res.MCPs = append(res.MCPs, parsed...)
		} else if cmdErr != nil {
			res.Error = fmt.Sprintf("cursor mcp list failed: %v", cmdErr)
		}
	} else {
		res.Error = err.Error()
	}

	if len(res.MCPs) == 0 && len(configMCPs) > 0 {
		for _, m := range configMCPs {
			m.Status = ExtensionStatusUnknown
			m.Detail = "Configured (health not checked)"
			seenMCP[strings.ToLower(m.Name)] = struct{}{}
			res.MCPs = append(res.MCPs, m)
		}
	}

	// Include plugin MCPs from ~/.cursor/plugins/cache/*/*/<latest>/.mcp.json.
	pluginMCPs, pluginSkills := scanCursorCachedPlugins(home)
	for _, m := range pluginMCPs {
		if _, exists := seenMCP[strings.ToLower(m.Name)]; exists {
			continue
		}
		seenMCP[strings.ToLower(m.Name)] = struct{}{}
		res.MCPs = append(res.MCPs, m)
	}

	// Skills: user ~/.cursor/skills, built-in ~/.cursor/skills-cursor, shared ~/.claude/skills, cached plugins.
	seenSkills := map[string]struct{}{}
	addSkills := func(list []SkillInfo) {
		for _, sk := range list {
			key := strings.ToLower(sk.Name)
			if _, dup := seenSkills[key]; !dup {
				seenSkills[key] = struct{}{}
				res.Skills = append(res.Skills, sk)
			}
		}
	}
	addSkills(scanSkillsDir(filepath.Join(home, ".cursor", "skills"), "~/.cursor/skills"))
	addSkills(scanSkillsDir(filepath.Join(home, ".cursor", "skills-cursor"), "cursor"))
	addSkills(scanSkillsDir(filepath.Join(home, ".claude", "skills"), "~/.claude/skills"))
	addSkills(pluginSkills)

	return res
}

func parseCursorMCPList(raw string) []MCPServerInfo {
	var out []MCPServerInfo
	for _, line := range strings.Split(stripANSI(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(strings.ToLower(trimmed), "no mcp") {
			continue
		}
		colonIdx := strings.Index(trimmed, ":")
		if colonIdx <= 0 {
			continue
		}
		name := strings.TrimSpace(trimmed[:colonIdx])
		if isInternalSteelMCPName(name) {
			continue
		}
		detail := strings.TrimSpace(trimmed[colonIdx+1:])
		status := classifyCursorMCPStatus(detail)
		out = append(out, MCPServerInfo{
			Name:   name,
			Source: "~/.cursor/mcp.json",
			Status: status,
			Detail: detail,
		})
	}
	return out
}

func classifyCursorMCPStatus(detail string) ExtensionStatus {
	low := strings.ToLower(strings.TrimSpace(detail))
	switch {
	case low == "ready" || low == "connected" || low == "active" || strings.HasPrefix(low, "ready "):
		return ExtensionStatusActive
	case strings.Contains(low, "disabled"):
		return ExtensionStatusDisabled
	case strings.Contains(low, "error") || strings.Contains(low, "failed") || strings.Contains(low, "auth") || strings.Contains(low, "disconnected"):
		return ExtensionStatusError
	default:
		return ExtensionStatusUnknown
	}
}

func scanCursorCachedPlugins(home string) ([]MCPServerInfo, []SkillInfo) {
	cacheRoot := filepath.Join(home, ".cursor", "plugins", "cache")
	orgs, err := os.ReadDir(cacheRoot)
	if err != nil {
		return nil, nil
	}
	var mcps []MCPServerInfo
	var skills []SkillInfo
	for _, org := range orgs {
		if !org.IsDir() || strings.HasPrefix(org.Name(), ".") {
			continue
		}
		orgDir := filepath.Join(cacheRoot, org.Name())
		plugins, err := os.ReadDir(orgDir)
		if err != nil {
			continue
		}
		for _, pl := range plugins {
			if !pl.IsDir() || strings.HasPrefix(pl.Name(), ".") {
				continue
			}
			pluginDir := filepath.Join(orgDir, pl.Name())
			versions, err := os.ReadDir(pluginDir)
			if err != nil {
				continue
			}
			var bestVersion string
			var bestMod time.Time
			for _, ver := range versions {
				if !ver.IsDir() || strings.HasPrefix(ver.Name(), ".") {
					continue
				}
				info, err := ver.Info()
				if err != nil {
					continue
				}
				if bestVersion == "" || info.ModTime().After(bestMod) {
					bestVersion = ver.Name()
					bestMod = info.ModTime()
				}
			}
			if bestVersion == "" {
				continue
			}
			verDir := filepath.Join(pluginDir, bestVersion)
			source := "plugin:" + pl.Name()
			skills = append(skills, scanSkillsDir(filepath.Join(verDir, "skills"), source)...)

			for _, m := range readMCPConfigFile(filepath.Join(verDir, ".mcp.json"), source) {
				m.Status, m.Detail = checkConfigMCPHealth(m)
				mcps = append(mcps, m)
			}
		}
	}
	return mcps, skills
}

// --- Gemini (agy) ---

func inspectGeminiExtensions(home string) ProviderExtensions {
	res := ProviderExtensions{
		ProviderID: "gemini",
		MCPs:       []MCPServerInfo{},
		Skills:     []SkillInfo{},
	}

	mcpCfgPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	configMCPs := readMCPConfigFile(mcpCfgPath, "~/.gemini/config/mcp_config.json")
	seenMCP := map[string]struct{}{}

	if agyBin, err := findAgyBinary(); err == nil {
		out, cmdErr := runHiddenCommand(15*time.Second, home, agyBin, "mcp", "list")
		parsed := parseAgyMCPList(string(out))
		if len(parsed) > 0 {
			for i := range parsed {
				if parsed[i].Status == ExtensionStatusActive {
					parsed[i].Status, parsed[i].Detail = checkConfigMCPHealth(parsed[i])
				}
				seenMCP[strings.ToLower(parsed[i].Name)] = struct{}{}
			}
			res.MCPs = append(res.MCPs, parsed...)
		} else if cmdErr != nil && !strings.Contains(strings.ToLower(string(out)), "no mcp") {
			res.Error = fmt.Sprintf("agy mcp list failed: %v", cmdErr)
		}
	} else {
		res.Error = err.Error()
	}

	// Merge any config MCPs not returned by CLI.
	for _, m := range configMCPs {
		if isInternalSteelMCPName(m.Name) {
			continue
		}
		if _, exists := seenMCP[strings.ToLower(m.Name)]; exists {
			continue
		}
		if m.Status != ExtensionStatusDisabled {
			m.Status, m.Detail = checkConfigMCPHealth(m)
		}
		seenMCP[strings.ToLower(m.Name)] = struct{}{}
		res.MCPs = append(res.MCPs, m)
	}

	// Skills: global ~/.gemini/config/skills, plugins ~/.gemini/config/plugins/*/skills, built-in ~/.gemini/antigravity/builtin/skills.
	seenSkills := map[string]struct{}{}
	addSkills := func(list []SkillInfo) {
		for _, sk := range list {
			key := strings.ToLower(sk.Name)
			if _, dup := seenSkills[key]; !dup {
				seenSkills[key] = struct{}{}
				res.Skills = append(res.Skills, sk)
			}
		}
	}
	addSkills(scanSkillsDir(filepath.Join(home, ".gemini", "config", "skills"), "global"))
	pluginMCPs, pluginSkills := scanGeminiPlugins(home)
	for _, m := range pluginMCPs {
		if _, exists := seenMCP[strings.ToLower(m.Name)]; exists {
			continue
		}
		seenMCP[strings.ToLower(m.Name)] = struct{}{}
		res.MCPs = append(res.MCPs, m)
	}
	addSkills(pluginSkills)
	addSkills(scanSkillsDir(filepath.Join(home, ".gemini", "antigravity", "builtin", "skills"), "built-in"))

	return res
}

func parseAgyMCPList(raw string) []MCPServerInfo {
	var out []MCPServerInfo
	for _, line := range strings.Split(stripANSI(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 3 {
			continue
		}
		if strings.EqualFold(fields[0], "NAME") && strings.EqualFold(fields[1], "TYPE") {
			continue
		}
		name := fields[0]
		if isInternalSteelMCPName(name) {
			continue
		}
		transport := strings.ToLower(fields[1])
		rawStatus := strings.ToLower(fields[2])
		target := ""
		if len(fields) > 3 {
			target = strings.Join(fields[3:], " ")
		}

		status := ExtensionStatusUnknown
		detail := fields[2]
		switch {
		case rawStatus == "enabled" || rawStatus == "active" || rawStatus == "connected" || rawStatus == "ready":
			status = ExtensionStatusActive
			detail = "Enabled"
		case rawStatus == "disabled":
			status = ExtensionStatusDisabled
			detail = "Disabled"
		case strings.Contains(rawStatus, "err") || strings.Contains(rawStatus, "fail"):
			status = ExtensionStatusError
		}

		out = append(out, MCPServerInfo{
			Name:      name,
			Transport: transport,
			Target:    target,
			Source:    "~/.gemini/config/mcp_config.json",
			Status:    status,
			Detail:    detail,
		})
	}
	return out
}

func scanGeminiPlugins(home string) ([]MCPServerInfo, []SkillInfo) {
	pluginsDir := filepath.Join(home, ".gemini", "config", "plugins")
	entries, err := os.ReadDir(pluginsDir)
	if err != nil {
		return nil, nil
	}
	cfg := readJSONObject(filepath.Join(home, ".gemini", "config", "config.json"))
	pluginCfg, _ := cfg["plugins"].(map[string]any)

	var mcps []MCPServerInfo
	var skills []SkillInfo
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		disabled := false
		if rawState, ok := pluginCfg[entry.Name()].(map[string]any); ok {
			if en, ok := rawState["enabled"].(bool); ok && !en {
				disabled = true
			}
		}
		pDir := filepath.Join(pluginsDir, entry.Name())
		source := "plugin:" + entry.Name()
		for _, sk := range scanSkillsDir(filepath.Join(pDir, "skills"), source) {
			if disabled && sk.Status == ExtensionStatusActive {
				sk.Status = ExtensionStatusDisabled
				sk.Detail = "Plugin disabled"
			}
			skills = append(skills, sk)
		}
		for _, m := range readMCPConfigFile(filepath.Join(pDir, "mcp_config.json"), source) {
			if disabled {
				m.Status = ExtensionStatusDisabled
				m.Detail = "Plugin disabled"
			} else if m.Status != ExtensionStatusDisabled {
				m.Status, m.Detail = checkConfigMCPHealth(m)
			}
			mcps = append(mcps, m)
		}
	}
	return mcps, skills
}

// --- OpenAI (codex) ---

func inspectOpenAIExtensions(home string) ProviderExtensions {
	res := ProviderExtensions{
		ProviderID: "openai",
		MCPs:       []MCPServerInfo{},
		Skills:     []SkillInfo{},
	}

	codexDir := filepath.Join(home, ".codex")
	configPath := filepath.Join(codexDir, "config.toml")
	configMCPs := readCodexConfigTOMLMCPs(configPath, "~/.codex/config.toml")
	seenMCP := map[string]struct{}{}

	if bin, prefixArgs, err := findCodexCommand(); err == nil {
		args := append(append([]string(nil), prefixArgs...), "mcp", "list", "--json")
		out, cmdErr := runHiddenCommand(15*time.Second, home, bin, args...)
		parsed, parseErr := parseCodexMCPListJSON(out)
		if parseErr == nil {
			for i := range parsed {
				if parsed[i].Status == ExtensionStatusActive {
					parsed[i].Status, parsed[i].Detail = checkConfigMCPHealth(parsed[i])
				}
				seenMCP[strings.ToLower(parsed[i].Name)] = struct{}{}
			}
			res.MCPs = append(res.MCPs, parsed...)
		} else if cmdErr != nil {
			res.Error = fmt.Sprintf("codex mcp list failed: %v", cmdErr)
		}
	} else {
		res.Error = err.Error()
	}

	if len(res.MCPs) == 0 && len(configMCPs) > 0 {
		for _, m := range configMCPs {
			if _, dup := seenMCP[strings.ToLower(m.Name)]; dup {
				continue
			}
			if m.Status != ExtensionStatusDisabled {
				m.Status, m.Detail = checkConfigMCPHealth(m)
			}
			seenMCP[strings.ToLower(m.Name)] = struct{}{}
			res.MCPs = append(res.MCPs, m)
		}
	}

	// Skills: user ~/.codex/skills, built-in ~/.codex/skills/.system, and cached plugins.
	seenSkills := map[string]struct{}{}
	addSkills := func(list []SkillInfo) {
		for _, sk := range list {
			key := strings.ToLower(sk.Name)
			if _, dup := seenSkills[key]; !dup {
				seenSkills[key] = struct{}{}
				res.Skills = append(res.Skills, sk)
			}
		}
	}
	addSkills(scanSkillsDir(filepath.Join(codexDir, "skills"), "~/.codex/skills"))
	addSkills(scanSkillsDir(filepath.Join(codexDir, "skills", ".system"), "built-in"))
	pluginMCPs, pluginSkills := scanCodexCachedPlugins(codexDir, configPath)
	for _, m := range pluginMCPs {
		if _, dup := seenMCP[strings.ToLower(m.Name)]; dup {
			continue
		}
		seenMCP[strings.ToLower(m.Name)] = struct{}{}
		res.MCPs = append(res.MCPs, m)
	}
	addSkills(pluginSkills)

	return res
}

func parseCodexMCPListJSON(raw []byte) ([]MCPServerInfo, error) {
	trimmed := strings.TrimSpace(stripANSI(string(raw)))
	if trimmed == "" {
		return nil, fmt.Errorf("empty codex mcp list output")
	}
	start := strings.IndexByte(trimmed, '[')
	end := strings.LastIndexByte(trimmed, ']')
	if start < 0 || end < start {
		return nil, fmt.Errorf("no JSON array in codex mcp list output")
	}
	var entries []struct {
		Name           string `json:"name"`
		Enabled        bool   `json:"enabled"`
		DisabledReason string `json:"disabled_reason"`
		AuthStatus     string `json:"auth_status"`
		Transport      *struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			URL     string   `json:"url"`
		} `json:"transport"`
	}
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &entries); err != nil {
		return nil, err
	}

	out := make([]MCPServerInfo, 0, len(entries))
	for _, entry := range entries {
		name := strings.TrimSpace(entry.Name)
		if name == "" || isInternalSteelMCPName(name) {
			continue
		}
		transport := ""
		target := ""
		if entry.Transport != nil {
			t := strings.ToLower(strings.TrimSpace(entry.Transport.Type))
			switch t {
			case "streamable_http", "http":
				transport = "http"
			case "sse":
				transport = "sse"
			case "stdio":
				transport = "stdio"
			default:
				transport = t
			}
			if u := strings.TrimSpace(entry.Transport.URL); u != "" {
				target = u
				if transport == "" {
					transport = "http"
				}
			} else if cmd := strings.TrimSpace(entry.Transport.Command); cmd != "" {
				parts := append([]string{cmd}, entry.Transport.Args...)
				target = strings.Join(parts, " ")
				if transport == "" {
					transport = "stdio"
				}
			}
		}

		status := ExtensionStatusActive
		detail := "Enabled"
		if !entry.Enabled {
			status = ExtensionStatusDisabled
			detail = strings.TrimSpace(entry.DisabledReason)
			if detail == "" {
				detail = "Disabled"
			}
		} else {
			authLow := strings.ToLower(strings.TrimSpace(entry.AuthStatus))
			if strings.Contains(authLow, "not_logged_in") || strings.Contains(authLow, "unauthenticated") || strings.Contains(authLow, "expired") {
				status = ExtensionStatusError
				detail = "Needs authentication"
			}
		}

		out = append(out, MCPServerInfo{
			Name:      name,
			Transport: transport,
			Target:    target,
			Source:    "~/.codex/config.toml",
			Status:    status,
			Detail:    detail,
		})
	}
	return out, nil
}

// readCodexConfigTOMLMCPs parses top-level `[mcp_servers.<name>]` entries from ~/.codex/config.toml as a fallback.
func readCodexConfigTOMLMCPs(path, source string) map[string]MCPServerInfo {
	out := map[string]MCPServerInfo{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	type rawSrv struct {
		command  string
		url      string
		disabled bool
	}
	servers := map[string]*rawSrv{}
	current := ""
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			sec := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			current = ""
			if rest, ok := strings.CutPrefix(sec, "mcp_servers."); ok && !strings.Contains(rest, ".") {
				name := trimYAMLQuotes(rest)
				if name != "" && !isInternalSteelMCPName(name) {
					current = name
					if servers[name] == nil {
						servers[name] = &rawSrv{}
					}
				}
			}
			continue
		}
		if current == "" {
			continue
		}
		k, v, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		val := strings.TrimSpace(v)
		switch key {
		case "command":
			servers[current].command = trimYAMLQuotes(val)
		case "url":
			servers[current].url = trimYAMLQuotes(val)
		case "enabled":
			if strings.EqualFold(val, "false") {
				servers[current].disabled = true
			}
		case "disabled":
			if strings.EqualFold(val, "true") {
				servers[current].disabled = true
			}
		}
	}
	for name, srv := range servers {
		transport := ""
		target := ""
		if srv.url != "" {
			transport = "http"
			target = srv.url
		} else if srv.command != "" {
			transport = "stdio"
			target = srv.command
		}
		status := ExtensionStatusUnknown
		detail := ""
		if srv.disabled {
			status = ExtensionStatusDisabled
			detail = "Disabled"
		}
		out[name] = MCPServerInfo{
			Name:      name,
			Transport: transport,
			Target:    target,
			Source:    source,
			Status:    status,
			Detail:    detail,
		}
	}
	return out
}

func readCodexPluginStates(configPath string) map[string]bool {
	states := map[string]bool{}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return states
	}
	current := ""
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			sec := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			current = ""
			if rest, ok := strings.CutPrefix(sec, "plugins."); ok {
				current = trimYAMLQuotes(rest)
			}
			continue
		}
		if current == "" {
			continue
		}
		k, v, ok := strings.Cut(trimmed, "=")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(k), "enabled") {
			states[strings.ToLower(current)] = strings.EqualFold(strings.TrimSpace(v), "true")
		}
	}
	return states
}

func scanCodexCachedPlugins(codexDir, configPath string) ([]MCPServerInfo, []SkillInfo) {
	cacheRoot := filepath.Join(codexDir, "plugins", "cache")
	marketplaces, err := os.ReadDir(cacheRoot)
	if err != nil {
		return nil, nil
	}
	pluginStates := readCodexPluginStates(configPath)

	var mcps []MCPServerInfo
	var skills []SkillInfo
	for _, mp := range marketplaces {
		if !mp.IsDir() || strings.HasPrefix(mp.Name(), ".") {
			continue
		}
		mpDir := filepath.Join(cacheRoot, mp.Name())
		plugins, err := os.ReadDir(mpDir)
		if err != nil {
			continue
		}
		for _, pl := range plugins {
			if !pl.IsDir() || strings.HasPrefix(pl.Name(), ".") {
				continue
			}
			pluginDir := filepath.Join(mpDir, pl.Name())
			versions, err := os.ReadDir(pluginDir)
			if err != nil {
				continue
			}
			var bestVersion string
			var bestMod time.Time
			for _, ver := range versions {
				if !ver.IsDir() || strings.HasPrefix(ver.Name(), ".") {
					continue
				}
				info, err := ver.Info()
				if err != nil {
					continue
				}
				if bestVersion == "" || info.ModTime().After(bestMod) {
					bestVersion = ver.Name()
					bestMod = info.ModTime()
				}
			}
			if bestVersion == "" {
				continue
			}
			pluginKey := strings.ToLower(pl.Name() + "@" + mp.Name())
			disabled := false
			if en, exists := pluginStates[pluginKey]; exists && !en {
				disabled = true
			}
			verDir := filepath.Join(pluginDir, bestVersion)
			source := "plugin:" + pl.Name()
			for _, sk := range scanSkillsDir(filepath.Join(verDir, "skills"), source) {
				if disabled && sk.Status == ExtensionStatusActive {
					sk.Status = ExtensionStatusDisabled
					sk.Detail = "Plugin disabled"
				}
				skills = append(skills, sk)
			}
			for _, m := range readMCPConfigFile(filepath.Join(verDir, ".mcp.json"), source) {
				if disabled {
					m.Status = ExtensionStatusDisabled
					m.Detail = "Plugin disabled"
				} else if m.Status != ExtensionStatusDisabled {
					m.Status, m.Detail = checkConfigMCPHealth(m)
				}
				mcps = append(mcps, m)
			}
		}
	}
	return mcps, skills
}

// --- Shared MCP Config & Health Helpers ---

func readMCPConfigFile(path, source string) map[string]MCPServerInfo {
	out := map[string]MCPServerInfo{}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	var root struct {
		MCPServers map[string]struct {
			Type      string   `json:"type"`
			Command   string   `json:"command"`
			Args      []string `json:"args"`
			URL       string   `json:"url"`
			ServerURL string   `json:"serverUrl"`
			Disabled  bool     `json:"disabled"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return out
	}
	for name, srv := range root.MCPServers {
		if isInternalSteelMCPName(name) {
			continue
		}
		target := strings.TrimSpace(srv.URL)
		if target == "" {
			target = strings.TrimSpace(srv.ServerURL)
		}
		transport := strings.ToLower(strings.TrimSpace(srv.Type))
		if target != "" {
			if transport == "" {
				transport = "http"
			}
		} else if srv.Command != "" {
			if transport == "" {
				transport = "stdio"
			}
			parts := append([]string{srv.Command}, srv.Args...)
			target = strings.Join(parts, " ")
		}
		status := ExtensionStatusUnknown
		detail := ""
		if srv.Disabled {
			status = ExtensionStatusDisabled
			detail = "Disabled"
		}
		out[name] = MCPServerInfo{
			Name:      name,
			Transport: transport,
			Target:    target,
			Source:    source,
			Status:    status,
			Detail:    detail,
		}
	}
	return out
}

func inferTransport(target string) string {
	low := strings.ToLower(strings.TrimSpace(target))
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		return "http"
	}
	if low != "" {
		return "stdio"
	}
	return ""
}

// checkConfigMCPHealth performs a lightweight static/reachability check for MCPs whose CLI does not probe health.
func checkConfigMCPHealth(m MCPServerInfo) (ExtensionStatus, string) {
	target := strings.TrimSpace(m.Target)
	if target == "" {
		return ExtensionStatusError, "Missing command or URL"
	}
	if m.Transport == "http" || m.Transport == "sse" || strings.HasPrefix(strings.ToLower(target), "http://") || strings.HasPrefix(strings.ToLower(target), "https://") {
		if strings.Contains(strings.ToLower(target), "?login") {
			return ExtensionStatusError, "Needs authentication"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return ExtensionStatusError, fmt.Sprintf("Invalid URL: %v", err)
		}
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
		if err != nil {
			return ExtensionStatusError, fmt.Sprintf("Unreachable: %v", err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return ExtensionStatusError, "Needs authentication"
		}
		if resp.StatusCode >= 500 {
			return ExtensionStatusError, fmt.Sprintf("Server error (HTTP %d)", resp.StatusCode)
		}
		return ExtensionStatusActive, "Reachable"
	}

	// Stdio command check: verify executable resolves (and if an explicit local script path follows, check it too).
	cmdPath, rest := splitCommandExecutable(target)
	if cmdPath == "" {
		return ExtensionStatusError, "Missing command"
	}
	if !commandExists(cmdPath) {
		return ExtensionStatusError, fmt.Sprintf("Command not found: %s", cmdPath)
	}
	if script := firstScriptPathArg(rest); script != "" {
		if _, err := os.Stat(script); err != nil {
			return ExtensionStatusError, fmt.Sprintf("Target script not found: %s", filepath.Base(script))
		}
	}
	return ExtensionStatusActive, "Enabled"
}

func splitCommandExecutable(target string) (exe string, rest string) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return "", ""
	}
	if trimmed[0] == '"' {
		if end := strings.Index(trimmed[1:], `"`); end >= 0 {
			return trimmed[1 : 1+end], strings.TrimSpace(trimmed[2+end:])
		}
	}
	// Handle unquoted Windows paths containing spaces if the full prefix up to .exe exists.
	low := strings.ToLower(trimmed)
	if idx := strings.Index(low, ".exe"); idx > 0 {
		cand := trimmed[:idx+4]
		if _, err := os.Stat(cand); err == nil {
			return cand, strings.TrimSpace(trimmed[idx+4:])
		}
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return "", ""
	}
	return fields[0], strings.TrimSpace(strings.TrimPrefix(trimmed, fields[0]))
}

func commandExists(cmd string) bool {
	if strings.ContainsAny(cmd, `/\`) {
		info, err := os.Stat(cmd)
		return err == nil && !info.IsDir()
	}
	_, err := exec.LookPath(cmd)
	return err == nil
}

func firstScriptPathArg(rest string) string {
	trimmed := strings.TrimSpace(rest)
	if trimmed == "" {
		return ""
	}
	for _, field := range strings.Fields(trimmed) {
		clean := strings.Trim(field, `"`)
		if strings.HasPrefix(clean, "-") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(clean))
		if ext == ".py" || ext == ".js" || ext == ".mjs" || ext == ".ts" || ext == ".exe" {
			if filepath.IsAbs(clean) {
				return clean
			}
		}
	}
	return ""
}

// --- Shared Skills Scanner ---

func scanSkillsDir(dir, source string) []SkillInfo {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []SkillInfo
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		out = append(out, inspectSkillDir(filepath.Join(dir, name), name, source))
	}
	return out
}

func inspectSkillDir(skillDir, folderName, source string) SkillInfo {
	skillPath := filepath.Join(skillDir, "SKILL.md")
	raw, err := os.ReadFile(skillPath)
	if err != nil {
		return SkillInfo{
			Name:   folderName,
			Source: source,
			Path:   skillDir,
			Status: ExtensionStatusError,
			Detail: "Missing SKILL.md",
		}
	}

	content := strings.TrimPrefix(string(raw), "\uFEFF") // strip UTF-8 BOM
	if strings.TrimSpace(content) == "" {
		return SkillInfo{
			Name:   folderName,
			Source: source,
			Path:   skillPath,
			Status: ExtensionStatusError,
			Detail: "SKILL.md is empty",
		}
	}

	fmName, fmDesc, fmErr := parseSkillFrontmatter(content)
	displayName := fmName
	if displayName == "" {
		displayName = folderName
	}
	if fmErr != "" {
		return SkillInfo{
			Name:        displayName,
			Description: fmDesc,
			Source:      source,
			Path:        skillPath,
			Status:      ExtensionStatusError,
			Detail:      fmErr,
		}
	}

	return SkillInfo{
		Name:        displayName,
		Description: fmDesc,
		Source:      source,
		Path:        skillPath,
		Status:      ExtensionStatusActive,
	}
}

// parseSkillFrontmatter extracts name and description from YAML frontmatter and reports structural errors.
func parseSkillFrontmatter(content string) (name, description, errMsg string) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", "", "Missing YAML frontmatter"
	}

	endIdx := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			endIdx = i
			break
		}
	}
	if endIdx < 0 {
		return "", "", "Unclosed YAML frontmatter"
	}

	fmLines := lines[1:endIdx]
	for i := 0; i < len(fmLines); i++ {
		line := fmLines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		// Only handle top-level keys (no leading whitespace).
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		colon := strings.Index(line, ":")
		if colon <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:colon]))
		val := strings.TrimSpace(line[colon+1:])

		if val == ">" || val == ">-" || val == ">+" || val == "|" || val == "|-" || val == "|+" {
			var block []string
			for i+1 < len(fmLines) {
				next := fmLines[i+1]
				if strings.TrimSpace(next) == "" {
					i++
					continue
				}
				if !strings.HasPrefix(next, " ") && !strings.HasPrefix(next, "\t") {
					break
				}
				block = append(block, strings.TrimSpace(next))
				i++
			}
			val = strings.Join(block, " ")
		} else {
			val = trimYAMLQuotes(val)
		}

		switch key {
		case "name":
			name = val
		case "description":
			description = val
		}
	}

	if strings.TrimSpace(description) == "" {
		return name, "", "Missing description in frontmatter"
	}
	return name, description, ""
}

func trimYAMLQuotes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		return strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}
