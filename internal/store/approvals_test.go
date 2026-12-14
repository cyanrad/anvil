package store

import (
	"path/filepath"
	"testing"
)

func TestPendingApprovalsPersistAndDelete(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	proj, err := st.CreateProject(CreateProjectInput{Name: "P", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	chat, err := st.CreateChat(proj.ID, "Test chat", "gemini", "neon", "high")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}

	created, err := st.CreatePendingApproval(PendingApproval{
		ChatID:       chat.ID,
		Action:       "move",
		TicketID:     "t-1",
		TicketTitle:  "Finish task",
		TargetStatus: "done",
	})
	if err != nil {
		t.Fatalf("CreatePendingApproval: %v", err)
	}

	// Duplicate identical request replaces instead of stacking.
	replaced, err := st.CreatePendingApproval(PendingApproval{
		ChatID:       chat.ID,
		Action:       "move",
		TicketID:     "t-1",
		TicketTitle:  "Finish task",
		TargetStatus: "done",
	})
	if err != nil {
		t.Fatalf("CreatePendingApproval duplicate: %v", err)
	}
	if replaced.ID == created.ID {
		t.Fatalf("expected new ID when deduplicating pending approval")
	}

	detail, err := st.GetChat(chat.ID)
	if err != nil {
		t.Fatalf("GetChat: %v", err)
	}
	if len(detail.PendingApprovals) != 1 || detail.PendingApprovals[0].ID != replaced.ID {
		t.Fatalf("expected 1 persisted approval in GetChat, got %+v", detail.PendingApprovals)
	}

	all, err := st.ListAllPendingApprovals()
	if err != nil {
		t.Fatalf("ListAllPendingApprovals: %v", err)
	}
	if len(all) != 1 || all[0].ID != replaced.ID || all[0].ChatTitle != "Test chat" || all[0].ProjectName != "P" {
		t.Fatalf("unexpected ListAllPendingApprovals result: %+v", all)
	}

	if err := st.DeletePendingApproval(replaced.ID); err != nil {
		t.Fatalf("DeletePendingApproval: %v", err)
	}
	detail, err = st.GetChat(chat.ID)
	if err != nil {
		t.Fatalf("GetChat after delete: %v", err)
	}
	if len(detail.PendingApprovals) != 0 {
		t.Fatalf("expected 0 pending approvals after delete, got %+v", detail.PendingApprovals)
	}
}

func TestToolApprovalsValidateAndDeduplicatePerTool(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()
	proj, err := st.CreateProject(CreateProjectInput{Name: "P", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	chat, err := st.CreateChat(proj.ID, "Tools", "gemini", "neon", "high")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}

	if _, err := st.CreatePendingApproval(PendingApproval{ChatID: chat.ID, Action: ApprovalActionTool}); err == nil {
		t.Fatal("expected a tool approval without a tool to be rejected")
	}
	if _, err := st.CreatePendingApproval(PendingApproval{ChatID: chat.ID, Action: "launch"}); err == nil {
		t.Fatal("expected an unknown action to be rejected")
	}

	request := func(tool, reason string) PendingApproval {
		t.Helper()
		a, err := st.CreatePendingApproval(PendingApproval{ChatID: chat.ID, Action: ApprovalActionTool, Tool: tool, Reason: reason, TicketID: "ignored"})
		if err != nil {
			t.Fatalf("CreatePendingApproval(%s): %v", tool, err)
		}
		return a
	}
	request("computer", "first")
	computer := request("computer", "Minimize Explorer")
	image := request("image", "Draw a guy")
	if computer.TicketID != "" {
		t.Fatalf("tool approvals must not keep ticket fields: %+v", computer)
	}

	got, err := st.ListChatPendingApprovals(chat.ID)
	if err != nil {
		t.Fatalf("ListChatPendingApprovals: %v", err)
	}
	if len(got) != 2 || got[0] != computer || got[1] != image {
		t.Fatalf("want one approval per tool, got %+v", got)
	}
	all, err := st.ListAllPendingApprovals()
	if err != nil || len(all) != 2 || all[1].Tool != "computer" || all[1].Reason != "Minimize Explorer" {
		t.Fatalf("ListAllPendingApprovals = %+v, %v", all, err)
	}
}

func TestMigratePendingApprovalsKeepsLegacyRowsAndAllowsTools(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	proj, err := st.CreateProject(CreateProjectInput{Name: "P", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	chat, err := st.CreateChat(proj.ID, "Legacy", "claude", "opus", "high")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}
	// Recreate the pre-tool table exactly as older builds shipped it.
	for _, stmt := range []string{
		`DROP TABLE pending_approvals`,
		`CREATE TABLE pending_approvals (
			id            TEXT PRIMARY KEY,
			chat_id       TEXT NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
			message_id    TEXT NOT NULL DEFAULT '',
			action        TEXT NOT NULL CHECK (action IN ('move', 'delete')),
			ticket_id     TEXT NOT NULL,
			ticket_title  TEXT NOT NULL,
			target_status TEXT NOT NULL DEFAULT '',
			created_at    TEXT NOT NULL
		)`,
		`CREATE INDEX idx_pending_approvals_chat ON pending_approvals(chat_id, created_at)`,
		`INSERT INTO pending_approvals VALUES ('legacy', '` + chat.ID + `', '', 'move', 't-1', 'Ship it', 'done', '2026-01-01T00:00:00Z')`,
	} {
		if _, err := st.db.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()
	legacy, err := st.GetPendingApproval("legacy")
	if err != nil || legacy.TicketTitle != "Ship it" || legacy.TargetStatus != "done" || legacy.Tool != "" {
		t.Fatalf("legacy approval = %+v, %v", legacy, err)
	}
	if _, err := st.CreatePendingApproval(PendingApproval{ChatID: chat.ID, Action: ApprovalActionTool, Tool: "image"}); err != nil {
		t.Fatalf("tool approval after migration: %v", err)
	}
	var indexes int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_pending_approvals_chat'`).Scan(&indexes); err != nil || indexes != 1 {
		t.Fatalf("chat index after migration: %d, %v", indexes, err)
	}
	// Deleting the chat still cascades to its approvals.
	if err := st.DeleteChat(chat.ID); err != nil {
		t.Fatal(err)
	}
	if all, err := st.ListAllPendingApprovals(); err != nil || len(all) != 0 {
		t.Fatalf("approvals after chat delete = %+v, %v", all, err)
	}
}
