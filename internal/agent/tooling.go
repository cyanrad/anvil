package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// QuestionAnswerInput carries the user's response from the UI to a waiting ask_user MCP call.
type QuestionAnswerInput struct {
	QuestionID string              `json:"questionId"`
	Answers    map[string][]string `json:"answers"`
	CustomText map[string]string   `json:"customText"`
	Skipped    bool                `json:"skipped"`
}

type pendingQuestion struct {
	runID  string
	chatID string
	block  QuestionBlock
	respCh chan QuestionAnswerInput
}

// requestUserQuestion emits an interactive question card into the chat feed and blocks until
// the user answers, skips, or the caller's context/run is cancelled.
func (r *Runner) requestUserQuestion(ctx context.Context, callCtx mcpCallContext, block QuestionBlock) QuestionBlock {
	if block.QuestionID == "" {
		block.QuestionID = newRunID()
	}
	block.Status = "pending"

	pq := &pendingQuestion{
		runID:  callCtx.runID,
		chatID: callCtx.chatID,
		block:  cloneQuestionBlock(block),
		respCh: make(chan QuestionAnswerInput, 1),
	}

	r.questionsMu.Lock()
	if r.questions == nil {
		r.questions = make(map[string]*pendingQuestion)
	}
	r.questions[block.QuestionID] = pq
	r.questionsMu.Unlock()

	r.recordQuestionOnRun(callCtx.runID, pq.block)
	evBlock := cloneQuestionBlock(pq.block)
	r.send(StreamEvent{
		RunID:    callCtx.runID,
		ChatID:   callCtx.chatID,
		Kind:     "question_request",
		PartID:   questionPartID(block.QuestionID),
		Question: &evBlock,
	})

	defer func() {
		r.questionsMu.Lock()
		delete(r.questions, block.QuestionID)
		r.questionsMu.Unlock()
	}()

	var resolved QuestionBlock
	select {
	case ans := <-pq.respCh:
		resolved = cloneQuestionBlock(pq.block)
		if ans.Skipped {
			resolved.Status = "skipped"
		} else {
			resolved.Status = "answered"
			resolved.Answers = ans.Answers
			resolved.CustomText = ans.CustomText
		}
	case <-ctx.Done():
		resolved = cloneQuestionBlock(pq.block)
		resolved.Status = "skipped"
		resolved.Note = "Cancelled"
	}

	r.recordQuestionOnRun(callCtx.runID, resolved)
	resCopy := cloneQuestionBlock(resolved)
	r.send(StreamEvent{
		RunID:    callCtx.runID,
		ChatID:   callCtx.chatID,
		Kind:     "question_resolved",
		PartID:   questionPartID(block.QuestionID),
		Question: &resCopy,
	})
	return resolved
}

// AnswerQuestion delivers the user's selections or custom text to an active interactive agent question.
func (r *Runner) AnswerQuestion(in QuestionAnswerInput) error {
	qid := strings.TrimSpace(in.QuestionID)
	if qid == "" {
		return errors.New("questionId is required")
	}

	r.questionsMu.Lock()
	pq, ok := r.questions[qid]
	if ok {
		delete(r.questions, qid)
	}
	r.questionsMu.Unlock()

	if !ok {
		return nil
	}

	clean := QuestionAnswerInput{
		QuestionID: qid,
		Skipped:    in.Skipped,
		Answers:    map[string][]string{},
		CustomText: map[string]string{},
	}
	for k, vals := range in.Answers {
		filtered := make([]string, 0, len(vals))
		for _, v := range vals {
			if s := strings.TrimSpace(v); s != "" {
				filtered = append(filtered, s)
			}
		}
		if len(filtered) > 0 {
			clean.Answers[k] = filtered
		}
	}
	for k, v := range in.CustomText {
		if s := strings.TrimSpace(v); s != "" {
			clean.CustomText[k] = s
		}
	}

	select {
	case pq.respCh <- clean:
	default:
	}
	return nil
}

func (r *Runner) cancelQuestionsForRun(runID string) {
	r.questionsMu.Lock()
	var targets []*pendingQuestion
	for id, pq := range r.questions {
		if runID == "" || pq.runID == runID {
			targets = append(targets, pq)
			delete(r.questions, id)
		}
	}
	r.questionsMu.Unlock()

	for _, pq := range targets {
		select {
		case pq.respCh <- QuestionAnswerInput{QuestionID: pq.block.QuestionID, Skipped: true}:
		default:
		}
	}
}

func (r *Runner) recordQuestionOnRun(runID string, block QuestionBlock) {
	if runID == "" {
		return
	}
	r.mu.Lock()
	run, ok := r.active[runID]
	r.mu.Unlock()
	if !ok || run.tl == nil {
		return
	}
	run.tl.upsertQuestion(block)
	if run.checkpoint != nil {
		run.checkpoint(true)
	}
}

