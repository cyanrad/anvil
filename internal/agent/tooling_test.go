package agent

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestGeminiUpdateStepsParsesAsChecklist(t *testing.T) {
	line := `{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":3,"state":"RUNNING","step_type":"tool","tool_name":"update_steps","tool_info":{"name":"update_steps","parameters":{"steps":[{"status":"in_progress","title":"Inspect stream parsers"},{"status":"pending","title":"Render checklist card"}]}}}}`

	ev, ok := parseStreamLine("run-1", line)
	if !ok {
		t.Fatalf("expected checklist event")
	}
	if ev.Kind != "checklist" {
		t.Fatalf("expected kind checklist, got %q", ev.Kind)
	}
	if ev.Checklist == nil || len(ev.Checklist.Items) != 2 {
		t.Fatalf("expected 2 checklist items, got %#v", ev.Checklist)
	}
	if ev.Checklist.Items[0].Status != "in_progress" || ev.Checklist.Items[0].Text != "Inspect stream parsers" {
		t.Fatalf("unexpected first item: %#v", ev.Checklist.Items[0])
	}
	if ev.Checklist.Items[1].Status != "pending" {
		t.Fatalf("unexpected second item: %#v", ev.Checklist.Items[1])
	}
}

func TestCursorUpdateTodosAndAskQuestion(t *testing.T) {
	startLine := `{"type":"tool_call","subtype":"started","call_id":"call-todo-1","session_id":"sess-1","tool_call":{"updateTodosToolCall":{"args":{"merge":true,"todos":[{"id":"t1","content":"Parse todos","status":"TODO_STATUS_IN_PROGRESS"}]}}}}`
	ev, ok := parseCursorStreamLine("run-1", startLine)
	if !ok || ev.Kind != "checklist" || ev.Checklist == nil {
		t.Fatalf("expected checklist start event, got ok=%v ev=%#v", ok, ev)
	}
	if !ev.Checklist.Merge || len(ev.Checklist.Items) != 1 || ev.Checklist.Items[0].Status != "in_progress" {
		t.Fatalf("unexpected start checklist: %#v", ev.Checklist)
	}

	doneLine := `{"type":"tool_call","subtype":"completed","call_id":"call-todo-1","session_id":"sess-1","tool_call":{"updateTodosToolCall":{"args":{"merge":true,"todos":[{"id":"t1","content":"Parse todos","status":"TODO_STATUS_COMPLETED"}]},"result":{"success":{"todos":[{"id":"t1","content":"Parse todos","status":"TODO_STATUS_COMPLETED"},{"id":"t2","content":"Wire UI","status":"TODO_STATUS_PENDING"}]}}}}}`
	ev2, ok := parseCursorStreamLine("run-1", doneLine)
	if !ok || ev2.Kind != "checklist" || ev2.Checklist == nil {
		t.Fatalf("expected checklist done event, got ok=%v ev=%#v", ok, ev2)
	}
	if ev2.Checklist.Merge || len(ev2.Checklist.Items) != 2 || ev2.Checklist.Items[0].Status != "completed" {
		t.Fatalf("expected authoritative merged result, got %#v", ev2.Checklist)
	}

	askDone := `{"type":"tool_call","subtype":"completed","call_id":"call-ask-1","session_id":"sess-1","tool_call":{"askQuestionToolCall":{"args":{"title":"Pick color","questions":[{"id":"color","prompt":"Favorite color?","options":[{"id":"blue","label":"Blue"},{"id":"red","label":"Red"}]}]},"result":{"rejected":{"reason":"Questions skipped by the user"}}}}}`
	evQ, ok := parseCursorStreamLine("run-1", askDone)
	if !ok || evQ.Kind != "question_resolved" || evQ.Question == nil {
		t.Fatalf("expected question_resolved event, got ok=%v ev=%#v", ok, evQ)
	}
	if evQ.Question.Status != "skipped" || evQ.Question.Title != "Pick color" || len(evQ.Question.Questions) != 1 || len(evQ.Question.Questions[0].Options) != 2 {
		t.Fatalf("unexpected question block: %#v", evQ.Question)
	}

	// Suppress duplicate generic tool card for Steel's own ask_user and update_checklist MCP tools.
	mcpAsk := `{"type":"tool_call","subtype":"started","call_id":"call-mcp-1","session_id":"sess-1","tool_call":{"mcpToolCall":{"args":{"providerIdentifier":"steel","toolName":"ask_user","args":{"questions":[]}}}}}`
	if _, ok := parseCursorStreamLine("run-1", mcpAsk); ok {
		t.Fatalf("expected steel:ask_user mcpToolCall to be suppressed")
	}
	mcpChecklist := `{"type":"tool_call","subtype":"started","call_id":"call-mcp-2","session_id":"sess-1","tool_call":{"mcpToolCall":{"args":{"providerIdentifier":"steel","toolName":"update_checklist","args":{"items":[]}}}}}`
	if _, ok := parseCursorStreamLine("run-1", mcpChecklist); ok {
		t.Fatalf("expected steel:update_checklist mcpToolCall to be suppressed")
	}
}

