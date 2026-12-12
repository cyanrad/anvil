package store

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	nonSlugChars  = regexp.MustCompile(`[^a-z0-9]+`)
	wikiLinkRegex = regexp.MustCompile(`\[\[([^\]|\r\n]+?)(?:\|[^\]\r\n]+?)?\]\]`)
	safeAssetName = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
)

// SlugifyPageTitle normalizes a page title into a URL-safe, case-insensitive slug.
func SlugifyPageTitle(title string) string {
	lower := strings.ToLower(strings.TrimSpace(title))
	slug := strings.Trim(nonSlugChars.ReplaceAllString(lower, "-"), "-")
	if slug == "" {
		return "untitled"
	}
	return slug
}

// ExtractWikiLinks returns unique Obsidian-style [[Page]] targets referenced in markdown.
func ExtractWikiLinks(markdown string) []string {
	matches := wikiLinkRegex.FindAllStringSubmatch(markdown, -1)
	if len(matches) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		target := strings.TrimSpace(m[1])
		// Strip optional #heading anchor inside [[Page#Section]].
		if idx := strings.Index(target, "#"); idx >= 0 {
			target = strings.TrimSpace(target[:idx])
		}
		if target == "" {
			continue
		}
		key := SlugifyPageTitle(target)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, target)
	}
	return out
}

func scanProjectPage(sc scanner) (ProjectPage, error) {
	var p ProjectPage
	var isIndex int
	err := sc.Scan(&p.ID, &p.ProjectID, &p.Slug, &p.Title, &p.Content, &isIndex, &p.CreatedAt, &p.UpdatedAt)
	p.IsIndex = isIndex != 0
	return p, err
}

// EnsureProjectIndexPage makes sure the project has a starter default knowledge page named after the project.
func (s *Store) EnsureProjectIndexPage(projectID string) (ProjectPage, error) {
	project, err := s.GetProject(projectID)
	if err != nil {
		return ProjectPage{}, err
	}

	targetTitle := strings.TrimSpace(project.Name)
	if targetTitle == "" {
		targetTitle = "Project"
	}
	targetSlug := SlugifyPageTitle(targetTitle)

	row := s.db.QueryRow(
		`SELECT id, project_id, slug, title, content, is_index, created_at, updated_at
		 FROM project_pages
		 WHERE project_id = ? AND is_index = 1
		 LIMIT 1`,
		projectID,
	)
	if page, err := scanProjectPage(row); err == nil {
		// Migrate previously auto-seeded "Overview" index pages to match the project's name.
		if strings.EqualFold(page.Title, "Overview") && !strings.EqualFold(targetTitle, "Overview") {
			if other, err := s.GetProjectPageByTitle(projectID, targetSlug); err != nil || other.ID == page.ID {
				now := nowUTC()
				if _, uerr := s.db.Exec(
					`UPDATE project_pages SET slug = ?, title = ?, updated_at = ? WHERE id = ?`,
					targetSlug, targetTitle, now, page.ID,
				); uerr == nil {
					page.Slug = targetSlug
					page.Title = targetTitle
					page.UpdatedAt = now
				}
			}
		}
		return page, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return ProjectPage{}, err
	}

	var b strings.Builder
	if desc := strings.TrimSpace(project.Description); desc != "" {
		b.WriteString(desc)
		b.WriteString("\n\n")
	}
	if doc := strings.TrimSpace(project.Documentation); doc != "" {
		b.WriteString("## Documentation\n\n")
		b.WriteString(doc)
		b.WriteString("\n\n")
	}
	if ctx := strings.TrimSpace(project.Context); ctx != "" {
		b.WriteString("## Context\n\n")
		b.WriteString(ctx)
		b.WriteString("\n\n")
	}
	content := strings.TrimRight(b.String(), "\n")
	if content != "" {
		content += "\n"
	}

	now := nowUTC()
	p := ProjectPage{
		ID:        newID(),
		ProjectID: projectID,
		Slug:      targetSlug,
		Title:     targetTitle,
		Content:   content,
		IsIndex:   true,
		CreatedAt: now,
		UpdatedAt: now,
	}

	_, err = s.db.Exec(
		`INSERT OR IGNORE INTO project_pages (id, project_id, slug, title, content, is_index, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 1, ?, ?)`,
		p.ID, p.ProjectID, p.Slug, p.Title, p.Content, p.CreatedAt, p.UpdatedAt,
	)
	if err != nil {
		return ProjectPage{}, err
	}
	return s.GetProjectPageByTitle(projectID, targetSlug)
}

