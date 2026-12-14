package store

import (
	"errors"
	"testing"
)

func TestBranchChatCopiesOnlySelectedPrefix(t *testing.T) {
	st := openTestStore(t)
	proj, err := st.CreateProject(CreateProjectInput{Name: "Branching", Folder: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := st.CreateChat(proj.ID, "123456789012345678901234🔥", "claude", "opus", "high")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := st.SetChatWorkDir(chat.ID, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetChatPinned(chat.ID, true); err != nil {
		t.Fatal(err)
	}
	msgs := []ChatMessageRecord{
		{Role: "user", Text: "Start", AttachmentsJSON: `[{"fileName":"image.png"}]`},
		{Role: "assistant", Text: "Reply", ProviderID: "claude", ModelName: "Opus", Effort: "high",
			PartsJSON: `[{"kind":"text","text":"Reply"}]`, DurationSeconds: 1.5},
		{Role: "user", Text: "Later"},
	}
	for i, msg := range msgs {
		msg.ChatID = chat.ID
		msg.CreatedAt = "2026-01-01T00:00:00Z" // force rowid tie-breaking
		msgs[i], err = st.AppendChatMessage(msg)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := st.UpdateChatSession(chat.ID, "native", "claude", "opus", "high"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertChatProviderSession(chat.ID, "claude", "native", msgs[1].ID); err != nil {
		t.Fatal(err)
	}
	if err := SaveClaudePoint(st, msgs[1].ID, "native", "reply-uuid", dir); err != nil {
		t.Fatal(err)
	}
	if err := st.ReplaceChatQueuedMessages(chat.ID, []QueuedMessageRecord{{ID: "q", Text: "queued"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreatePendingApproval(PendingApproval{ChatID: chat.ID, TicketID: "t", Action: "delete"}); err != nil {
		t.Fatal(err)
	}

	branch, err := st.BranchChat(chat.ID, msgs[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if branch.ID == chat.ID || branch.Title != "(Copy) "+chat.Title || branch.ProjectID != proj.ID ||
		branch.WorkDir != dir || branch.ModelID != "opus" || branch.ProviderID != "claude" ||
		branch.Effort != "high" || branch.Pinned || branch.ConversationID != "" {
		t.Fatalf("unexpected branch: %+v", branch)
	}
	if changed, _, err := st.SetAutoChatTitle(branch.ID, "new"); changed || err != nil {
		t.Fatalf("copy title was not locked: %v, %v", changed, err)
	}
	copy, err := st.GetChat(branch.ID)
	if err != nil || len(copy.Messages) != 2 || len(copy.PendingApprovals) != 0 || len(copy.QueuedMessages) != 0 {
		t.Fatalf("unexpected copy: %+v, %v", copy, err)
	}
	for i, m := range copy.Messages {
		if m.ID == msgs[i].ID || m.ChatID != branch.ID {
			t.Fatalf("shared message identity: %+v", m)
		}
		m.ID, m.ChatID = msgs[i].ID, chat.ID
		if m != msgs[i] {
			t.Fatalf("message content changed: %+v != %+v", m, msgs[i])
		}
	}
	if _, found, err := st.GetChatProviderSession(branch.ID, "claude"); found || err != nil {
		t.Fatalf("branch inherited session: %v, %v", found, err)
	}
	if session, point := ClaudeForkPoint(st, branch.ID, dir); session != "native" || point != "reply-uuid" {
		t.Fatalf("wrong fork point: %q %q", session, point)
	}
	if session, _ := ClaudeForkPoint(st, branch.ID, proj.Folder); session != "" {
		t.Fatal("native fork must not cross worktrees")
	}
	if _, err := st.AppendChatMessage(ChatMessageRecord{ChatID: branch.ID, Role: "user", Text: "Alternative"}); err != nil {
		t.Fatal(err)
	}
	if session, _ := ClaudeForkPoint(st, branch.ID, dir); session != "" {
		t.Fatal("native fork must not repeat after the first turn")
	}
	if _, err := st.BranchChat(chat.ID, copy.Messages[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("accepted foreign message: %v", err)
	}
	groups, err := st.ListGlobalChatHistory(10)
	if err != nil || len(groups) != 1 || groups[0].TotalChats != 2 {
		t.Fatalf("invalid branch left an empty chat: %+v, %v", groups, err)
	}
	source, err := st.GetChat(chat.ID)
	if err != nil || len(source.Messages) != 3 || source.Messages[2] != msgs[2] ||
		len(source.QueuedMessages) != 1 || len(source.PendingApprovals) != 1 || source.Chat.ConversationID != "native" {
		t.Fatalf("source was modified: %+v, %v", source, err)
	}
	if err := st.DeleteChat(chat.ID); err != nil {
		t.Fatal(err)
	}
	if saved, err := st.GetChat(branch.ID); err != nil || len(saved.Messages) != 3 {
		t.Fatalf("branch did not survive deleting original: %+v, %v", saved, err)
	}
}