func TestClaudeTodoWriteTaskAndAskUserQuestion(t *testing.T) {
	todoLine := `{"type":"assistant","session_id":"c-1","message":{"content":[{"type":"tool_use","id":"tu-1","name":"TodoWrite","input":{"todos":[{"content":"Step A","activeForm":"Doing Step A","status":"in_progress"},{"content":"Step B","status":"completed"}]}}]}}`
	events := parseClaudeStreamLines("run-c", todoLine)
	if len(events) != 1 || events[0].Kind != "checklist" || events[0].Checklist == nil {
		t.Fatalf("expected checklist event, got %#v", events)
	}
	if events[0].Checklist.Items[0].ActiveForm != "Doing Step A" || events[0].Checklist.Items[1].Status != "completed" {
		t.Fatalf("unexpected claude checklist: %#v", events[0].Checklist)
	}

	taskCreate := `{"type":"assistant","session_id":"c-1","message":{"content":[{"type":"tool_use","id":"tu-2","name":"TaskCreate","input":{"id":"k1","subject":"Build widget","status":"pending"}}]}}`
	evCreate := parseClaudeStreamLines("run-c", taskCreate)
	if len(evCreate) != 1 || evCreate[0].Kind != "checklist" || !evCreate[0].Checklist.Merge {
		t.Fatalf("expected merge checklist for TaskCreate, got %#v", evCreate)
	}

	askLine := `{"type":"assistant","session_id":"c-1","message":{"content":[{"type":"tool_use","id":"tu-3","name":"AskUserQuestion","input":{"questions":[{"question":"Which DB?","header":"Storage","multiSelect":false,"options":[{"label":"SQLite"},{"label":"Postgres"}]}]}}]}}`
	evAsk := parseClaudeStreamLines("run-c", askLine)
	if len(evAsk) != 1 || evAsk[0].Kind != "question_request" || evAsk[0].Question == nil {
		t.Fatalf("expected question_request, got %#v", evAsk)
	}
	if len(evAsk[0].Question.Questions) != 1 || evAsk[0].Question.Questions[0].Prompt != "Which DB?" || len(evAsk[0].Question.Questions[0].Options) != 2 {
		t.Fatalf("unexpected claude question: %#v", evAsk[0].Question)
	}

	// Suppress mcp__steel__ask_user and mcp__steel__update_checklist raw tool_use.
	mcpAsk := `{"type":"assistant","session_id":"c-1","message":{"content":[{"type":"tool_use","id":"tu-4","name":"mcp__steel__ask_user","input":{"questions":[]}}]}}`
	if got := parseClaudeStreamLines("run-c", mcpAsk); len(got) != 0 {
		t.Fatalf("expected mcp__steel__ask_user to be suppressed, got %#v", got)
	}
	mcpChecklist := `{"type":"assistant","session_id":"c-1","message":{"content":[{"type":"tool_use","id":"tu-5","name":"mcp__steel__update_checklist","input":{"items":[]}}]}}`
	if got := parseClaudeStreamLines("run-c", mcpChecklist); len(got) != 0 {
		t.Fatalf("expected mcp__steel__update_checklist to be suppressed, got %#v", got)
	}
}