// updateRunChecklist upserts the live WORKING ON checklist on the active run's timeline,
// checkpoints it to SQLite, and emits a checklist StreamEvent to the Steel chat UI.
func (r *Runner) updateRunChecklist(callCtx mcpCallContext, block ChecklistBlock) ChecklistBlock {
	merged := cloneChecklistBlock(block)
	merged.Merge = false

	if callCtx.runID != "" {
		r.mu.Lock()
		run, ok := r.active[callCtx.runID]
		r.mu.Unlock()
		if ok && run.tl != nil {
			merged = run.tl.upsertChecklist(block)
			if run.checkpoint != nil {
				run.checkpoint(true)
			}
		}
	}

	evBlock := cloneChecklistBlock(merged)
	r.send(StreamEvent{
		RunID:     callCtx.runID,
		ChatID:    callCtx.chatID,
		Kind:      "checklist",
		PartID:    "checklist",
		Checklist: &evBlock,
	})
	return merged
}

// --- Provider Stream Tooling Parsers (Checklists & Native Questions) ---

func normalizeChecklistStatus(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	low = strings.TrimPrefix(low, "todo_status_")
	switch low {
	case "completed", "complete", "done", "finished", "success":
		return "completed"
	case "in_progress", "in-progress", "inprogress", "active", "running", "working":
		return "in_progress"
	case "cancelled", "canceled", "skipped", "failed", "aborted", "deleted":
		return "cancelled"
	default:
		return "pending"
	}
}

func isChecklistToolName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	switch low {
	case "update_steps", "todowrite", "todo_write", "write_todos", "updatetodos", "updatetodostoolcall", "update_plan", "taskcreate", "taskupdate", "manage_task":
		return true
	}
	return false
}

func isNativeQuestionToolName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	switch low {
	case "askquestion", "askquestiontoolcall", "askuserquestion", "ask_user_question", "ask_question":
		return true
	}
	return false
}

func isSteelAskUserToolName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return low == "ask_user" ||
		strings.HasSuffix(low, ":ask_user") ||
		strings.HasSuffix(low, "__ask_user")
}

func isSteelChecklistToolName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return low == "update_checklist" ||
		strings.HasSuffix(low, ":update_checklist") ||
		strings.HasSuffix(low, "__update_checklist")
}

// isSteelRichMCPCall reports whether a streamed tool call invokes a Steel MCP tool that already
// emits its own dedicated rich UI card (ask_user or update_checklist), including Gemini's lazy
// call_mcp_tool wrapper.
func isSteelRichMCPCall(toolName string, params map[string]any) bool {
	if isSteelAskUserToolName(toolName) || isSteelChecklistToolName(toolName) {
		return true
	}
	if !strings.EqualFold(strings.TrimSpace(toolName), "call_mcp_tool") || params == nil {
		return false
	}
	server := firstNonEmptyString(params, "ServerName", "serverName", "server_name", "server")
	target := firstNonEmptyString(params, "ToolName", "toolName", "tool_name", "tool")
	if !strings.EqualFold(server, mcpServerName) {
		return false
	}
	return isSteelAskUserToolName(target) || isSteelChecklistToolName(target)
}

// extractChecklistFromParams converts Gemini update_steps, Cursor updateTodos, or Claude TodoWrite/TaskCreate/TaskUpdate params into a ChecklistBlock.
func extractChecklistFromParams(toolName string, params map[string]any, result map[string]any) (ChecklistBlock, bool) {
	low := strings.ToLower(strings.TrimSpace(toolName))

	// Claude TaskCreate / TaskUpdate incrementally manage individual checklist entries.
	if low == "taskcreate" {
		subject := firstNonEmptyString(params, "subject", "title", "content", "description")
		if subject == "" {
			return ChecklistBlock{}, false
		}
		return ChecklistBlock{
			Items: []ChecklistItem{{
				ID:         firstNonEmptyString(params, "id", "taskId"),
				Text:       subject,
				ActiveForm: firstNonEmptyString(params, "activeForm"),
				Status:     normalizeChecklistStatus(firstNonEmptyString(params, "status")),
			}},
			Merge: true,
		}, true
	}
	if low == "taskupdate" {
		id := firstNonEmptyString(params, "taskId", "id")
		subject := firstNonEmptyString(params, "subject", "title", "content")
		status := firstNonEmptyString(params, "status")
		if id == "" && subject == "" {
			return ChecklistBlock{}, false
		}
		return ChecklistBlock{
			Items: []ChecklistItem{{
				ID:         id,
				Text:       subject,
				ActiveForm: firstNonEmptyString(params, "activeForm"),
				Status:     normalizeChecklistStatus(status),
			}},
			Merge: true,
		}, true
	}

	// Prefer authoritative merged result.success.todos (Cursor updateTodosToolCall completion) when present.
	if result != nil {
		if succ, ok := result["success"].(map[string]any); ok {
			if rawList, ok := succ["todos"].([]any); ok && len(rawList) > 0 {
				if items := parseChecklistItems(rawList); len(items) > 0 {
					return ChecklistBlock{Items: items, Merge: false}, true
				}
			}
		}
	}

	if params == nil {
		return ChecklistBlock{}, false
	}

	for _, key := range []string{"steps", "todos", "tasks", "items"} {
		if rawList, ok := params[key].([]any); ok {
			items := parseChecklistItems(rawList)
			if len(items) == 0 {
				continue
			}
			merge, _ := params["merge"].(bool)
			title := firstNonEmptyString(params, "title", "heading")
			return ChecklistBlock{
				Title: title,
				Items: items,
				Merge: merge,
			}, true
		}
	}
	return ChecklistBlock{}, false
}

