package store

import (
	"encoding/base64"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestProjectKanbanStatusAndMigration(t *testing.T) {
	st := openTestStore(t)

	// Default status is indefinite.
	p1, err := st.CreateProject(CreateProjectInput{Name: "Evergreen", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject default: %v", err)
	}
	if p1.Status != ProjectStatusIndefinite {
		t.Fatalf("expected default status indefinite, got %q", p1.Status)
	}

	// Explicit status and status transition via UpdateProject.
	p2, err := st.CreateProject(CreateProjectInput{Name: "Sprint", Folder: t.TempDir(), Status: ProjectStatusTodo})
	if err != nil {
		t.Fatalf("CreateProject todo: %v", err)
	}
	if p2.Status != ProjectStatusTodo {
		t.Fatalf("expected todo, got %q", p2.Status)
	}
	updated, err := st.UpdateProject(p2.ID, UpdateProjectInput{
		Name:   p2.Name,
		Folder: p2.Folder,
		Status: ProjectStatusInProgress,
	})
	if err != nil || updated.Status != ProjectStatusInProgress {
		t.Fatalf("UpdateProject status failed: err=%v status=%q", err, updated.Status)
	}
}

func TestRenameProjectPreservesMetadataAndIndex(t *testing.T) {
	st := openTestStore(t)
	p, err := st.CreateProject(CreateProjectInput{
		Name: "Alpha", Folder: t.TempDir(), Status: ProjectStatusInProgress,
		Description: "Summary", Documentation: "Notes", Context: "Rules",
	})
	if err != nil {
		t.Fatal(err)
	}
	index, err := st.EnsureProjectIndexPage(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.RenameProject(p.ID, "  "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("blank name: %v", err)
	}
	if _, err := st.RenameProject("missing", "Beta"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing project: %v", err)
	}
	if err := os.Remove(p.Folder); err != nil {
		t.Fatal(err)
	}
	got, err := st.RenameProject(p.ID, "  New Name  ")
	if err != nil {
		t.Fatal(err)
	}
	p.Name, p.UpdatedAt = "New Name", got.UpdatedAt
	if got != p {
		t.Fatalf("unexpected project after rename: %+v", got)
	}
	page, err := st.GetProjectPage(index.ID)
	if err != nil || page.Title != got.Name || page.Slug != "new-name" || page.Content != index.Content || !page.IsIndex {
		t.Fatalf("unexpected index after rename: %+v, %v", page, err)
	}
}

func TestProjectKnowledgePagesLinksBacklinksAndAssets(t *testing.T) {
	st := openTestStore(t)
	proj, err := st.CreateProject(CreateProjectInput{
		Name:        "Steel",
		Folder:      t.TempDir(),
		Description: "Desktop agent harness",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	// Listing pages seeds the default index page named after the project with legacy description.
	pages, err := st.ListProjectPages(proj.ID)
	if err != nil || len(pages) != 1 || !pages[0].IsIndex || pages[0].Title != "Steel" || pages[0].Slug != "steel" {
		t.Fatalf("expected seeded project-named page, got err=%v pages=%+v", err, pages)
	}
	if !strings.Contains(pages[0].Content, "Desktop agent harness") {
		t.Fatalf("expected seeded page to preserve description, got:\n%s", pages[0].Content)
	}

	// Create Architecture page linking to Steel and Database, plus Database linking back to Architecture.
	arch, err := st.UpsertProjectPage(proj.ID, UpsertProjectPageInput{
		Title:   "Architecture",
		Content: "# Architecture\n\nSee [[Steel]] and [[Database Schema|DB]] for storage.",
	})
	if err != nil || arch.Slug != "architecture" {
		t.Fatalf("UpsertProjectPage Architecture: err=%v page=%+v", err, arch)
	}

	// Append to a page that doesn't exist yet creates it cleanly.
	dbPage, err := st.AppendProjectPage(proj.ID, "Database Schema", "Uses SQLite WAL mode. Referenced from [[Architecture]].")
	if err != nil || dbPage.Slug != "database-schema" {
		t.Fatalf("AppendProjectPage create: err=%v page=%+v", err, dbPage)
	}

	// Append to existing page appends with paragraph separation.
	dbPage, err = st.AppendProjectPage(proj.ID, "Database Schema", "## Migrations\n\nRuns automatically on open.")
	if err != nil || !strings.Contains(dbPage.Content, "Uses SQLite WAL mode") || !strings.Contains(dbPage.Content, "## Migrations") {
		t.Fatalf("AppendProjectPage append failed: err=%v content=%q", err, dbPage.Content)
	}

	// Backlinks to Database Schema should include Architecture.
	backlinks, err := st.ListProjectPageBacklinks(proj.ID, "Database Schema")
	if err != nil || len(backlinks) != 1 || backlinks[0].ID != arch.ID {
		t.Fatalf("expected Architecture backlink, got err=%v backlinks=%+v", err, backlinks)
	}

	// Search across title and content.
	found, err := st.SearchProjectPages(proj.ID, "WAL mode")
	if err != nil || len(found) != 1 || found[0].ID != dbPage.ID {
		t.Fatalf("SearchProjectPages failed: err=%v found=%+v", err, found)
	}

	// Index page cannot be deleted; regular pages can.
	if err := st.DeleteProjectPage(pages[0].ID); err == nil {
		t.Fatalf("expected error deleting Overview index page")
	}
	if err := st.DeleteProjectPage(dbPage.ID); err != nil {
		t.Fatalf("DeleteProjectPage regular page: %v", err)
	}

	// Image asset saving and path resolution.
	tinyPNG := base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	relPath, err := st.SaveKnowledgeAsset(proj.ID, "Diagram Shot.png", "data:image/png;base64,"+tinyPNG)
	if err != nil || !strings.HasPrefix(relPath, "assets/diagram-shot-") || !strings.HasSuffix(relPath, ".png") {
		t.Fatalf("SaveKnowledgeAsset failed: err=%v rel=%q", err, relPath)
	}
	filename := strings.TrimPrefix(relPath, "assets/")
	absPath, err := st.ResolveKnowledgeAssetPath(proj.ID, filename)
	if err != nil {
		t.Fatalf("ResolveKnowledgeAssetPath: %v", err)
	}
	if _, err := os.Stat(absPath); err != nil {
		t.Fatalf("saved asset file missing at %s: %v", absPath, err)
	}
	// Path traversal must be rejected.
	if _, err := st.ResolveKnowledgeAssetPath(proj.ID, "../secret.txt"); err == nil {
		t.Fatalf("expected path traversal rejection")
	}

	// Legacy "Overview" index page migrates automatically to the project name on EnsureProjectIndexPage.
	legacyProj, err := st.CreateProject(CreateProjectInput{Name: "Apollo", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject Apollo: %v", err)
	}
	_, err = st.db.Exec(
		`INSERT INTO project_pages (id, project_id, slug, title, content, is_index, created_at, updated_at)
		 VALUES (?, ?, 'overview', 'Overview', 'legacy notes', 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
		newID(), legacyProj.ID,
	)
	if err != nil {
		t.Fatalf("seed legacy Overview page: %v", err)
	}
	migrated, err := st.EnsureProjectIndexPage(legacyProj.ID)
	if err != nil || migrated.Title != "Apollo" || migrated.Slug != "apollo" || migrated.Content != "legacy notes" {
		t.Fatalf("expected legacy Overview page to migrate to Apollo, got err=%v page=%+v", err, migrated)
	}
}