// ListProjectPages returns all knowledge base pages for a project, ensuring the default project page exists first.
func (s *Store) ListProjectPages(projectID string) ([]ProjectPage, error) {
	if _, err := s.EnsureProjectIndexPage(projectID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(
		`SELECT id, project_id, slug, title, content, is_index, created_at, updated_at
		 FROM project_pages
		 WHERE project_id = ?
		 ORDER BY is_index DESC, title COLLATE NOCASE ASC`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	pages := make([]ProjectPage, 0)
	for rows.Next() {
		p, err := scanProjectPage(rows)
		if err != nil {
			return nil, err
		}
		pages = append(pages, p)
	}
	return pages, rows.Err()
}

// GetProjectPage returns one knowledge base page by its ID.
func (s *Store) GetProjectPage(pageID string) (ProjectPage, error) {
	row := s.db.QueryRow(
		`SELECT id, project_id, slug, title, content, is_index, created_at, updated_at
		 FROM project_pages WHERE id = ?`,
		pageID,
	)
	p, err := scanProjectPage(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectPage{}, fmt.Errorf("project page %q: %w", pageID, ErrNotFound)
	}
	return p, err
}

// GetProjectPageByTitle resolves a page within a project by ID, slug, or case-insensitive title.
func (s *Store) GetProjectPageByTitle(projectID, titleOrSlug string) (ProjectPage, error) {
	key := strings.TrimSpace(titleOrSlug)
	if key == "" {
		return ProjectPage{}, fmt.Errorf("%w: page title or id is required", ErrInvalidInput)
	}
	slug := SlugifyPageTitle(key)
	row := s.db.QueryRow(
		`SELECT id, project_id, slug, title, content, is_index, created_at, updated_at
		 FROM project_pages
		 WHERE project_id = ? AND (id = ? OR slug = ? OR lower(title) = lower(?))
		 LIMIT 1`,
		projectID, key, slug, key,
	)
	p, err := scanProjectPage(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectPage{}, fmt.Errorf("project page %q: %w", titleOrSlug, ErrNotFound)
	}
	return p, err
}

// UpsertProjectPage creates or updates a knowledge base page for a project.
func (s *Store) UpsertProjectPage(projectID string, in UpsertProjectPageInput) (ProjectPage, error) {
	if err := s.ensureProjectExists(projectID); err != nil {
		return ProjectPage{}, err
	}

	title := strings.TrimSpace(in.Title)
	pageID := strings.TrimSpace(in.ID)

	if pageID != "" {
		existing, err := s.GetProjectPage(pageID)
		if err != nil {
			return ProjectPage{}, err
		}
		if existing.ProjectID != projectID {
			return ProjectPage{}, fmt.Errorf("%w: page does not belong to project", ErrInvalidInput)
		}
		if title == "" {
			title = existing.Title
		}
		slug := SlugifyPageTitle(title)
		// Avoid slug collision when renaming a page.
		if slug != existing.Slug {
			if other, err := s.GetProjectPageByTitle(projectID, slug); err == nil && other.ID != existing.ID {
				return ProjectPage{}, fmt.Errorf("%w: a page named %q already exists", ErrInvalidInput, other.Title)
			}
		}
		now := nowUTC()
		_, err = s.db.Exec(
			`UPDATE project_pages SET slug = ?, title = ?, content = ?, updated_at = ? WHERE id = ?`,
			slug, title, in.Content, now, existing.ID,
		)
		if err != nil {
			return ProjectPage{}, err
		}
		updated, err := s.GetProjectPage(existing.ID)
		if err != nil {
			return ProjectPage{}, err
		}
		s.recordPageRevision(
			projectID, updated.ID, "updated", in.Author,
			existing.Title, updated.Title, existing.Content, updated.Content,
		)
		return updated, nil
	}

	if title == "" {
		return ProjectPage{}, fmt.Errorf("%w: page title is required", ErrInvalidInput)
	}
	slug := SlugifyPageTitle(title)

	// If a page with this slug/title already exists, update it in place.
	if existing, err := s.GetProjectPageByTitle(projectID, slug); err == nil {
		now := nowUTC()
		_, err = s.db.Exec(
			`UPDATE project_pages SET title = ?, content = ?, updated_at = ? WHERE id = ?`,
			title, in.Content, now, existing.ID,
		)
		if err != nil {
			return ProjectPage{}, err
		}
		updated, err := s.GetProjectPage(existing.ID)
		if err != nil {
			return ProjectPage{}, err
		}
		s.recordPageRevision(
			projectID, updated.ID, "updated", in.Author,
			existing.Title, updated.Title, existing.Content, updated.Content,
		)
		return updated, nil
	}

	now := nowUTC()
	p := ProjectPage{
		ID:        newID(),
		ProjectID: projectID,
		Slug:      slug,
		Title:     title,
		Content:   in.Content,
		IsIndex:   false,
		CreatedAt: now,
		UpdatedAt: now,
	}
	_, err := s.db.Exec(
		`INSERT INTO project_pages (id, project_id, slug, title, content, is_index, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 0, ?, ?)`,
		p.ID, p.ProjectID, p.Slug, p.Title, p.Content, p.CreatedAt, p.UpdatedAt,
	)
	if err != nil {
		return ProjectPage{}, err
	}
	s.recordPageRevision(
		projectID, p.ID, "created", in.Author,
		"", p.Title, "", p.Content,
	)
	return p, nil
}

// AppendProjectPage appends markdown content to an existing page (or creates it if missing).
func (s *Store) AppendProjectPage(projectID, titleOrID, addition string) (ProjectPage, error) {
	return s.AppendProjectPageWithAuthor(projectID, titleOrID, addition, "user")
}

// AppendProjectPageWithAuthor appends markdown content and tags the recorded revision with author ("user" | "agent").
func (s *Store) AppendProjectPageWithAuthor(projectID, titleOrID, addition, author string) (ProjectPage, error) {
	if err := s.ensureProjectExists(projectID); err != nil {
		return ProjectPage{}, err
	}
	key := strings.TrimSpace(titleOrID)
	if key == "" {
		return ProjectPage{}, fmt.Errorf("%w: page title or id is required", ErrInvalidInput)
	}
	addition = strings.TrimSpace(addition)
	if addition == "" {
		return ProjectPage{}, fmt.Errorf("%w: content to append is required", ErrInvalidInput)
	}

	if existing, err := s.GetProjectPageByTitle(projectID, key); err == nil {
		nextContent := strings.TrimRight(existing.Content, "\n")
		if nextContent != "" {
			nextContent += "\n\n"
		}
		nextContent += addition + "\n"
		return s.UpsertProjectPage(projectID, UpsertProjectPageInput{
			ID:      existing.ID,
			Title:   existing.Title,
			Content: nextContent,
			Author:  author,
		})
	}

	return s.UpsertProjectPage(projectID, UpsertProjectPageInput{
		Title:   key,
		Content: "# " + key + "\n\n" + addition + "\n",
		Author:  author,
	})
}

// DeleteProjectPage removes a non-index knowledge base page.
func (s *Store) DeleteProjectPage(pageID string) error {
	return s.DeleteProjectPageWithAuthor(pageID, "user")
}

// DeleteProjectPageWithAuthor removes a non-index knowledge base page and records a deletion revision.
func (s *Store) DeleteProjectPageWithAuthor(pageID, author string) error {
	page, err := s.GetProjectPage(pageID)
	if err != nil {
		return err
	}
	if page.IsIndex {
		return fmt.Errorf("%w: the default project page cannot be deleted", ErrInvalidInput)
	}
	res, err := s.db.Exec(`DELETE FROM project_pages WHERE id = ?`, pageID)
	if err != nil {
		return err
	}
	if err := requireAffected(res, "project page", pageID); err != nil {
		return err
	}
	s.recordPageRevision(
		page.ProjectID, page.ID, "deleted", author,
		page.Title, "", page.Content, "",
	)
	return nil
}

// SearchProjectPages returns all pages in a project matching query in title or markdown content.
func (s *Store) SearchProjectPages(projectID, query string) ([]ProjectPage, error) {
	pages, err := s.ListProjectPages(projectID)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return pages, nil
	}
	out := make([]ProjectPage, 0)
	for _, p := range pages {
		if strings.Contains(strings.ToLower(p.Title), q) || strings.Contains(strings.ToLower(p.Content), q) {
			out = append(out, p)
		}
	}
	return out, nil
}

// ListProjectPageBacklinks returns all other pages in the project that link to targetTitle via [[...]].
func (s *Store) ListProjectPageBacklinks(projectID, targetTitle string) ([]ProjectPage, error) {
	pages, err := s.ListProjectPages(projectID)
	if err != nil {
		return nil, err
	}
	targetSlug := SlugifyPageTitle(targetTitle)
	out := make([]ProjectPage, 0)
	for _, p := range pages {
		if p.Slug == targetSlug {
			continue
		}
		for _, link := range ExtractWikiLinks(p.Content) {
			if SlugifyPageTitle(link) == targetSlug {
				out = append(out, p)
				break
			}
		}
	}
	return out, nil
}

// --- Knowledge Base Image Assets ---

// KnowledgeAssetsDir returns the directory storing image attachments for a project's knowledge base.
func (s *Store) KnowledgeAssetsDir(projectID string) string {
	return filepath.Join(s.DataDir(), "knowledge", projectID, "assets")
}

// SaveKnowledgeAsset decodes a base64 image payload, stores it under ~/.cardivore/knowledge/<projectId>/assets/,
// and returns the relative markdown path ("assets/<saved-filename>").
func (s *Store) SaveKnowledgeAsset(projectID, filename, base64Data string) (string, error) {
	if err := s.ensureProjectExists(projectID); err != nil {
		return "", err
	}

	raw := strings.TrimSpace(base64Data)
	detectedExt := ""
	if strings.HasPrefix(raw, "data:") {
		if comma := strings.Index(raw, ","); comma >= 0 {
			header := strings.ToLower(raw[:comma])
			switch {
			case strings.Contains(header, "image/png"):
				detectedExt = ".png"
			case strings.Contains(header, "image/jpeg"), strings.Contains(header, "image/jpg"):
				detectedExt = ".jpg"
			case strings.Contains(header, "image/gif"):
				detectedExt = ".gif"
			case strings.Contains(header, "image/webp"):
				detectedExt = ".webp"
			case strings.Contains(header, "image/svg"):
				detectedExt = ".svg"
			case strings.Contains(header, "image/bmp"):
				detectedExt = ".bmp"
			}
			raw = raw[comma+1:]
		}
	}

	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", fmt.Errorf("%w: invalid base64 image data", ErrInvalidInput)
	}
	if len(data) == 0 {
		return "", fmt.Errorf("%w: empty image data", ErrInvalidInput)
	}
	if len(data) > 15*1024*1024 {
		return "", fmt.Errorf("%w: image exceeds 15MB limit", ErrInvalidInput)
	}

	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp":
	default:
		if detectedExt != "" {
			ext = detectedExt
		} else {
			ext = ".png"
		}
	}

	stem := strings.TrimSuffix(filepath.Base(strings.TrimSpace(filename)), filepath.Ext(strings.TrimSpace(filename)))
	stem = strings.Trim(safeAssetName.ReplaceAllString(strings.ToLower(stem), "-"), "-")
	if stem == "" {
		stem = "image"
	}
	if len(stem) > 40 {
		stem = stem[:40]
	}

	savedName := fmt.Sprintf("%s-%s%s", stem, newID()[:8], ext)
	dir := s.KnowledgeAssetsDir(projectID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create knowledge assets dir: %w", err)
	}
	fullPath := filepath.Join(dir, savedName)
	if err := os.WriteFile(fullPath, data, 0o644); err != nil {
		return "", fmt.Errorf("write knowledge asset: %w", err)
	}
	return "assets/" + savedName, nil
}

// ResolveKnowledgeAssetPath validates and returns the on-disk path for a project knowledge asset.
func (s *Store) ResolveKnowledgeAssetPath(projectID, filename string) (string, error) {
	pid := strings.TrimSpace(projectID)
	fname := strings.TrimSpace(filename)
	if pid == "" || fname == "" || filepath.Base(pid) != pid || filepath.Base(fname) != fname || strings.Contains(pid, "..") || strings.Contains(fname, "..") {
		return "", ErrNotFound
	}
	full := filepath.Join(s.KnowledgeAssetsDir(pid), fname)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return "", ErrNotFound
	}
	return full, nil
}
