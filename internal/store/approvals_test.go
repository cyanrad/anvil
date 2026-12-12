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
