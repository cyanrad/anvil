package agent

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// ToolCall is one tool invocation shown as a card inside an assistant message.
type ToolCall struct {
	StepIndex       int     `json:"stepIndex"`
	Name            string  `json:"name"`
	Summary         string  `json:"summary"`
	Output          string  `json:"output"`
	Status          string  `json:"status"` // "running" | "done"
	DurationSeconds float64 `json:"durationSeconds,omitempty"`
}

// ChecklistItem is one working step or todo bullet emitted by a CLI agent.
type ChecklistItem struct {
	ID         string `json:"id,omitempty"`
	Text       string `json:"text"`
	ActiveForm string `json:"activeForm,omitempty"`
	Status     string `json:"status"` // "pending" | "in_progress" | "completed" | "cancelled"
}

// ChecklistBlock holds the agent's live working checklist for an assistant turn.
type ChecklistBlock struct {
	Title string          `json:"title,omitempty"`
	Items []ChecklistItem `json:"items"`
	Merge bool            `json:"merge,omitempty"`
}

// QuestionOption is one selectable choice in an interactive agent question.
type QuestionOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// QuestionItem is a single prompt inside an interactive agent question card.
type QuestionItem struct {
	ID            string           `json:"id"`
	Prompt        string           `json:"prompt"`
	Options       []QuestionOption `json:"options,omitempty"`
	AllowMultiple bool             `json:"allowMultiple,omitempty"`
}

// QuestionBlock represents an interactive or CLI-emitted user question card.
type QuestionBlock struct {
	QuestionID string              `json:"questionId"`
	Title      string              `json:"title,omitempty"`
	Questions  []QuestionItem      `json:"questions"`
	Status     string              `json:"status"` // "pending" | "answered" | "skipped"
	Answers    map[string][]string `json:"answers,omitempty"`
	CustomText map[string]string   `json:"customText,omitempty"`
	Note       string              `json:"note,omitempty"`
}

// MessagePart is one block of an assistant message in the order it arrived from the agent.
type MessagePart struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"` // "text" | "thinking" | "tool" | "checklist" | "question"
	Text      string          `json:"text,omitempty"`
	Tool      *ToolCall       `json:"tool,omitempty"`
	Checklist *ChecklistBlock `json:"checklist,omitempty"`
	Question  *QuestionBlock  `json:"question,omitempty"`
}

// timeline interleaves streamed text, thinking, tool calls, checklists, and questions into ordered message parts.
// A new text or thinking part starts whenever the agent opens a new content block, switches
// between text and thinking, moves to another step, or runs a tool in between.
type timeline struct {
	mu    sync.Mutex
	parts []MessagePart
	// open is the index of the text/thinking part still receiving deltas, or -1.
	open     int
	openStep int
	openText strings.Builder
	nextID   int
}

func newTimeline() *timeline {
	return &timeline{open: -1}
}

// breakBlock closes the current text/thinking part so the next delta starts a new one.
func (t *timeline) breakBlock() {
	t.mu.Lock()
	t.open = -1
	t.mu.Unlock()
}

// appendDelta adds a text or thinking delta and returns the ID of the part that received it.
func (t *timeline) appendDelta(kind string, stepIndex int, delta string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.open >= 0 && (t.parts[t.open].Kind != kind || t.openStep != stepIndex) {
		t.open = -1
	}
	if t.open < 0 {
		t.nextID++
		t.parts = append(t.parts, MessagePart{ID: fmt.Sprintf("p%d", t.nextID), Kind: kind})
		t.open = len(t.parts) - 1
		t.openStep = stepIndex
		t.openText.Reset()
	}
	// String exposes the current prefix without copying it. Later writes only
	// append, so checkpoint strings stay valid even after the next block starts.
	t.openText.WriteString(delta)
	t.parts[t.open].Text = t.openText.String()
	return t.parts[t.open].ID
}

// hasTool reports whether a tool part with the given step index already exists in the timeline.
func (t *timeline) hasTool(stepIndex int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.parts {
		if t.parts[i].Kind == "tool" && t.parts[i].Tool != nil && t.parts[i].Tool.StepIndex == stepIndex {
			return true
		}
	}
	return false
}

// upsertTool records a tool start or completion, keeping the tool at the position it first appeared.
func (t *timeline) upsertTool(call ToolCall) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.open = -1
	for i := range t.parts {
		existing := t.parts[i].Tool
		if t.parts[i].Kind != "tool" || existing == nil || existing.StepIndex != call.StepIndex {
			continue
		}
		if call.Name == "" {
			call.Name = existing.Name
		}
		if call.Summary == "" {
			call.Summary = existing.Summary
		}
		t.parts[i].Tool = &call
		return
	}
	t.parts = append(t.parts, MessagePart{ID: toolPartID(call.StepIndex), Kind: "tool", Tool: &call})
}

// upsertChecklist updates the live working checklist for this message in place, merging items when requested.
func (t *timeline) upsertChecklist(block ChecklistBlock) ChecklistBlock {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.open = -1

	for i := range t.parts {
		if t.parts[i].Kind != "checklist" || t.parts[i].Checklist == nil {
			continue
		}
		merged := mergeChecklistBlocks(*t.parts[i].Checklist, block)
		cp := merged
		t.parts[i].Checklist = &cp
		return cp
	}

	cp := cloneChecklistBlock(block)
	cp.Merge = false
	t.parts = append(t.parts, MessagePart{
		ID:        "checklist",
		Kind:      "checklist",
		Checklist: &cp,
	})
	return cp
}