func TestTimelineChecklistMergeAndQuestionUpsert(t *testing.T) {
	tl := newTimeline()
	tl.upsertChecklist(ChecklistBlock{
		Items: []ChecklistItem{
			{ID: "1", Text: "First", Status: "in_progress"},
			{ID: "2", Text: "Second", Status: "pending"},
		},
	})
	merged := tl.upsertChecklist(ChecklistBlock{
		Merge: true,
		Items: []ChecklistItem{
			{ID: "1", Text: "First", Status: "completed"},
			{ID: "3", Text: "Third", Status: "pending"},
		},
	})
	if len(merged.Items) != 3 || merged.Items[0].Status != "completed" || merged.Items[2].Text != "Third" {
		t.Fatalf("unexpected merged checklist: %#v", merged)
	}

	tl.upsertQuestion(QuestionBlock{
		QuestionID: "q-1",
		Title:      "Confirm",
		Status:     "pending",
		Questions:  []QuestionItem{{ID: "mode", Prompt: "Pick mode"}},
	})
	tl.upsertQuestion(QuestionBlock{
		QuestionID: "q-1",
		Status:     "answered",
		Answers:    map[string][]string{"mode": {"Fast"}},
	})

	parts := tl.finish()
	if len(parts) != 2 {
		t.Fatalf("expected 2 parts (checklist + question), got %d", len(parts))
	}
	if parts[0].Kind != "checklist" || len(parts[0].Checklist.Items) != 3 {
		t.Fatalf("unexpected checklist part: %#v", parts[0])
	}
	if parts[1].Kind != "question" || parts[1].Question.Status != "answered" || parts[1].Question.Title != "Confirm" {
		t.Fatalf("unexpected question part: %#v", parts[1])
	}
}

func TestClaudeTaskCreateWithoutIDAndTaskUpdateBySequentialID(t *testing.T) {
	tl := newTimeline()

	create1 := `{"type":"assistant","session_id":"c-1","message":{"content":[{"type":"tool_use","id":"tu-1","name":"TaskCreate","input":{"subject":"Inspect parser","activeForm":"Inspecting parser"}}]}}`
	create2 := `{"type":"assistant","session_id":"c-1","message":{"content":[{"type":"tool_use","id":"tu-2","name":"TaskCreate","input":{"subject":"Run tests"}}]}}`
	update1 := `{"type":"assistant","session_id":"c-1","message":{"content":[{"type":"tool_use","id":"tu-3","name":"TaskUpdate","input":{"taskId":"1","status":"completed"}}]}}`
	update2 := `{"type":"assistant","session_id":"c-1","message":{"content":[{"type":"tool_use","id":"tu-4","name":"TaskUpdate","input":{"taskId":"2","status":"deleted"}}]}}`

	for _, line := range []string{create1, create2, update1, update2} {
		evs := parseClaudeStreamLines("run-c", line)
		if len(evs) != 1 || evs[0].Kind != "checklist" || evs[0].Checklist == nil {
			t.Fatalf("expected checklist event for %s, got %#v", line, evs)
		}
		tl.upsertChecklist(*evs[0].Checklist)
	}

	parts := tl.finish()
	if len(parts) != 1 || parts[0].Kind != "checklist" || len(parts[0].Checklist.Items) != 2 {
		t.Fatalf("unexpected parts: %#v", parts)
	}
	if parts[0].Checklist.Items[0].Status != "completed" || parts[0].Checklist.Items[0].ID != "1" {
		t.Fatalf("expected first task to match taskId 1 and be completed, got %#v", parts[0].Checklist.Items[0])
	}
	if parts[0].Checklist.Items[1].Status != "cancelled" || parts[0].Checklist.Items[1].ID != "2" {
		t.Fatalf("expected second task to match taskId 2 and map deleted->cancelled, got %#v", parts[0].Checklist.Items[1])
	}
}