func parseChecklistItems(rawList []any) []ChecklistItem {
	items := make([]ChecklistItem, 0, len(rawList))
	for _, entry := range rawList {
		switch v := entry.(type) {
		case string:
			if text := strings.TrimSpace(v); text != "" {
				items = append(items, ChecklistItem{Text: text, Status: "pending"})
			}
		case map[string]any:
			text := firstNonEmptyString(v, "title", "content", "text", "subject", "description", "step")
			if text == "" {
				continue
			}
			items = append(items, ChecklistItem{
				ID:         firstNonEmptyString(v, "id", "taskId"),
				Text:       text,
				ActiveForm: firstNonEmptyString(v, "activeForm", "active_form"),
				Status:     normalizeChecklistStatus(firstNonEmptyString(v, "status", "state")),
			})
		}
	}
	return items
}

// extractQuestionFromParams parses Cursor askQuestionToolCall, Claude AskUserQuestion, or Gemini ask_question arguments.
func extractQuestionFromParams(callID string, params map[string]any, result map[string]any, completed bool) (QuestionBlock, bool) {
	if params == nil {
		return QuestionBlock{}, false
	}

	block := QuestionBlock{
		QuestionID: strings.TrimSpace(callID),
		Title:      firstNonEmptyString(params, "title", "header"),
		Status:     "pending",
	}
	if block.QuestionID == "" {
		block.QuestionID = newRunID()
	}

	if rawQs, ok := params["questions"].([]any); ok {
		for i, rawQ := range rawQs {
			qm, ok := rawQ.(map[string]any)
			if !ok {
				continue
			}
			prompt := firstNonEmptyString(qm, "prompt", "question", "text")
			if prompt == "" {
				continue
			}
			qid := firstNonEmptyString(qm, "id")
			if qid == "" {
				qid = fmt.Sprintf("q%d", i+1)
			}
			allowMulti := boolField(qm, "allow_multiple", "allowMultiple", "multiSelect", "multi_select")
			opts := parseQuestionOptions(qm["options"])
			block.Questions = append(block.Questions, QuestionItem{
				ID:            qid,
				Prompt:        prompt,
				Options:       opts,
				AllowMultiple: allowMulti,
			})
		}
	} else if singlePrompt := firstNonEmptyString(params, "prompt", "question", "message"); singlePrompt != "" {
		block.Questions = []QuestionItem{{
			ID:            "q1",
			Prompt:        singlePrompt,
			Options:       parseQuestionOptions(params["options"]),
			AllowMultiple: boolField(params, "allow_multiple", "allowMultiple", "multiSelect"),
		}}
	}

	if len(block.Questions) == 0 {
		return QuestionBlock{}, false
	}

	if completed {
		block.Status = "skipped"
		if result != nil {
			if rej, ok := result["rejected"].(map[string]any); ok {
				if reason := firstNonEmptyString(rej, "reason"); reason != "" {
					block.Note = reason
				}
			} else if succ, ok := result["success"].(map[string]any); ok {
				block.Status = "answered"
				if ansMap, ok := succ["answers"].(map[string]any); ok {
					block.Answers = map[string][]string{}
					for k, v := range ansMap {
						switch tv := v.(type) {
						case string:
							if strings.TrimSpace(tv) != "" {
								block.Answers[k] = []string{strings.TrimSpace(tv)}
							}
						case []any:
							for _, item := range tv {
								if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
									block.Answers[k] = append(block.Answers[k], strings.TrimSpace(s))
								}
							}
						}
					}
				}
			}
		}
		if block.Status == "skipped" && block.Note == "" {
			block.Note = "Skipped in non-interactive CLI mode"
		}
	}

	return block, true
}

func parseQuestionOptions(raw any) []QuestionOption {
	list, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]QuestionOption, 0, len(list))
	for i, item := range list {
		switch v := item.(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				out = append(out, QuestionOption{ID: fmt.Sprintf("opt-%d", i+1), Label: s})
			}
		case map[string]any:
			label := firstNonEmptyString(v, "label", "title", "text", "value")
			if label == "" {
				continue
			}
			id := firstNonEmptyString(v, "id", "value")
			if id == "" {
				id = fmt.Sprintf("opt-%d", i+1)
			}
			out = append(out, QuestionOption{ID: id, Label: label})
		}
	}
	return out
}

func firstNonEmptyString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func boolField(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if b, ok := v.(bool); ok {
				return b
			}
		}
	}
	return false
}
