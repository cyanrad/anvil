package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"steel/internal/store"
)

// codexHomeDir resolves $CODEX_HOME when configured, falling back to ~/.codex.
func codexHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("CODEX_HOME")); env != "" {
		return env
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".codex")
	}
	return ""
}

// findCodexCommand locates the native codex.exe binary directly so Windows never spawns
// PowerShell/cmd shims or hits MAX_PATH issues on deep WinGet npm prefixes.
func findCodexCommand() (string, []string, error) {
	home, _ := os.UserHomeDir()
	var candidates []string
	if codexHome := codexHomeDir(); codexHome != "" {
		candidates = append(candidates,
			filepath.Join(codexHome, "cli", "node_modules", "@openai", "codex-win32-x64", "vendor", "x86_64-pc-windows-msvc", "bin", "codex.exe"),
			filepath.Join(codexHome, "cli", "node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-x64", "vendor", "x86_64-pc-windows-msvc", "bin", "codex.exe"),
		)
	}
	if home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", "codex"+exeSuffix),
		)
	}
	for _, cand := range candidates {
		if isUsableCodexBinary(cand) {
			return cand, nil, nil
		}
	}

	if looked, err := exec.LookPath("codex"); err == nil {
		if strings.EqualFold(filepath.Ext(looked), ".exe") && isUsableCodexBinary(looked) {
			return looked, nil, nil
		}
		dir := filepath.Dir(looked)
		for _, rel := range []string{
			filepath.Join("node_modules", "@openai", "codex-win32-x64", "vendor", "x86_64-pc-windows-msvc", "bin", "codex.exe"),
			filepath.Join("node_modules", "@openai", "codex", "node_modules", "@openai", "codex-win32-x64", "vendor", "x86_64-pc-windows-msvc", "bin", "codex.exe"),
		} {
			cand := filepath.Join(dir, rel)
			if isUsableCodexBinary(cand) {
				return cand, nil, nil
			}
		}
		return looked, nil, nil
	}

	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		cand := filepath.Join(local, "OpenAI", "Codex", "bin", "codex.exe")
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand, nil, nil
		}
	}

	return "", nil, errors.New("codex CLI not found; install it via npm install -g @openai/codex")
}

// isUsableCodexBinary checks that codex.exe exists and its sibling codex-code-mode-host.exe
// fits within Windows' 260-character MAX_PATH limit when present in a vendor layout.
func isUsableCodexBinary(binPath string) bool {
	info, err := os.Stat(binPath)
	if err != nil || info.IsDir() {
		return false
	}
	hostPath := filepath.Join(filepath.Dir(binPath), "codex-code-mode-host.exe")
	if len(hostPath) >= 255 {
		return false
	}
	return true
}

// resolveImageAttachmentPaths returns unique local paths for attached image files (excluding non-image data files)
// so Codex can receive them natively via `-i <path>`.
func resolveImageAttachmentPaths(st *store.Store, projectID string, attachments []store.ChatAttachment, tickets ...store.Ticket) []string {
	if st == nil || (len(attachments) == 0 && len(tickets) == 0) {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	add := func(att store.ChatAttachment) {
		if seen[att.FileName] {
			return
		}
		mime := strings.ToLower(strings.TrimSpace(att.MimeType))
		if mime != "" && !strings.HasPrefix(mime, "image/") {
			return
		}
		absPath, err := st.ResolveChatAttachmentPath(projectID, att.FileName)
		if err != nil {
			return
		}
		seen[att.FileName] = true
		out = append(out, absPath)
	}
	for _, ticket := range tickets {
		if ticket.ProjectID == projectID {
			for _, image := range ticket.Images {
				add(image)
			}
		}
	}
	for _, att := range attachments {
		add(att)
	}
	return out
}

// buildCodexExecArgs builds CLI flags for `codex exec` or `codex exec resume`, reading the prompt from stdin (`-`).
func buildCodexExecArgs(cliModel string, effort EffortLevel, resumeConvID, attachmentsDir, computerDir string, imagePaths, mcpArgs []string) []string {
	var args []string
	if resumeConvID != "" {
		args = append(args, "exec", "resume")
	} else {
		args = append(args, "exec")
	}
	args = append(args,
		"--json",
		"--model", cliModel,
		"--dangerously-bypass-approvals-and-sandbox",
		"--dangerously-bypass-hook-trust",
		"--skip-git-repo-check",
	)
	if effort != "" {
		args = append(args, "-c", fmt.Sprintf("model_reasoning_effort=%q", string(effort)))
	}
	if resumeConvID == "" {
		if attachmentsDir != "" {
			args = append(args, "--add-dir", attachmentsDir)
		}
		if computerDir != "" && !strings.EqualFold(computerDir, attachmentsDir) {
			args = append(args, "--add-dir", computerDir)
		}
	}
	for _, img := range imagePaths {
		args = append(args, "-i", img)
	}
	args = append(args, mcpArgs...)
	if resumeConvID != "" {
		args = append(args, resumeConvID, "-")
	} else {
		args = append(args, "-")
	}
	return args
}

// codexStreamState tracks streamed item text across item.started / item.updated / item.completed
// so cumulative Codex updates never duplicate already-emitted text or thinking deltas.
type codexStreamState struct {
	threadID    string
	emittedText map[string]string
	startedItem map[string]bool
}

func newCodexStreamState() *codexStreamState {
	return &codexStreamState{
		emittedText: make(map[string]string),
		startedItem: make(map[string]bool),
	}
}

type codexStreamEnvelope struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Error    *struct {
		Message string `json:"message"`
	} `json:"error"`
	Item *codexStreamItem `json:"item"`
}

