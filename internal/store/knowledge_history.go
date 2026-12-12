package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	defaultPageRevisionsLimit  = 100
	maxPageRevisionsLimit      = 500
	userRevisionCoalesceWindow = 30 * time.Second
	maxLCSLineProduct          = 2_500_000
)

func normalizeRevisionAuthor(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "agent":
		return "agent"
	default:
		return "user"
	}
}

func splitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// computeLineDiffStats computes git-like added and removed line counts between before and after.
func computeLineDiffStats(before, after string) (added int, removed int) {
	a := splitDiffLines(before)
	b := splitDiffLines(after)
	if len(a) == 0 {
		return len(b), 0
	}
	if len(b) == 0 {
		return 0, len(a)
	}

	// Trim common prefix and suffix to keep DP tiny on typical edits.
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	a = a[prefix:]
	b = b[prefix:]

	suffix := 0
	for suffix < len(a) && suffix < len(b) && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	a = a[:len(a)-suffix]
	b = b[:len(b)-suffix]

	if len(a) == 0 {
		return len(b), 0
	}
	if len(b) == 0 {
		return 0, len(a)
	}

	// Fallback to multiset line comparison for huge documents so saves stay instant.
	if len(a)*len(b) > maxLCSLineProduct {
		counts := make(map[string]int, len(a))
		for _, line := range a {
			counts[line]++
		}
		common := 0
		for _, line := range b {
			if counts[line] > 0 {
				counts[line]--
				common++
			}
		}
		return len(b) - common, len(a) - common
	}

	// Standard two-row LCS length.
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for i := 1; i <= len(a); i++ {
		ai := a[i-1]
		for j := 1; j <= len(b); j++ {
			if ai == b[j-1] {
				curr[j] = prev[j-1] + 1
			} else if prev[j] >= curr[j-1] {
				curr[j] = prev[j]
			} else {
				curr[j] = curr[j-1]
			}
		}
		prev, curr = curr, prev
		clear(curr)
	}
	lcs := prev[len(b)]
	return len(b) - lcs, len(a) - lcs
}