func TestMCPAskUserBlocksAndResolvesViaAnswerQuestion(t *testing.T) {
	r := NewRunner(nil)
	var mu sync.Mutex
	var events []StreamEvent
	reqReceived := make(chan string, 1)

	BindEmitter(r, func(ev StreamEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		if ev.Kind == "question_request" && ev.Question != nil {
			reqReceived <- ev.Question.QuestionID
		}
	})

	tl := newTimeline()
	r.mu.Lock()
	r.active["run-ask"] = activeRun{chatID: "chat-ask", tl: tl, cancel: func() {}}
	r.mu.Unlock()

	rawArgs := json.RawMessage(`{"title":"Deployment Target","questions":[{"id":"env","prompt":"Where should we deploy?","options":[{"id":"staging","label":"Staging"},{"id":"prod","label":"Production"}]}]}`)
	doneCh := make(chan mcpToolResult, 1)
	go func() {
		res := r.executeMCPTool(context.Background(), "ask_user", rawArgs, mcpCallContext{runID: "run-ask", chatID: "chat-ask"})
		doneCh <- res
	}()

	var qid string
	select {
	case qid = <-reqReceived:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for question_request event")
	}

	if err := r.AnswerQuestion(QuestionAnswerInput{
		QuestionID: qid,
		Answers:    map[string][]string{"env": {"Staging"}},
		CustomText: map[string]string{"env": "Run smoke tests first"},
	}); err != nil {
		t.Fatalf("AnswerQuestion returned error: %v", err)
	}

	var res mcpToolResult
	select {
	case res = <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for ask_user tool result")
	}
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("unexpected MCP result: %#v", res)
	}

	var payload struct {
		Status     string              `json:"status"`
		Answers    map[string][]string `json:"answers"`
		CustomText map[string]string   `json:"customText"`
	}
	if err := json.Unmarshal([]byte(res.Content[0].Text), &payload); err != nil {
		t.Fatalf("unmarshal ask_user payload: %v", err)
	}
	if payload.Status != "answered" || len(payload.Answers["env"]) != 1 || payload.Answers["env"][0] != "Staging" || payload.CustomText["env"] != "Run smoke tests first" {
		t.Fatalf("unexpected resolved payload: %#v", payload)
	}

	// Verify timeline recorded the answered question for chat persistence.
	parts := tl.finish()
	if len(parts) != 1 || parts[0].Kind != "question" || parts[0].Question.Status != "answered" {
		t.Fatalf("expected answered question recorded in run timeline, got %#v", parts)
	}

	// Verify both question_request and question_resolved events were emitted.
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 || events[0].Kind != "question_request" || events[1].Kind != "question_resolved" {
		t.Fatalf("expected request+resolved events, got %#v", events)
	}
}