type codexStreamItem struct {
	ID               string           `json:"id"`
	Type             string           `json:"type"`
	Text             string           `json:"text"`
	Phase            string           `json:"phase"`
	Command          string           `json:"command"`
	AggregatedOutput string           `json:"aggregated_output"`
	ExitCode         *int             `json:"exit_code"`
	Status           string           `json:"status"`
	Query            string           `json:"query"`
	Message          string           `json:"message"`
	Server           string           `json:"server"`
	Tool             string           `json:"tool"`
	Arguments        map[string]any   `json:"arguments"`
	Result           any              `json:"result"`
	Error            any              `json:"error"`
	Changes          []codexFilePatch `json:"changes"`
	Items            []codexTodoItem  `json:"items"`
	OutputPath       string           `json:"output_path"`
	Path             string           `json:"path"`
	ImagePath        string           `json:"image_path"`
}

type codexFilePatch struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

type codexTodoItem struct {
	Text      string `json:"text"`
	Completed bool   `json:"completed"`
	Status    string `json:"status"`
}

func parseCodexStreamLines(runID, line string) []StreamEvent {
	events, _ := parseCodexStreamLinesWithStatus(runID, line, nil)
	return events
}

func parseCodexStreamLinesWithStatus(runID, line string, state *codexStreamState) ([]StreamEvent, bool) {
	if len(line) == 0 || line[0] != '{' {
		return nil, false
	}
	var env codexStreamEnvelope
	if err := json.Unmarshal([]byte(line), &env); err != nil || env.Type == "" {
		return nil, false
	}
	if state == nil {
		state = newCodexStreamState()
	}

	switch env.Type {
	case "thread.started":
		if env.ThreadID != "" {
			state.threadID = env.ThreadID
		}
		return []StreamEvent{{
			RunID:          runID,
			Kind:           "init",
			ConversationID: state.threadID,
		}}, true

	case "turn.completed":
		return []StreamEvent{{
			RunID:          runID,
			Kind:           "done",
			ConversationID: state.threadID,
		}}, true

	case "turn.failed":
		errMsg := strings.TrimSpace(env.Message)
		if env.Error != nil && strings.TrimSpace(env.Error.Message) != "" {
			errMsg = strings.TrimSpace(env.Error.Message)
		}
		if errMsg == "" {
			errMsg = "OpenAI Codex turn failed"
		}
		return []StreamEvent{{
			RunID:          runID,
			Kind:           "error",
			ConversationID: state.threadID,
			Error:          errMsg,
		}}, true

	case "error":
		errMsg := strings.TrimSpace(env.Message)
		if env.Error != nil && strings.TrimSpace(env.Error.Message) != "" {
			errMsg = strings.TrimSpace(env.Error.Message)
		}
		if errMsg == "" {
			errMsg = "OpenAI Codex error"
		}
		return []StreamEvent{{
			RunID:          runID,
			Kind:           "error",
			ConversationID: state.threadID,
			Error:          errMsg,
		}}, true

	case "item.started", "item.updated", "item.completed":
		if env.Item == nil {
			return nil, true
		}
		return parseCodexItemEvent(runID, env.Type, env.Item, state), true
	}

	return nil, true
}