// recordPageRevision persists a knowledge base change, coalescing rapid consecutive user auto-saves
// within 30 seconds while keeping every agent edit and create/delete/restore action distinct.
func (s *Store) recordPageRevision(
	projectID, pageID, action, author,
	beforeTitle, afterTitle,
	beforeContent, afterContent string,
) {
	if action == "updated" && beforeTitle == afterTitle && beforeContent == afterContent {
		return
	}
	author = normalizeRevisionAuthor(author)
	pageTitle := afterTitle
	if pageTitle == "" {
		pageTitle = beforeTitle
	}
	now := nowUTC()

	// Coalesce rapid auto-saved user typing on the same page into one clean revision.
	if author == "user" && action == "updated" {
		var (
			lastID        string
			lastAction    string
			lastAuthor    string
			lastBeforeT   string
			lastBeforeC   string
			lastCreatedAt string
		)
		err := s.db.QueryRow(
			`SELECT id, action, author, before_title, before_content, created_at
			 FROM project_page_revisions
			 WHERE project_id = ? AND page_id = ?
			 ORDER BY created_at DESC, rowid DESC
			 LIMIT 1`,
			projectID, pageID,
		).Scan(&lastID, &lastAction, &lastAuthor, &lastBeforeT, &lastBeforeC, &lastCreatedAt)
		if err == nil && lastAction == "updated" && lastAuthor == "user" {
			if ts, parseErr := time.Parse(time.RFC3339Nano, lastCreatedAt); parseErr == nil && time.Since(ts) <= userRevisionCoalesceWindow {
				// If user undid their edit back to the pre-window snapshot, drop the empty revision.
				if lastBeforeT == afterTitle && lastBeforeC == afterContent {
					_, _ = s.db.Exec(`DELETE FROM project_page_revisions WHERE id = ?`, lastID)
					return
				}
				added, removed := computeLineDiffStats(lastBeforeC, afterContent)
				_, _ = s.db.Exec(
					`UPDATE project_page_revisions
					 SET page_title = ?, after_title = ?, after_content = ?, lines_added = ?, lines_removed = ?, created_at = ?
					 WHERE id = ?`,
					pageTitle, afterTitle, afterContent, added, removed, now, lastID,
				)
				return
			}
		}
	}

	added, removed := computeLineDiffStats(beforeContent, afterContent)
	_, _ = s.db.Exec(
		`INSERT INTO project_page_revisions
		 (id, project_id, page_id, page_title, action, author, before_title, after_title, before_content, after_content, lines_added, lines_removed, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		newID(), projectID, pageID, pageTitle, action, author,
		beforeTitle, afterTitle, beforeContent, afterContent,
		added, removed, now,
	)
}

// ListProjectPageRevisions returns git-style revision summaries (newest first) for either
// a single page (when pageID != "") or all knowledge base pages in projectID.
func (s *Store) ListProjectPageRevisions(projectID, pageID string, limit int) ([]ProjectPageRevisionSummary, error) {
	if err := s.ensureProjectExists(projectID); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = defaultPageRevisionsLimit
	}
	if limit > maxPageRevisionsLimit {
		limit = maxPageRevisionsLimit
	}

	var (
		rows *sql.Rows
		err  error
	)
	pageID = strings.TrimSpace(pageID)
	if pageID != "" {
		rows, err = s.db.Query(
			`SELECT id, project_id, page_id, page_title, action, author, before_title, after_title, lines_added, lines_removed, created_at
			 FROM project_page_revisions
			 WHERE project_id = ? AND page_id = ?
			 ORDER BY created_at DESC, rowid DESC
			 LIMIT ?`,
			projectID, pageID, limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT id, project_id, page_id, page_title, action, author, before_title, after_title, lines_added, lines_removed, created_at
			 FROM project_page_revisions
			 WHERE project_id = ?
			 ORDER BY created_at DESC, rowid DESC
			 LIMIT ?`,
			projectID, limit,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ProjectPageRevisionSummary, 0)
	for rows.Next() {
		var r ProjectPageRevisionSummary
		if err := rows.Scan(
			&r.ID, &r.ProjectID, &r.PageID, &r.PageTitle,
			&r.Action, &r.Author, &r.BeforeTitle, &r.AfterTitle,
			&r.LinesAdded, &r.LinesRemoved, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetProjectPageRevision returns one full revision including before/after markdown content.
func (s *Store) GetProjectPageRevision(revisionID string) (ProjectPageRevision, error) {
	var r ProjectPageRevision
	err := s.db.QueryRow(
		`SELECT id, project_id, page_id, page_title, action, author, before_title, after_title, before_content, after_content, lines_added, lines_removed, created_at
		 FROM project_page_revisions
		 WHERE id = ?`,
		strings.TrimSpace(revisionID),
	).Scan(
		&r.ID, &r.ProjectID, &r.PageID, &r.PageTitle,
		&r.Action, &r.Author, &r.BeforeTitle, &r.AfterTitle,
		&r.BeforeContent, &r.AfterContent,
		&r.LinesAdded, &r.LinesRemoved, &r.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectPageRevision{}, fmt.Errorf("page revision %q: %w", revisionID, ErrNotFound)
	}
	return r, err
}

// RestoreProjectPageRevision restores a page to the snapshot recorded in revisionID
// (or recreates a deleted page from its pre-deletion snapshot), appending a new "restored" revision.
func (s *Store) RestoreProjectPageRevision(revisionID string) (ProjectPage, error) {
	rev, err := s.GetProjectPageRevision(revisionID)
	if err != nil {
		return ProjectPage{}, err
	}

	targetTitle := rev.AfterTitle
	targetContent := rev.AfterContent
	if rev.Action == "deleted" {
		targetTitle = rev.BeforeTitle
		targetContent = rev.BeforeContent
	}
	if strings.TrimSpace(targetTitle) == "" {
		targetTitle = rev.PageTitle
	}
	if strings.TrimSpace(targetTitle) == "" {
		targetTitle = "Untitled"
	}

	existing, err := s.GetProjectPage(rev.PageID)
	if err == nil {
		// Keep index page title synced with project name; restore content only for index pages.
		nextTitle := targetTitle
		nextSlug := SlugifyPageTitle(nextTitle)
		if existing.IsIndex {
			nextTitle = existing.Title
			nextSlug = existing.Slug
		} else if nextSlug != existing.Slug {
			if other, oerr := s.GetProjectPageByTitle(rev.ProjectID, nextSlug); oerr == nil && other.ID != existing.ID {
				nextTitle = existing.Title
				nextSlug = existing.Slug
			}
		}

		now := nowUTC()
		_, err = s.db.Exec(
			`UPDATE project_pages SET slug = ?, title = ?, content = ?, updated_at = ? WHERE id = ?`,
			nextSlug, nextTitle, targetContent, now, existing.ID,
		)
		if err != nil {
			return ProjectPage{}, err
		}
		restored, err := s.GetProjectPage(existing.ID)
		if err != nil {
			return ProjectPage{}, err
		}
		if existing.Title != restored.Title || existing.Content != restored.Content {
			s.recordPageRevision(
				rev.ProjectID, restored.ID, "restored", "user",
				existing.Title, restored.Title, existing.Content, restored.Content,
			)
		}
		return restored, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return ProjectPage{}, err
	}

	// Page was previously deleted — recreate it with its original ID if slug is available (or disambiguate).
	finalTitle := targetTitle
	finalSlug := SlugifyPageTitle(finalTitle)
	for n := 2; ; n++ {
		if _, oerr := s.GetProjectPageByTitle(rev.ProjectID, finalSlug); errors.Is(oerr, ErrNotFound) {
			break
		}
		finalTitle = fmt.Sprintf("%s %d", targetTitle, n)
		finalSlug = SlugifyPageTitle(finalTitle)
	}

	now := nowUTC()
	p := ProjectPage{
		ID:        rev.PageID,
		ProjectID: rev.ProjectID,
		Slug:      finalSlug,
		Title:     finalTitle,
		Content:   targetContent,
		IsIndex:   false,
		CreatedAt: now,
		UpdatedAt: now,
	}
	_, err = s.db.Exec(
		`INSERT INTO project_pages (id, project_id, slug, title, content, is_index, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 0, ?, ?)`,
		p.ID, p.ProjectID, p.Slug, p.Title, p.Content, p.CreatedAt, p.UpdatedAt,
	)
	if err != nil {
		return ProjectPage{}, err
	}
	s.recordPageRevision(
		rev.ProjectID, p.ID, "restored", "user",
		"", p.Title, "", p.Content,
	)
	return p, nil
}
