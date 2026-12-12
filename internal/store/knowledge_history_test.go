package store

import (
	"path/filepath"
	"testing"
)

func TestProjectPageEditHistoryCoalesceAndRestore(t *testing.T) {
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

	// 1) Create page -> records "created" revision with added line count.
	page, err := st.UpsertProjectPage(proj.ID, UpsertProjectPageInput{
		Title:   "Architecture",
		Content: "Line 1\nLine 2\n",
		Author:  "user",
	})
	if err != nil {
		t.Fatalf("create page: %v", err)
	}

	// 2) Rapid consecutive user saves coalesce into a single "updated" revision.
	page, err = st.UpsertProjectPage(proj.ID, UpsertProjectPageInput{
		ID:      page.ID,
		Title:   "Architecture",
		Content: "Line 1\nLine 2 edited\nLine 3\n",
		Author:  "user",
	})
	if err != nil {
		t.Fatalf("user edit 1: %v", err)
	}
	page, err = st.UpsertProjectPage(proj.ID, UpsertProjectPageInput{
		ID:      page.ID,
		Title:   "Architecture",
		Content: "Line 1\nLine 2 final\nLine 3\nLine 4\n",
		Author:  "user",
	})
	if err != nil {
		t.Fatalf("user edit 2: %v", err)
	}

	// 3) Agent edits never coalesce with user edits or with each other.
	page, err = st.AppendProjectPageWithAuthor(proj.ID, page.Title, "Agent note A", "agent")
	if err != nil {
		t.Fatalf("agent append 1: %v", err)
	}
	page, err = st.AppendProjectPageWithAuthor(proj.ID, page.Title, "Agent note B", "agent")
	if err != nil {
		t.Fatalf("agent append 2: %v", err)
	}

	revs, err := st.ListProjectPageRevisions(proj.ID, page.ID, 50)
	if err != nil {
		t.Fatalf("ListProjectPageRevisions: %v", err)
	}
	// Expect 4 revisions (newest first): agent update B, agent update A, coalesced user update, created.
	if len(revs) != 4 {
		t.Fatalf("expected 4 revisions (coalesced user edits + 2 agent edits + created), got %d: %+v", len(revs), revs)
	}
	if revs[0].Author != "agent" || revs[1].Author != "agent" || revs[2].Author != "user" || revs[3].Action != "created" {
		t.Fatalf("unexpected revision sequence: %+v", revs)
	}
	// Coalesced user edit changed "Line 2" -> "Line 2 final" and added Line 3, Line 4 (+3 / -1).
	if revs[2].LinesAdded != 3 || revs[2].LinesRemoved != 1 {
		t.Fatalf("expected coalesced user diff +3/-1, got +%d/-%d", revs[2].LinesAdded, revs[2].LinesRemoved)
	}

	// 4) Full revision carries exact before/after markdown snapshots.
	fullRev, err := st.GetProjectPageRevision(revs[2].ID)
	if err != nil {
		t.Fatalf("GetProjectPageRevision: %v", err)
	}
	if fullRev.BeforeContent != "Line 1\nLine 2\n" || fullRev.AfterContent != "Line 1\nLine 2 final\nLine 3\nLine 4\n" {
		t.Fatalf("unexpected coalesced before/after snapshots: %+v", fullRev)
	}

	// 5) Restore to the coalesced user revision creates a new "restored" revision and reverts agent appends.
	restored, err := st.RestoreProjectPageRevision(revs[2].ID)
	if err != nil {
		t.Fatalf("RestoreProjectPageRevision: %v", err)
	}
	if restored.Content != "Line 1\nLine 2 final\nLine 3\nLine 4\n" {
		t.Fatalf("unexpected restored content: %q", restored.Content)
	}

	// 6) Deleting a page preserves its history and records a "deleted" revision; restoring recreates the page.
	if err := st.DeleteProjectPageWithAuthor(page.ID, "agent"); err != nil {
		t.Fatalf("DeleteProjectPageWithAuthor: %v", err)
	}
	allRevs, err := st.ListProjectPageRevisions(proj.ID, "", 50)
	if err != nil {
		t.Fatalf("ListProjectPageRevisions(project): %v", err)
	}
	if len(allRevs) != 6 || allRevs[0].Action != "deleted" || allRevs[0].Author != "agent" || allRevs[0].LinesRemoved != 4 {
		t.Fatalf("expected deleted revision at top with -4 lines, got %+v", allRevs[0])
	}

	recreated, err := st.RestoreProjectPageRevision(allRevs[0].ID)
	if err != nil {
		t.Fatalf("RestoreProjectPageRevision(deleted): %v", err)
	}
	if recreated.ID != page.ID || recreated.Title != "Architecture" || recreated.Content != "Line 1\nLine 2 final\nLine 3\nLine 4\n" {
		t.Fatalf("unexpected recreated page: %+v", recreated)
	}
}
