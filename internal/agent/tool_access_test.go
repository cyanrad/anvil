package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"steel/internal/store"
)

func TestBuildToolAccessPromptPrefixListsOnlyRequestableTools(t *testing.T) {
	cases := []struct {
		name  string
		tools runTools
		want  []string
		skip  []string
	}{
		{"claude has no image tool", runTools{providerID: "claude"}, []string{"#Computer", "request_tool"}, []string{"#Image"}},
		{"gemini can request both", runTools{providerID: "gemini"}, []string{"#Computer", "#Image", "image-generator"}, nil},
		{"enabled computer is not offered", runTools{providerID: "cursor", computer: true}, []string{"#Image"}, []string{"#Computer -"}},
	}
	for _, tc := range cases {
		got := buildToolAccessPromptPrefix(tc.tools)
		for _, want := range tc.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: prefix missing %q:\n%s", tc.name, want, got)
			}
		}
		for _, skip := range tc.skip {
			if strings.Contains(got, skip) {
				t.Errorf("%s: prefix unexpectedly contains %q:\n%s", tc.name, skip, got)
			}
		}
	}
	if got := buildToolAccessPromptPrefix(runTools{providerID: "gemini", computer: true, image: true}); got != "" {
		t.Fatalf("expected no prefix when every tool is enabled, got %q", got)
	}
}

func TestRequestToolQueuesApprovalAndResolveReportsDecision(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	proj, err := st.CreateProject(store.CreateProjectInput{Name: "P", Folder: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := st.CreateChat(proj.ID, "Desktop", "claude", "opus", "high")
	if err != nil {
		t.Fatal(err)
	}

	r := NewRunner(st)
	r.mu.Lock()
	r.active["run-claude"] = activeRun{cancel: func() {}, chatID: chat.ID, tools: runTools{providerID: "claude"}}
	r.active["run-busy"] = activeRun{cancel: func() {}, chatID: chat.ID, tools: runTools{providerID: "gemini", computer: true}}
	r.mu.Unlock()
	events := make(chan StreamEvent, 8)
	BindEmitter(r, func(ev StreamEvent) { events <- ev })

	call := func(runID, args string) mcpToolResult {
		return r.executeMCPTool(context.Background(), "request_tool", json.RawMessage(args), mcpCallContext{runID: runID})
	}
	for _, tc := range []struct{ runID, args, want string }{
		{"run-claude", `{"tool":"image","reason":"x"}`, "no built-in image generation"},
		{"run-busy", `{"tool":"computer","reason":"x"}`, "already enabled"},
		{"run-claude", `{"tool":"browser","reason":"x"}`, "unknown tool"},
		{"run-gone", `{"tool":"computer","reason":"x"}`, "active Steel chat run"},
	} {
		res := call(tc.runID, tc.args)
		if !res.IsError || !strings.Contains(res.Content[0].Text, tc.want) {
			t.Fatalf("%s %s = %+v, want error containing %q", tc.runID, tc.args, res, tc.want)
		}
	}

	res := call("run-claude", `{"tool":"Computer","reason":"  Minimize the\nExplorer window "}`)
	if res.IsError || !strings.Contains(res.Content[0].Text, "#Computer") {
		t.Fatalf("request_tool = %+v", res)
	}
	req := <-events
	if req.Kind != "approval_request" || req.ChatID != chat.ID || req.Action != store.ApprovalActionTool ||
		req.Tool != toolComputer || req.Reason != "Minimize the Explorer window" || req.ApprovalID == "" {
		t.Fatalf("approval_request = %+v", req)
	}
	pending, err := st.ListChatPendingApprovals(chat.ID)
	if err != nil || len(pending) != 1 || pending[0].Tool != toolComputer {
		t.Fatalf("pending = %+v, %v", pending, err)
	}

	if err := r.ResolveApproval(req.ApprovalID, true); err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}
	resolved := <-events
	if resolved.Kind != "approval_resolved" || resolved.ApprovalID != req.ApprovalID || !resolved.Approved ||
		resolved.Tool != toolComputer || resolved.Action != store.ApprovalActionTool || resolved.ChatID != chat.ID ||
		resolved.Reason != "Minimize the Explorer window" {
		t.Fatalf("approval_resolved = %+v", resolved)
	}
	// Tool approvals never touch tickets.
	select {
	case ev := <-events:
		t.Fatalf("unexpected extra event %+v", ev)
	default:
	}
	if pending, _ := st.ListChatPendingApprovals(chat.ID); len(pending) != 0 {
		t.Fatalf("approval not deleted: %+v", pending)
	}
}
