package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileContextWriteAndPaginatedRead(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	projDir := t.TempDir()
	proj, err := st.CreateProject(CreateProjectInput{Name: "Cardivore", Folder: projDir})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	// Write 7 decisions using mixed absolute and relative path spellings.
	absPath := filepath.Join(projDir, "internal", "agent", "agent.go")
	for i := 1; i <= 7; i++ {
		p := absPath
		if i%2 == 0 {
			p = "./internal\\agent\\agent.go"
		}
		entry, err := st.WriteFileContext(proj.ID, p, "chat-1", fmt.Sprintf("Decision %d:\n  multiline   text", i))
		if err != nil {
			t.Fatalf("WriteFileContext(%d): %v", i, err)
		}
		if entry.FilePath != "internal/agent/agent.go" {
			t.Fatalf("expected normalized path internal/agent/agent.go, got %q", entry.FilePath)
		}
		if strings.Contains(entry.Decision, "\n") {
			t.Fatalf("expected single-line decision, got %q", entry.Decision)
		}
	}

	// Default read returns only the latest 5 decisions (7..3) and marks HasMore=true.
	page1, err := st.ListFileContext(proj.ID, "internal/agent/agent.go", 0, 0)
	if err != nil {
		t.Fatalf("ListFileContext(default): %v", err)
	}
	if page1.Total != 7 || page1.Limit != 5 || page1.Offset != 0 || !page1.HasMore {
		t.Fatalf("unexpected page1 metadata: %+v", page1)
	}
	if len(page1.Entries) != 5 {
		t.Fatalf("expected 5 entries, got %d", len(page1.Entries))
	}
	if !strings.HasPrefix(page1.Entries[0].Decision, "Decision 7:") || !strings.HasPrefix(page1.Entries[4].Decision, "Decision 3:") {
		t.Fatalf("expected newest-first decisions 7..3, got first=%q last=%q", page1.Entries[0].Decision, page1.Entries[4].Decision)
	}

	// Fetching older entries with offset=5 returns decisions 2..1 and HasMore=false.
	page2, err := st.ListFileContext(proj.ID, absPath, 5, 5)
	if err != nil {
		t.Fatalf("ListFileContext(offset=5): %v", err)
	}
	if len(page2.Entries) != 2 || page2.HasMore {
		t.Fatalf("unexpected page2: len=%d hasMore=%v", len(page2.Entries), page2.HasMore)
	}
	if !strings.HasPrefix(page2.Entries[0].Decision, "Decision 2:") || !strings.HasPrefix(page2.Entries[1].Decision, "Decision 1:") {
		t.Fatalf("expected older decisions 2..1, got %+v", page2.Entries)
	}

	// ListFileContextsByChat returns decisions authored by that chat.
	byChat, err := st.ListFileContextsByChat(proj.ID, "chat-1", 3)
	if err != nil {
		t.Fatalf("ListFileContextsByChat: %v", err)
	}
	if len(byChat) != 3 || !strings.HasPrefix(byChat[0].Decision, "Decision 7:") {
		t.Fatalf("unexpected chat file contexts: %+v", byChat)
	}
}