func parseCodexItemEvent(runID, eventType string, item *codexStreamItem, state *codexStreamState) []StreamEvent {
	stepIdx := claudeToolStepIndex(item.ID)
	convID := state.threadID

	switch item.Type {
	case "reasoning":
		return emitCodexIncrementalText(runID, convID, stepIdx, item.ID, "thinking", item.Text, state)

	case "agent_message":
		return emitCodexIncrementalText(runID, convID, stepIdx, item.ID, "text", item.Text, state)

	case "command_execution":
		summary := summarizeCodexCommand(item.Command)
		if eventType == "item.started" {
			return []StreamEvent{{
				RunID:          runID,
				Kind:           "tool_start",
				StepIndex:      stepIdx,
				ConversationID: convID,
				ToolName:       "shell",
				ToolSummary:    summary,
			}}
		}
		if eventType == "item.completed" {
			return []StreamEvent{{
				RunID:          runID,
				Kind:           "tool_done",
				StepIndex:      stepIdx,
				ConversationID: convID,
				ToolName:       "shell",
				ToolSummary:    summary,
				ToolOutput:     formatCodexCommandOutput(item.AggregatedOutput, item.ExitCode),
			}}
		}
		return nil

	case "file_change":
		toolName, summary, output := summarizeCodexFileChanges(item.Changes)
		if eventType == "item.started" {
			return []StreamEvent{{
				RunID:          runID,
				Kind:           "tool_start",
				StepIndex:      stepIdx,
				ConversationID: convID,
				ToolName:       toolName,
				ToolSummary:    summary,
			}}
		}
		if eventType == "item.completed" {
			return []StreamEvent{{
				RunID:          runID,
				Kind:           "tool_done",
				StepIndex:      stepIdx,
				ConversationID: convID,
				ToolName:       toolName,
				ToolSummary:    summary,
				ToolOutput:     output,
			}}
		}
		return nil

	case "mcp_tool_call":
		provider := normalizeMCPProviderName(item.Server)
		toolName := strings.TrimSpace(item.Tool)
		switch {
		case provider != "" && toolName != "":
			toolName = provider + ":" + toolName
		case toolName == "":
			toolName = "mcp"
		}
		if isSteelAskUserToolName(toolName) || isSteelChecklistToolName(toolName) {
			return nil
		}
		summary := summarizeToolParams(item.Arguments)
		if eventType == "item.started" {
			return []StreamEvent{{
				RunID:          runID,
				Kind:           "tool_start",
				StepIndex:      stepIdx,
				ConversationID: convID,
				ToolName:       toolName,
				ToolSummary:    summary,
			}}
		}
		if eventType == "item.completed" {
			return []StreamEvent{{
				RunID:          runID,
				Kind:           "tool_done",
				StepIndex:      stepIdx,
				ConversationID: convID,
				ToolName:       toolName,
				ToolSummary:    summary,
				ToolOutput:     extractCodexMCPOutput(item.Result, item.Error),
			}}
		}
		return nil

	case "web_search":
		summary := strings.TrimSpace(item.Query)
		if eventType == "item.started" {
			return []StreamEvent{{
				RunID:          runID,
				Kind:           "tool_start",
				StepIndex:      stepIdx,
				ConversationID: convID,
				ToolName:       "web_search",
				ToolSummary:    summary,
			}}
		}
		if eventType == "item.completed" {
			return []StreamEvent{{
				RunID:          runID,
				Kind:           "tool_done",
				StepIndex:      stepIdx,
				ConversationID: convID,
				ToolName:       "web_search",
				ToolSummary:    summary,
			}}
		}
		return nil

	case "todo_list":
		if len(item.Items) == 0 {
			return nil
		}
		clItems := make([]ChecklistItem, 0, len(item.Items))
		for _, it := range item.Items {
			text := strings.TrimSpace(it.Text)
			if text == "" {
				continue
			}
			status := "pending"
			if it.Completed {
				status = "completed"
			} else if strings.TrimSpace(it.Status) != "" {
				status = normalizeChecklistStatus(it.Status)
			}
			clItems = append(clItems, ChecklistItem{
				Text:   text,
				Status: status,
			})
		}
		if len(clItems) == 0 {
			return nil
		}
		block := ChecklistBlock{Items: clItems}
		return []StreamEvent{{
			RunID:          runID,
			Kind:           "checklist",
			StepIndex:      stepIdx,
			ConversationID: convID,
			PartID:         "checklist",
			Checklist:      &block,
		}}

	case "image_generation", "image_gen":
		if eventType == "item.started" {
			return []StreamEvent{{
				RunID:          runID,
				Kind:           "tool_start",
				StepIndex:      stepIdx,
				ConversationID: convID,
				ToolName:       "image_gen",
				ToolSummary:    summarizeToolParams(item.Arguments),
			}}
		}
		if eventType == "item.completed" {
			out := extractCodexImageOutput(item)
			return []StreamEvent{{
				RunID:          runID,
				Kind:           "tool_done",
				StepIndex:      stepIdx,
				ConversationID: convID,
				ToolName:       "image_gen",
				ToolSummary:    summarizeToolParams(item.Arguments),
				ToolOutput:     out,
			}}
		}
		return nil
	}

	return nil
}