func TestMCPAskUserUnblocksOnCancelRun(t *testing.T) {
	r := NewRunner(nil)
	reqReceived := make(chan struct{}, 1)
	BindEmitter(r, func(ev StreamEvent) {
		if ev.Kind == "question_request" {
			reqReceived <- struct{}{}
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.mu.Lock()
	r.active["run-cancel"] = activeRun{chatID: "chat-c", cancel: cancel}
	r.mu.Unlock()

	doneCh := make(chan mcpToolResult, 1)
	go func() {
		rawArgs := json.RawMessage(`{"questions":[{"id":"q1","prompt":"Continue?"}]}`)
		doneCh <- r.executeMCPTool(ctx, "ask_user", rawArgs, mcpCallContext{runID: "run-cancel", chatID: "chat-c"})
	}()

	select {
	case <-reqReceived:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for question_request")
	}

	r.CancelRun("run-cancel")

	select {
	case res := <-doneCh:
		if res.IsError {
			t.Fatalf("expected graceful skipped result on cancel, got error: %#v", res)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("ask_user did not unblock on CancelRun")
	}
}

func TestMCPUpdateChecklistStreamsMergesAndPersists(t *testing.T) {
	r := NewRunner(nil)
	var mu sync.Mutex
	var events []StreamEvent
	BindEmitter(r, func(ev StreamEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})

	tl := newTimeline()
	checkpoints := 0
	r.mu.Lock()
	r.active["run-cl"] = activeRun{
		chatID:     "chat-cl",
		tl:         tl,
		cancel:     func() {},
		checkpoint: func(force bool) { checkpoints++ },
	}
	r.mu.Unlock()

	callCtx := mcpCallContext{runID: "run-cl", chatID: "chat-cl"}
	res1 := r.executeMCPTool(context.Background(), "update_checklist", json.RawMessage(`{
		"items": [
			{"id":"s1","text":"Inspect parser","active_form":"Inspecting parser","status":"in_progress"},
			{"id":"s2","text":"Run tests","status":"pending"}
		]
	}`), callCtx)
	if res1.IsError || len(res1.Content) == 0 {
		t.Fatalf("unexpected initial update_checklist result: %#v", res1)
	}

	res2 := r.executeMCPTool(context.Background(), "update_checklist", json.RawMessage(`{
		"merge": true,
		"items": [
			{"id":"s1","text":"Inspect parser","status":"completed"},
			{"id":"s2","text":"Run tests","status":"completed"}
		]
	}`), callCtx)
	if res2.IsError || len(res2.Content) == 0 {
		t.Fatalf("unexpected merge update_checklist result: %#v", res2)
	}

	var payload struct {
		Done  int             `json:"done"`
		Total int             `json:"total"`
		Items []ChecklistItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(res2.Content[0].Text), &payload); err != nil {
		t.Fatalf("unmarshal update_checklist payload: %v", err)
	}
	if payload.Done != 2 || payload.Total != 2 || len(payload.Items) != 2 {
		t.Fatalf("expected 2/2 completed items, got %#v", payload)
	}
	if checkpoints != 2 {
		t.Fatalf("expected 2 forced checkpoints, got %d", checkpoints)
	}

	parts := tl.finish()
	if len(parts) != 1 || parts[0].Kind != "checklist" || len(parts[0].Checklist.Items) != 2 || parts[0].Checklist.Items[1].Status != "completed" {
		t.Fatalf("unexpected persisted checklist parts: %#v", parts)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 || events[0].Kind != "checklist" || events[1].Kind != "checklist" || events[1].PartID != "checklist" {
		t.Fatalf("expected 2 checklist stream events, got %#v", events)
	}
}

func TestGeminiLazyMCPCallSuppressionForRichSteelTools(t *testing.T) {
	richChecklist := `{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":4,"state":"RUNNING","step_type":"tool","tool_name":"call_mcp_tool","tool_info":{"name":"call_mcp_tool","parameters":{"ServerName":"steel","ToolName":"update_checklist","Arguments":{"items":[]}}}}}`
	if ev, ok := parseStreamLine("run-1", richChecklist); ok {
		t.Fatalf("expected steel:update_checklist call_mcp_tool to be suppressed, got %#v", ev)
	}

	richAsk := `{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":5,"state":"RUNNING","step_type":"tool","tool_name":"call_mcp_tool","tool_info":{"name":"call_mcp_tool","parameters":{"ServerName":"steel","ToolName":"ask_user","Arguments":{"questions":[]}}}}}`
	if ev, ok := parseStreamLine("run-1", richAsk); ok {
		t.Fatalf("expected steel:ask_user call_mcp_tool to be suppressed, got %#v", ev)
	}

	normalMCP := `{"event":"step_update","step_update":{"conversation_id":"conv-1","step_index":6,"state":"RUNNING","step_type":"tool","tool_name":"call_mcp_tool","tool_info":{"name":"call_mcp_tool","parameters":{"ServerName":"steel","ToolName":"list_tickets","Arguments":{}}}}}`
	if ev, ok := parseStreamLine("run-1", normalMCP); !ok || ev.Kind != "tool_start" {
		t.Fatalf("expected non-rich steel MCP tool call to remain visible, got ok=%v ev=%#v", ok, ev)
	}
}
