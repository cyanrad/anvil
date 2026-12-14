package store

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestChatTitleVisibleLimit(t *testing.T) {
	const full = "123456789012345678901234🚀"
	for _, raw := range []string{full, full + "more", full + "…", full + "..."} {
		if got := ClampChatTitle(raw); got != full {
			t.Errorf("ClampChatTitle(%q) = %q, want %q", raw, got, full)
		}
	}
}

func TestGlobalChatHistoryOrderingAndLimit(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.db.Close()

	dirA := t.TempDir()
	dirB := t.TempDir()
	projA, err := st.CreateProject(CreateProjectInput{Name: "Alpha", Folder: dirA})
	if err != nil {
		t.Fatalf("CreateProject A: %v", err)
	}
	projB, err := st.CreateProject(CreateProjectInput{Name: "Beta", Folder: dirB})
	if err != nil {
		t.Fatalf("CreateProject B: %v", err)
	}

	// Create 6 chats in Alpha so we verify only the 5 most recent are returned.
	for i := 1; i <= 6; i++ {
		c, err := st.CreateChat(projA.ID, fmt.Sprintf("Alpha chat %d", i), "gemini", "neon", "high")
		if err != nil {
			t.Fatalf("CreateChat %d: %v", i, err)
		}
		if i == 6 {
			if err := st.UpdateChatSession(c.ID, "conv-alpha-6", "gemini", "neon", "high"); err != nil {
				t.Fatalf("UpdateChatSession: %v", err)
			}
			if _, err := st.AppendChatMessage(ChatMessageRecord{ChatID: c.ID, Role: "user", Text: "hello"}); err != nil {
				t.Fatalf("AppendChatMessage user: %v", err)
			}
			if _, err := st.AppendChatMessage(ChatMessageRecord{ChatID: c.ID, Role: "assistant", Text: "hi"}); err != nil {
				t.Fatalf("AppendChatMessage assistant: %v", err)
			}
		}
		time.Sleep(2 * time.Millisecond)
	}

	// Create 1 newer chat in Beta so Beta becomes the most recently worked-on project.
	time.Sleep(2 * time.Millisecond)
	betaChat, err := st.CreateChat(projB.ID, "Beta latest chat", "gemini", "carbon", "low")
	if err != nil {
		t.Fatalf("CreateChat Beta: %v", err)
	}

	groups, err := st.ListGlobalChatHistory(5)
	if err != nil {
		t.Fatalf("ListGlobalChatHistory: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("got %d groups, want 2", len(groups))
	}
	if groups[0].ProjectName != "Beta" || len(groups[0].Chats) != 1 || groups[0].Chats[0].ID != betaChat.ID {
		t.Fatalf("expected Beta first with 1 chat, got %+v", groups[0])
	}
	if groups[0].TotalChats != 1 || groups[0].UnpinnedCount != 1 {
		t.Fatalf("expected Beta total=1 unpinned=1, got %+v", groups[0])
	}
	if groups[1].ProjectName != "Alpha" || len(groups[1].Chats) != 5 {
		t.Fatalf("expected Alpha second with 5 chats, got %+v", groups[1])
	}
	if groups[1].TotalChats != 6 || groups[1].UnpinnedCount != 6 {
		t.Fatalf("expected Alpha total=6 unpinned=6, got %+v", groups[1])
	}
	if groups[1].Chats[0].Title != "Alpha chat 6" || groups[1].Chats[4].Title != "Alpha chat 2" {
		t.Fatalf("expected Alpha chats 6..2, got first=%q last=%q", groups[1].Chats[0].Title, groups[1].Chats[4].Title)
	}

	// ListProjectChats should return all 6 Alpha chats ordered newest first.
	allProjectChats, err := st.ListProjectChats(projA.ID)
	if err != nil {
		t.Fatalf("ListProjectChats: %v", err)
	}
	if len(allProjectChats) != 6 || allProjectChats[0].Title != "Alpha chat 6" || allProjectChats[5].Title != "Alpha chat 1" {
		t.Fatalf("unexpected ListProjectChats result: %+v", allProjectChats)
	}

	detail, err := st.GetChat(groups[1].Chats[0].ID)
	if err != nil {
		t.Fatalf("GetChat: %v", err)
	}
	if detail.Chat.ConversationID != "conv-alpha-6" || len(detail.Messages) != 2 {
		t.Fatalf("unexpected GetChat detail: %+v", detail)
	}

	// Pin the oldest Alpha chat ("Alpha chat 1") and confirm it sits first without reducing the 5 latest unpinned chats.
	allAlpha, err := st.ListGlobalChatHistory(10)
	if err != nil {
		t.Fatalf("ListGlobalChatHistory(10): %v", err)
	}
	oldestAlphaID := allAlpha[1].Chats[len(allAlpha[1].Chats)-1].ID
	pinnedChat, err := st.SetChatPinned(oldestAlphaID, true)
	if err != nil {
		t.Fatalf("SetChatPinned: %v", err)
	}
	if !pinnedChat.Pinned {
		t.Fatalf("expected chat to be pinned")
	}

	groups, err = st.ListGlobalChatHistory(5)
	if err != nil {
		t.Fatalf("ListGlobalChatHistory after pin: %v", err)
	}
	alphaChats := groups[1].Chats
	if len(alphaChats) != 6 {
		t.Fatalf("expected 1 pinned + 5 unpinned = 6 chats, got %d", len(alphaChats))
	}
	if groups[1].TotalChats != 6 || groups[1].UnpinnedCount != 5 {
		t.Fatalf("expected Alpha total=6 unpinned=5 after pin, got %+v", groups[1])
	}
	if !alphaChats[0].Pinned || alphaChats[0].ID != oldestAlphaID {
		t.Fatalf("expected pinned chat first, got %+v", alphaChats[0])
	}
	if alphaChats[1].Title != "Alpha chat 6" || alphaChats[5].Title != "Alpha chat 2" {
		t.Fatalf("expected 5 unpinned recent chats 6..2 after pinned, got %q..%q", alphaChats[1].Title, alphaChats[5].Title)
	}

	// ListProjectChats should also return pinned chats first followed by all unpinned chats.
	allAfterPin, err := st.ListProjectChats(projA.ID)
	if err != nil {
		t.Fatalf("ListProjectChats after pin: %v", err)
	}
	if len(allAfterPin) != 6 || allAfterPin[0].ID != oldestAlphaID || allAfterPin[1].Title != "Alpha chat 6" {
		t.Fatalf("unexpected ListProjectChats after pin: %+v", allAfterPin)
	}

	// Delete the pinned chat and confirm it disappears cleanly.
	if err := st.DeleteChat(oldestAlphaID); err != nil {
		t.Fatalf("DeleteChat: %v", err)
	}
	groups, err = st.ListGlobalChatHistory(5)
	if err != nil {
		t.Fatalf("ListGlobalChatHistory after delete: %v", err)
	}
	if len(groups[1].Chats) != 5 || groups[1].Chats[0].Title != "Alpha chat 6" {
		t.Fatalf("expected 5 unpinned chats after deleting pinned chat, got %+v", groups[1].Chats)
	}

	// Auto-title works before manual rename, gets clamped to MaxChatTitleRunes, and is blocked after manual rename.
	targetID := groups[1].Chats[0].ID
	ok, clamped, err := st.SetAutoChatTitle(targetID, `"This is a very long AI generated chat title that exceeds twenty eight characters"`)
	if err != nil || !ok {
		t.Fatalf("SetAutoChatTitle failed: ok=%v err=%v", ok, err)
	}
	if len([]rune(clamped)) > MaxChatTitleRunes {
		t.Fatalf("auto title exceeded %d runes: %q (%d)", MaxChatTitleRunes, clamped, len([]rune(clamped)))
	}

	renamed, err := st.RenameChat(targetID, "  Custom short name  ")
	if err != nil {
		t.Fatalf("RenameChat: %v", err)
	}
	if renamed.Title != "Custom short name" {
		t.Fatalf("RenameChat got %q, want %q", renamed.Title, "Custom short name")
	}

	ok, _, err = st.SetAutoChatTitle(targetID, "Should Not Overwrite")
	if err != nil || ok {
		t.Fatalf("expected SetAutoChatTitle to be ignored after manual rename, got ok=%v err=%v", ok, err)
	}
}

func TestChatMessagePartsRoundTripAndMigration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	// Simulate a database created before parts_json existed so Open must migrate it.
	if _, err := st.db.Exec(`ALTER TABLE chat_messages DROP COLUMN parts_json`); err != nil {
		t.Fatalf("drop parts_json: %v", err)
	}
	_ = st.db.Close()

	st, err = Open(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.db.Close()

	proj, err := st.CreateProject(CreateProjectInput{Name: "Parts", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	c, err := st.CreateChat(proj.ID, "parts", "cursor", "auto", "")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}
	parts := `[{"id":"tool-1","kind":"tool","tool":{"stepIndex":1,"name":"shell","summary":"ls","output":"x","status":"done"}}]`
	if _, err := st.AppendChatMessage(ChatMessageRecord{ChatID: c.ID, Role: "assistant", Text: "ok", PartsJSON: parts}); err != nil {
		t.Fatalf("AppendChatMessage with parts: %v", err)
	}
	if _, err := st.AppendChatMessage(ChatMessageRecord{ChatID: c.ID, Role: "user", Text: "next"}); err != nil {
		t.Fatalf("AppendChatMessage without parts: %v", err)
	}

	detail, err := st.GetChat(c.ID)
	if err != nil {
		t.Fatalf("GetChat: %v", err)
	}
	if len(detail.Messages) != 2 || detail.Messages[0].PartsJSON != parts || detail.Messages[1].PartsJSON != "[]" {
		t.Fatalf("unexpected parts round trip: %+v", detail.Messages)
	}
}

func TestUpdateChatMessageCheckpointsInPlace(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.db.Close()

	proj, err := st.CreateProject(CreateProjectInput{Name: "Checkpoint", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	c, err := st.CreateChat(proj.ID, "checkpoint", "cursor", "neon", "medium")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}
	placeholder, err := st.AppendChatMessage(ChatMessageRecord{ChatID: c.ID, Role: "assistant", Error: "Interrupted"})
	if err != nil {
		t.Fatalf("AppendChatMessage: %v", err)
	}
	parts := `[{"id":"p1","kind":"text","text":"partial"}]`
	images := `[{"id":"image-1","url":"/chat-assets/example/render.png"}]`
	if err := st.UpdateChatMessage(ChatMessageRecord{ID: placeholder.ID, AttachmentsJSON: images}); err != nil {
		t.Fatalf("checkpoint image: %v", err)
	}
	if err := st.UpdateChatMessage(ChatMessageRecord{ID: placeholder.ID, Text: "final", PartsJSON: parts, DurationSeconds: 1.5}); err != nil {
		t.Fatalf("UpdateChatMessage: %v", err)
	}
	if err := st.UpdateChatMessage(ChatMessageRecord{ID: "missing"}); err == nil {
		t.Fatalf("expected updating a missing message to fail")
	}

	detail, err := st.GetChat(c.ID)
	if err != nil {
		t.Fatalf("GetChat: %v", err)
	}
	if len(detail.Messages) != 1 {
		t.Fatalf("expected the checkpoint to update in place, got %d messages", len(detail.Messages))
	}
	m := detail.Messages[0]
	if m.Text != "final" || m.PartsJSON != parts || m.AttachmentsJSON != images || m.Error != "" || m.DurationSeconds != 1.5 {
		t.Fatalf("unexpected checkpointed message: %+v", m)
	}
}

func TestChatReferencedTicketsPersistenceAndCascade(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.db.Close()

	proj, err := st.CreateProject(CreateProjectInput{Name: "Refs", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	chat, err := st.CreateChat(proj.ID, "ref chat", "cursor", "neon", "high")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}
	t1, err := st.CreateTicket(CreateTicketInput{
		ProjectID: proj.ID, Title: "First task", Status: StatusTodo, Importance: ImportanceCrucial, Urgency: UrgencyToday,
	})
	if err != nil {
		t.Fatalf("CreateTicket 1: %v", err)
	}
	t2, err := st.CreateTicket(CreateTicketInput{
		ProjectID: proj.ID, Title: "Second task", Status: StatusInProgress, Importance: ImportanceImportant, Urgency: UrgencyASAP,
	})
	if err != nil {
		t.Fatalf("CreateTicket 2: %v", err)
	}

	if err := st.AddChatTicket(chat.ID, t1.ID); err != nil {
		t.Fatalf("AddChatTicket t1: %v", err)
	}
	// Duplicate link should be a no-op and preserve original order.
	if err := st.AddChatTicket(chat.ID, t1.ID); err != nil {
		t.Fatalf("AddChatTicket t1 dup: %v", err)
	}
	if err := st.AddChatTicket(chat.ID, t2.ID); err != nil {
		t.Fatalf("AddChatTicket t2: %v", err)
	}

	detail, err := st.GetChat(chat.ID)
	if err != nil {
		t.Fatalf("GetChat: %v", err)
	}
	if len(detail.ReferencedTickets) != 2 || detail.ReferencedTickets[0].ID != t1.ID || detail.ReferencedTickets[1].ID != t2.ID {
		t.Fatalf("unexpected referenced tickets: %+v", detail.ReferencedTickets)
	}

	// Deleting a ticket automatically cascades out of chat_tickets.
	if err := st.DeleteTicket(t1.ID); err != nil {
		t.Fatalf("DeleteTicket: %v", err)
	}
	refs, err := st.ListChatTickets(chat.ID)
	if err != nil {
		t.Fatalf("ListChatTickets: %v", err)
	}
	if len(refs) != 1 || refs[0].ID != t2.ID {
		t.Fatalf("expected t1 removed after cascade delete, got %+v", refs)
	}

	// Legacy chats without chat_tickets rows still resolve @<Title> mentions from user messages.
	legacyChat, err := st.CreateChat(proj.ID, "legacy ref", "cursor", "neon", "high")
	if err != nil {
		t.Fatalf("CreateChat legacy: %v", err)
	}
	if _, err := st.AppendChatMessage(ChatMessageRecord{
		ChatID: legacyChat.ID,
		Role:   "user",
		Text:   "Please work on @Second task right away",
	}); err != nil {
		t.Fatalf("AppendChatMessage legacy: %v", err)
	}
	legacyRefs, err := st.ListChatTickets(legacyChat.ID)
	if err != nil {
		t.Fatalf("ListChatTickets legacy: %v", err)
	}
	if len(legacyRefs) != 1 || legacyRefs[0].ID != t2.ID {
		t.Fatalf("expected legacy @mention fallback to find t2, got %+v", legacyRefs)
	}
}

func TestChatQueuedMessagesPersistence(t *testing.T) {
	st := openTestStore(t)
	proj, err := st.CreateProject(CreateProjectInput{Name: "QueueProj", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	chat, err := st.CreateChat(proj.ID, "Queue Chat", "claude", "opus", "high")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}

	items := []QueuedMessageRecord{
		{
			ID:         "q-1",
			Text:       "First queued follow-up",
			TicketIDs:  []string{"t-a", "t-b"},
			ProviderID: "claude",
			ModelID:    "opus",
			ModelName:  "Opus",
			Effort:     "high",
		},
		{
			ID:         "q-2",
			Text:       "Second queued follow-up",
			TicketIDs:  []string{},
			ProviderID: "cursor",
			ModelID:    "neon",
			ModelName:  "Neon",
			Effort:     "medium",
		},
	}
	if err := st.ReplaceChatQueuedMessages(chat.ID, items); err != nil {
		t.Fatalf("ReplaceChatQueuedMessages: %v", err)
	}

	// GetChat returns queued messages in exact FIFO order with all fields intact.
	detail, err := st.GetChat(chat.ID)
	if err != nil {
		t.Fatalf("GetChat: %v", err)
	}
	if len(detail.QueuedMessages) != 2 {
		t.Fatalf("expected 2 queued messages, got %d", len(detail.QueuedMessages))
	}
	if detail.QueuedMessages[0].ID != "q-1" || detail.QueuedMessages[0].Text != "First queued follow-up" ||
		len(detail.QueuedMessages[0].TicketIDs) != 2 || detail.QueuedMessages[0].TicketIDs[1] != "t-b" {
		t.Fatalf("unexpected first queued message: %+v", detail.QueuedMessages[0])
	}
	if detail.QueuedMessages[1].ID != "q-2" || detail.QueuedMessages[1].ProviderID != "cursor" || detail.QueuedMessages[1].ModelName != "Neon" {
		t.Fatalf("unexpected second queued message: %+v", detail.QueuedMessages[1])
	}

	// Replacing with a shorter list (e.g. after dequeue) updates cleanly, and empty slice clears.
	if err := st.ReplaceChatQueuedMessages(chat.ID, items[1:]); err != nil {
		t.Fatalf("ReplaceChatQueuedMessages dequeue: %v", err)
	}
	remaining, err := st.ListChatQueuedMessages(chat.ID)
	if err != nil {
		t.Fatalf("ListChatQueuedMessages: %v", err)
	}
	if len(remaining) != 1 || remaining[0].ID != "q-2" {
		t.Fatalf("expected only q-2 remaining, got %+v", remaining)
	}

	if err := st.ReplaceChatQueuedMessages(chat.ID, nil); err != nil {
		t.Fatalf("ReplaceChatQueuedMessages clear: %v", err)
	}
	cleared, err := st.ListChatQueuedMessages(chat.ID)
	if err != nil {
		t.Fatalf("ListChatQueuedMessages after clear: %v", err)
	}
	if len(cleared) != 0 {
		t.Fatalf("expected empty queue after clear, got %+v", cleared)
	}
}

func TestRewindChatMessages(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.db.Close()

	proj, err := st.CreateProject(CreateProjectInput{Name: "Rewind", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	chat, err := st.CreateChat(proj.ID, "Edit prompt test", "claude", "opus", "high")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}
	if err := st.UpdateChatSession(chat.ID, "conv-1", "claude", "opus", "high"); err != nil {
		t.Fatalf("UpdateChatSession: %v", err)
	}

	u1, _ := st.AppendChatMessage(ChatMessageRecord{ChatID: chat.ID, Role: "user", Text: "First prompt"})
	a1, _ := st.AppendChatMessage(ChatMessageRecord{ChatID: chat.ID, Role: "assistant", Text: "First reply"})
	if err := st.UpsertChatProviderSession(chat.ID, "claude", "conv-1", a1.ID); err != nil {
		t.Fatalf("UpsertChatProviderSession: %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	_, _ = st.AppendChatMessage(ChatMessageRecord{ChatID: chat.ID, Role: "user", Text: "Second prompt with typo"})
	_, _ = st.AppendChatMessage(ChatMessageRecord{ChatID: chat.ID, Role: "assistant", Text: "Wrong reply"})

	// Rewind to keep only turn 1 (first 2 messages).
	if err := st.RewindChatMessages(chat.ID, 2); err != nil {
		t.Fatalf("RewindChatMessages(2): %v", err)
	}
	detail, err := st.GetChat(chat.ID)
	if err != nil {
		t.Fatalf("GetChat: %v", err)
	}
	if len(detail.Messages) != 2 || detail.Messages[0].ID != u1.ID || detail.Messages[1].ID != a1.ID {
		t.Fatalf("expected first 2 messages kept, got %+v", detail.Messages)
	}
	if detail.Chat.ConversationID != "" {
		t.Fatalf("expected conversation_id cleared after rewind, got %q", detail.Chat.ConversationID)
	}
	if _, found, err := st.GetChatProviderSession(chat.ID, "claude"); err != nil || found {
		t.Fatalf("expected provider session cleared after rewind, found=%v err=%v", found, err)
	}

	// Rewind to 0 clears all messages.
	if err := st.RewindChatMessages(chat.ID, 0); err != nil {
		t.Fatalf("RewindChatMessages(0): %v", err)
	}
	detail, err = st.GetChat(chat.ID)
	if err != nil {
		t.Fatalf("GetChat after rewind 0: %v", err)
	}
	if len(detail.Messages) != 0 {
		t.Fatalf("expected 0 messages after rewind(0), got %d", len(detail.Messages))
	}
}

func TestSetChatWorkDirResetsProviderSessions(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.db.Close()

	proj, err := st.CreateProject(CreateProjectInput{Name: "WTProj", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	chat, err := st.CreateChat(proj.ID, "Worktree chat", "cursor", "neon", "high")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}
	if err := st.UpdateChatSession(chat.ID, "conv-wt-1", "cursor", "neon", "high"); err != nil {
		t.Fatalf("UpdateChatSession: %v", err)
	}
	if err := st.UpsertChatProviderSession(chat.ID, "cursor", "conv-wt-1", "m1"); err != nil {
		t.Fatalf("UpsertChatProviderSession: %v", err)
	}

	wtDir := filepath.Join(t.TempDir(), "wt-feat")
	updated, err := st.SetChatWorkDir(chat.ID, wtDir)
	if err != nil {
		t.Fatalf("SetChatWorkDir: %v", err)
	}
	if updated.WorkDir != wtDir {
		t.Fatalf("expected WorkDir=%q, got %q", wtDir, updated.WorkDir)
	}
	if updated.ConversationID != "" {
		t.Fatalf("expected conversation_id cleared on workDir change, got %q", updated.ConversationID)
	}
	if _, found, err := st.GetChatProviderSession(chat.ID, "cursor"); err != nil || found {
		t.Fatalf("expected provider session cleared on workDir change, found=%v err=%v", found, err)
	}
}

func TestListAllChatsOrdering(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.db.Close()

	projA, err := st.CreateProject(CreateProjectInput{Name: "Alpha", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject A: %v", err)
	}
	projB, err := st.CreateProject(CreateProjectInput{Name: "Beta", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject B: %v", err)
	}

	var ids []string
	for i := 1; i <= 7; i++ {
		pid := projA.ID
		if i%2 == 0 {
			pid = projB.ID
		}
		c, err := st.CreateChat(pid, fmt.Sprintf("Thread %d", i), "gemini", "neon", "high")
		if err != nil {
			t.Fatalf("CreateChat %d: %v", i, err)
		}
		ids = append(ids, c.ID)
		time.Sleep(2 * time.Millisecond)
	}

	items, err := st.ListAllChats()
	if err != nil {
		t.Fatalf("ListAllChats: %v", err)
	}
	if len(items) != 7 {
		t.Fatalf("got %d items, want 7", len(items))
	}
	// Newest first.
	if items[0].ID != ids[6] || items[6].ID != ids[0] {
		t.Fatalf("unexpected ordering: first=%s last=%s want first=%s last=%s", items[0].ID, items[6].ID, ids[6], ids[0])
	}
	if items[0].ProjectName != "Alpha" || items[1].ProjectName != "Beta" {
		t.Fatalf("unexpected project names: [0]=%q [1]=%q", items[0].ProjectName, items[1].ProjectName)
	}
}

func TestSearchChatContentExcludesToolsAndThinking(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.db.Close()

	projA, err := st.CreateProject(CreateProjectInput{Name: "Alpha", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject A: %v", err)
	}
	projB, err := st.CreateProject(CreateProjectInput{Name: "Beta", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject B: %v", err)
	}

	chatA, err := st.CreateChat(projA.ID, "Auth Refactor", "claude", "opus", "high")
	if err != nil {
		t.Fatalf("CreateChat A: %v", err)
	}
	chatB, err := st.CreateChat(projB.ID, "Legacy Thread", "gemini", "neon", "high")
	if err != nil {
		t.Fatalf("CreateChat B: %v", err)
	}

	// User prompt with searchable keyword.
	userMsg, err := st.AppendChatMessage(ChatMessageRecord{
		ChatID: chatA.ID,
		Role:   "user",
		Text:   "Please migrate the NebulaToken middleware to support OAuth.",
	})
	if err != nil {
		t.Fatalf("AppendChatMessage user: %v", err)
	}
	time.Sleep(2 * time.Millisecond)

	// Assistant message with thinking, tool call, and visible text parts.
	partsJSON := `[
		{"id":"p1","kind":"thinking","text":"SecretThinkingToken should never appear in search"},
		{"id":"tool-0","kind":"tool","tool":{"stepIndex":0,"name":"Read","summary":"SecretToolSummary","output":"SecretToolOutput and NebulaToken in tool"}},
		{"id":"p2","kind":"text","text":"I updated the NebulaToken validator in middleware.go."}
	]`
	assistantMsg, err := st.AppendChatMessage(ChatMessageRecord{
		ChatID:    chatA.ID,
		Role:      "assistant",
		Text:      "I updated the NebulaToken validator in middleware.go.",
		Thinking:  "LegacyThinkingToken must be ignored",
		ToolsJSON: `[{"name":"Shell","output":"LegacyToolToken must be ignored"}]`,
		PartsJSON: partsJSON,
	})
	if err != nil {
		t.Fatalf("AppendChatMessage assistant: %v", err)
	}
	time.Sleep(2 * time.Millisecond)

	// Assistant message that ONLY has thinking & tool parts (no text part).
	onlyToolsJSON := `[
		{"id":"p1","kind":"thinking","text":"OnlyThinkingMatch"},
		{"id":"tool-0","kind":"tool","tool":{"stepIndex":0,"name":"Shell","summary":"OnlyToolMatch","output":"OnlyToolOutputMatch"}}
	]`
	if _, err := st.AppendChatMessage(ChatMessageRecord{
		ChatID:    chatA.ID,
		Role:      "assistant",
		Text:      "",
		PartsJSON: onlyToolsJSON,
	}); err != nil {
		t.Fatalf("AppendChatMessage only tools: %v", err)
	}
	time.Sleep(2 * time.Millisecond)

	// Legacy assistant message (empty parts_json) in project B.
	legacyMsg, err := st.AppendChatMessage(ChatMessageRecord{
		ChatID: chatB.ID,
		Role:   "assistant",
		Text:   "Legacy NebulaToken note in another project.",
	})
	if err != nil {
		t.Fatalf("AppendChatMessage legacy: %v", err)
	}

	// Empty query returns empty list.
	emptyHits, err := st.SearchChatContent("   ", 50)
	if err != nil || len(emptyHits) != 0 {
		t.Fatalf("empty query: got %d hits, err=%v", len(emptyHits), err)
	}

	// Case-insensitive match across projects, newest first.
	hits, err := st.SearchChatContent("nebulatoken", 50)
	if err != nil {
		t.Fatalf("SearchChatContent nebulatoken: %v", err)
	}
	if len(hits) != 3 {
		t.Fatalf("got %d hits, want 3: %+v", len(hits), hits)
	}
	if hits[0].MessageID != legacyMsg.ID || hits[0].ProjectName != "Beta" {
		t.Fatalf("expected legacyMsg first, got %+v", hits[0])
	}
	if hits[1].MessageID != assistantMsg.ID || hits[1].Role != "assistant" {
		t.Fatalf("expected assistantMsg second, got %+v", hits[1])
	}
	if hits[2].MessageID != userMsg.ID || hits[2].Role != "user" {
		t.Fatalf("expected userMsg third, got %+v", hits[2])
	}

	// Thinking tokens and tool calls must NEVER match.
	for _, forbidden := range []string{
		"SecretThinkingToken",
		"SecretToolSummary",
		"SecretToolOutput",
		"LegacyThinkingToken",
		"LegacyToolToken",
		"OnlyThinkingMatch",
		"OnlyToolMatch",
		"OnlyToolOutputMatch",
	} {
		got, err := st.SearchChatContent(forbidden, 50)
		if err != nil {
			t.Fatalf("SearchChatContent(%q): %v", forbidden, err)
		}
		if len(got) != 0 {
			t.Fatalf("SearchChatContent(%q) returned %d hits, want 0: %+v", forbidden, len(got), got)
		}
	}
}