func emitCodexIncrementalText(runID, convID string, stepIdx int, itemID, kind, fullText string, state *codexStreamState) []StreamEvent {
	if fullText == "" {
		return nil
	}
	prev := state.emittedText[itemID]
	var delta string
	switch {
	case prev == "":
		delta = fullText
	case fullText == prev:
		return nil
	case strings.HasPrefix(fullText, prev):
		delta = fullText[len(prev):]
	default:
		delta = fullText
	}
	if delta == "" {
		return nil
	}
	state.emittedText[itemID] = fullText
	var out []StreamEvent
	if !state.startedItem[itemID] {
		state.startedItem[itemID] = true
		out = append(out, StreamEvent{
			RunID:          runID,
			Kind:           "block_start",
			ConversationID: convID,
		})
	}
	out = append(out, StreamEvent{
		RunID:          runID,
		Kind:           kind,
		StepIndex:      stepIdx,
		ConversationID: convID,
		Delta:          delta,
	})
	return out
}

// summarizeCodexCommand strips the outer Windows PowerShell/cmd shell wrapper so tool cards show the actual command.
func summarizeCodexCommand(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	low := strings.ToLower(s)
	if idx := strings.Index(low, "powershell.exe"); idx >= 0 {
		if cmdIdx := strings.Index(low[idx:], "-command "); cmdIdx >= 0 {
			inner := strings.TrimSpace(s[idx+cmdIdx+len("-command "):])
			if len(inner) >= 2 && ((inner[0] == '\'' && inner[len(inner)-1] == '\'') || (inner[0] == '"' && inner[len(inner)-1] == '"')) {
				inner = strings.TrimSpace(inner[1 : len(inner)-1])
			}
			if inner != "" {
				s = inner
			}
		}
	}
	return truncateSingleLine(s, 140)
}

func formatCodexCommandOutput(raw string, exitCode *int) string {
	cleaned := strings.TrimSpace(stripANSI(raw))
	if cleaned != "" {
		return cleaned
	}
	if exitCode != nil && *exitCode != 0 {
		return fmt.Sprintf("Exited with code %d", *exitCode)
	}
	return ""
}

func summarizeCodexFileChanges(changes []codexFilePatch) (toolName, summary, output string) {
	if len(changes) == 0 {
		return "edit", "", ""
	}
	allAdd := true
	allDelete := true
	names := make([]string, 0, len(changes))
	lines := make([]string, 0, len(changes))
	for _, ch := range changes {
		k := strings.ToLower(strings.TrimSpace(ch.Kind))
		if k != "add" && k != "create" {
			allAdd = false
		}
		if k != "delete" && k != "remove" {
			allDelete = false
		}
		p := strings.TrimSpace(ch.Path)
		if p != "" {
			// Separator-agnostic basename: Codex reports native paths, which may be Windows-style.
			names = append(names, path.Base(strings.ReplaceAll(p, `\`, "/")))
			if k != "" {
				lines = append(lines, k+" "+p)
			} else {
				lines = append(lines, p)
			}
		}
	}
	switch {
	case allAdd:
		toolName = "write"
	case allDelete:
		toolName = "delete"
	default:
		toolName = "edit"
	}
	return toolName, strings.Join(names, ", "), strings.Join(lines, "\n")
}

func extractCodexMCPOutput(result, errVal any) string {
	if errVal != nil {
		switch e := errVal.(type) {
		case string:
			if strings.TrimSpace(e) != "" {
				return strings.TrimSpace(e)
			}
		case map[string]any:
			if msg, ok := e["message"].(string); ok && strings.TrimSpace(msg) != "" {
				return strings.TrimSpace(msg)
			}
		}
	}
	if result == nil {
		return ""
	}
	switch v := result.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		if items, ok := v["content"].([]any); ok {
			var parts []string
			for _, it := range items {
				if m, ok := it.(map[string]any); ok {
					if t, ok := m["text"].(string); ok && strings.TrimSpace(t) != "" {
						parts = append(parts, strings.TrimSpace(t))
					}
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "\n")
			}
		}
		if sc, ok := v["structured_content"]; ok && sc != nil {
			if b, err := json.Marshal(sc); err == nil {
				return string(b)
			}
		}
		if b, err := json.Marshal(v); err == nil {
			return string(b)
		}
	}
	return ""
}

func extractCodexImageOutput(item *codexStreamItem) string {
	for _, p := range []string{item.OutputPath, item.ImagePath, item.Path} {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			return "`" + trimmed + "`"
		}
	}
	if out := extractCodexMCPOutput(item.Result, item.Error); out != "" {
		return out
	}
	return strings.TrimSpace(item.Text)
}
