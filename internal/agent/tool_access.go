package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"steel/internal/store"
)

// Capability tools the user normally enables with a # mention. When a prompt needs one without
// mentioning it, the agent calls request_tool and Steel asks the user before enabling it.
const (
	toolComputer = "computer"
	toolImage    = "image"
)

var toolTokens = map[string]string{
	toolComputer: "#Computer",
	toolImage:    "#Image",
}

// runTools records which capability tools a run has and which provider runs it.
type runTools struct {
	providerID string
	computer   bool
	image      bool
}

// requestable lists the capabilities this run could still be granted, in display order.
func (t runTools) requestable() []string {
	var out []string
	if !t.computer {
		out = append(out, toolComputer)
	}
	if !t.image && nativeImageTools[t.providerID] != "" {
		out = append(out, toolImage)
	}
	return out
}

func buildToolAccessPromptPrefix(tools runTools) string {
	available := tools.requestable()
	if len(available) == 0 {
		return ""
	}
	descriptions := map[string]string{
		toolComputer: "#Computer (tool: \"computer\") - see the user's screen and control their mouse, keyboard, and desktop windows, e.g. \"minimize my Explorer window\"",
		toolImage:    "#Image (tool: \"image\") - generate images with your built-in " + nativeImageTools[tools.providerID] + ", e.g. \"create an image of a guy\"",
	}
	var b strings.Builder
	b.WriteString("[Steel Tool Access]\n")
	b.WriteString("These capabilities are off for this turn. The user can enable them:\n")
	for _, tool := range available {
		b.WriteString("- " + descriptions[tool] + "\n")
	}
	b.WriteString("If the user's request needs one of them or strongly implies it, call the steel MCP tool request_tool once with that tool and a short reason, then end your turn with one short sentence saying you are waiting for the user's approval. ")
	b.WriteString("Do not work around a missing capability with shell commands, scripts, drawing code, or external services. If the user approves, Steel continues this chat with the tool enabled.\n")
	b.WriteString("[/Steel Tool Access]\n\n")
	return b.String()
}

func requestToolMCPTool() mcpToolDef {
	return mcpToolDef{
		Name:        "request_tool",
		Description: "Ask the user to enable a capability that is off for this turn: 'computer' (#Computer desktop control) or 'image' (#Image generation). Shows a non-blocking approval card in the Steel chat. If the user approves, Steel continues this chat with the tool enabled, so end your turn after calling this.",
		InputSchema: map[string]any{
			"type":     "object",
			"required": []string{"tool", "reason"},
			"properties": map[string]any{
				"tool": map[string]any{
					"type":        "string",
					"enum":        []string{toolComputer, toolImage},
					"description": "Capability to request.",
				},
				"reason": map[string]any{
					"type":        "string",
					"description": "One short sentence shown to the user, e.g. 'Minimize the File Explorer window'.",
				},
			},
		},
	}
}

func (r *Runner) executeRequestTool(rawArgs json.RawMessage, callCtx mcpCallContext) mcpToolResult {
	var args struct {
		Tool   string `json:"tool"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return mcpErrorResult("invalid arguments: " + err.Error())
	}
	tool := strings.ToLower(strings.TrimSpace(args.Tool))
	token := toolTokens[tool]
	if token == "" {
		return mcpErrorResult(fmt.Sprintf("unknown tool %q; use 'computer' or 'image'", args.Tool))
	}

	r.mu.Lock()
	run, ok := r.active[callCtx.runID]
	r.mu.Unlock()
	if !ok || run.chatID == "" {
		return mcpErrorResult("request_tool is only available inside an active Steel chat run")
	}
	switch {
	case tool == toolComputer && run.tools.computer, tool == toolImage && run.tools.image:
		return mcpErrorResult(token + " is already enabled for this turn. Use it directly.")
	case tool == toolImage && nativeImageTools[run.tools.providerID] == "":
		return mcpErrorResult("This provider has no built-in image generation. Tell the user to switch this chat to a provider that supports #Image.")
	}

	approval, err := r.queueApproval(callCtx.runID, store.PendingApproval{
		ChatID: run.chatID,
		Action: store.ApprovalActionTool,
		Tool:   tool,
		Reason: truncateSingleLine(args.Reason, 200),
	})
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	return mcpJSONResult(map[string]any{
		"pendingApproval": true,
		"approvalId":      approval.ID,
		"tool":            tool,
		"message":         fmt.Sprintf("Asked the user to enable %s. End your turn now with one short sentence saying you are waiting for approval. If they approve, Steel continues this chat with %s enabled.", token, token),
	})
}