// upsertQuestion records or updates a user question card by its QuestionID.
func (t *timeline) upsertQuestion(block QuestionBlock) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.open = -1

	partID := questionPartID(block.QuestionID)
	for i := range t.parts {
		if t.parts[i].Kind == "question" && t.parts[i].Question != nil && t.parts[i].Question.QuestionID == block.QuestionID {
			cp := cloneQuestionBlock(block)
			if len(cp.Questions) == 0 {
				cp.Questions = t.parts[i].Question.Questions
			}
			if cp.Title == "" {
				cp.Title = t.parts[i].Question.Title
			}
			t.parts[i].Question = &cp
			return
		}
	}
	cp := cloneQuestionBlock(block)
	t.parts = append(t.parts, MessagePart{
		ID:       partID,
		Kind:     "question",
		Question: &cp,
	})
}

// ensureText appends the final response as a text part when nothing was streamed as text.
func (t *timeline) ensureText(final string) {
	if strings.TrimSpace(final) == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, p := range t.parts {
		if p.Kind == "text" && strings.TrimSpace(p.Text) != "" {
			return
		}
	}
	t.nextID++
	t.parts = append(t.parts, MessagePart{ID: fmt.Sprintf("p%d", t.nextID), Kind: "text", Text: final})
	t.open = -1
}

// finish marks tools that never reported completion as done (and pending questions as skipped on terminal exit)
// so a stopped or failed run does not leave perpetually spinning indicators, then returns the non-empty parts.
func (t *timeline) finish() []MessagePart {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]MessagePart, 0, len(t.parts))
	for _, p := range t.parts {
		switch p.Kind {
		case "tool":
			if p.Tool != nil && p.Tool.Status != "done" {
				done := *p.Tool
				done.Status = "done"
				p.Tool = &done
			}
		case "checklist":
			if p.Checklist == nil || len(p.Checklist.Items) == 0 {
				continue
			}
			cp := cloneChecklistBlock(*p.Checklist)
			p.Checklist = &cp
		case "question":
			if p.Question == nil || len(p.Question.Questions) == 0 {
				continue
			}
			cp := cloneQuestionBlock(*p.Question)
			p.Question = &cp
		default:
			if strings.TrimSpace(p.Text) == "" {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// snapshot returns a copy of current parts without forcing running tools to done (used for mid-run checkpoints).
func (t *timeline) snapshot() []MessagePart {
	return t.finish()
}

// toolPartID gives tool parts a stable ID derived from their step index so the UI can upsert them.
func toolPartID(stepIndex int) string {
	return fmt.Sprintf("tool-%d", stepIndex)
}

func questionPartID(questionID string) string {
	return "question-" + questionID
}

func cloneChecklistBlock(b ChecklistBlock) ChecklistBlock {
	cp := ChecklistBlock{
		Title: b.Title,
		Merge: b.Merge,
		Items: make([]ChecklistItem, len(b.Items)),
	}
	copy(cp.Items, b.Items)
	return cp
}

func mergeChecklistBlocks(existing, incoming ChecklistBlock) ChecklistBlock {
	title := incoming.Title
	if title == "" {
		title = existing.Title
	}
	if !incoming.Merge {
		cp := cloneChecklistBlock(incoming)
		cp.Title = title
		cp.Merge = false
		return cp
	}
	items := make([]ChecklistItem, len(existing.Items))
	copy(items, existing.Items)
	for _, item := range incoming.Items {
		matched := false
		for i := range items {
			if (item.ID != "" && items[i].ID == item.ID) ||
				(item.ID == "" && item.Text != "" && strings.EqualFold(items[i].Text, item.Text)) {
				if item.Text != "" {
					items[i].Text = item.Text
				}
				if item.ActiveForm != "" {
					items[i].ActiveForm = item.ActiveForm
				}
				if item.Status != "" {
					items[i].Status = item.Status
				}
				matched = true
				break
			}
		}
		if !matched && item.ID != "" {
			if idx, err := strconv.Atoi(item.ID); err == nil && idx >= 1 && idx <= len(items) && items[idx-1].ID == "" {
				items[idx-1].ID = item.ID
				if item.Text != "" {
					items[idx-1].Text = item.Text
				}
				if item.ActiveForm != "" {
					items[idx-1].ActiveForm = item.ActiveForm
				}
				if item.Status != "" {
					items[idx-1].Status = item.Status
				}
				matched = true
			}
		}
		if !matched && strings.TrimSpace(item.Text) != "" {
			items = append(items, item)
		}
	}
	return ChecklistBlock{
		Title: title,
		Items: items,
		Merge: false,
	}
}

func cloneQuestionBlock(b QuestionBlock) QuestionBlock {
	cp := QuestionBlock{
		QuestionID: b.QuestionID,
		Title:      b.Title,
		Status:     b.Status,
		Note:       b.Note,
		Questions:  make([]QuestionItem, len(b.Questions)),
	}
	for i, q := range b.Questions {
		qCopy := q
		if len(q.Options) > 0 {
			qCopy.Options = make([]QuestionOption, len(q.Options))
			copy(qCopy.Options, q.Options)
		}
		cp.Questions[i] = qCopy
	}
	if len(b.Answers) > 0 {
		cp.Answers = make(map[string][]string, len(b.Answers))
		for k, v := range b.Answers {
			vals := make([]string, len(v))
			copy(vals, v)
			cp.Answers[k] = vals
		}
	}
	if len(b.CustomText) > 0 {
		cp.CustomText = make(map[string]string, len(b.CustomText))
		for k, v := range b.CustomText {
			cp.CustomText[k] = v
		}
	}
	return cp
}
