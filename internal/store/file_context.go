package store

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	DefaultFileContextLimit = 5
	MaxFileContextLimit     = 50
	MaxFileDecisionRunes    = 240
)

// FileContextEntry records a single concise 1-line architectural or behavioral decision for a file.
type FileContextEntry struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	FilePath  string `json:"filePath"`
	ChatID    string `json:"chatId,omitempty"`
	Decision  string `json:"decision"`
	CreatedAt string `json:"createdAt"`
}

// FileContextPage holds a paginated slice of recent decisions for one file (newest first).
type FileContextPage struct {
	FilePath string             `json:"filePath"`
	Entries  []FileContextEntry `json:"entries"`
	Total    int                `json:"total"`
	Limit    int                `json:"limit"`
	Offset   int                `json:"offset"`
	HasMore  bool               `json:"hasMore"`
}

// NormalizeFileContextPath converts absolute or relative paths inside projectFolder into
// a clean, slash-separated repo-relative path (e.g. "internal/agent/agent.go").
func NormalizeFileContextPath(projectFolder, rawPath string) string {
	// Agents may report Windows-style separators on any OS; treat them as separators so every spelling maps to one key.
	trimmed := strings.ReplaceAll(strings.TrimSpace(rawPath), `\`, "/")
	if trimmed == "" {
		return ""
	}
	cleaned := filepath.Clean(trimmed)
	if strings.TrimSpace(projectFolder) != "" {
		root := filepath.Clean(strings.TrimSpace(projectFolder))
		if filepath.IsAbs(cleaned) {
			rel, err := filepath.Rel(root, cleaned)
			if err == nil && rel != "" && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				cleaned = rel
			} else if runtime.GOOS == "windows" {
				// Handle Windows casing differences in drive letter or directory names.
				lowRoot := strings.ToLower(root)
				lowClean := strings.ToLower(cleaned)
				prefix := lowRoot + string(filepath.Separator)
				if strings.HasPrefix(lowClean, prefix) {
					cleaned = cleaned[len(prefix):]
				}
			}
		}
	}
	slash := filepath.ToSlash(cleaned)
	for strings.HasPrefix(slash, "./") {
		slash = strings.TrimPrefix(slash, "./")
	}
	slash = strings.TrimSuffix(slash, "/")
	if slash == "." {
		return ""
	}
	return slash
}

// NormalizeFileDecision collapses a file decision into a single concise line.
func NormalizeFileDecision(raw string) string {
	single := strings.Join(strings.Fields(raw), " ")
	runes := []rune(single)
	if len(runes) <= MaxFileDecisionRunes {
		return single
	}
	return strings.TrimSpace(string(runes[:MaxFileDecisionRunes-1])) + "…"
}

// WriteFileContext appends one concise 1-line decision entry for a project file.
func (s *Store) WriteFileContext(projectID, filePath, chatID, decision string) (FileContextEntry, error) {
	project, err := s.GetProject(strings.TrimSpace(projectID))
	if err != nil {
		return FileContextEntry{}, err
	}
	normPath := NormalizeFileContextPath(project.Folder, filePath)
	if normPath == "" {
		return FileContextEntry{}, fmt.Errorf("%w: file_path is required", ErrInvalidInput)
	}
	cleanDecision := NormalizeFileDecision(decision)
	if cleanDecision == "" {
		return FileContextEntry{}, fmt.Errorf("%w: decision must be a non-empty single-line summary", ErrInvalidInput)
	}

	entry := FileContextEntry{
		ID:        newID(),
		ProjectID: project.ID,
		FilePath:  normPath,
		ChatID:    strings.TrimSpace(chatID),
		Decision:  cleanDecision,
		CreatedAt: nowUTC(),
	}
	_, err = s.db.Exec(
		`INSERT INTO file_contexts (id, project_id, file_path, chat_id, decision, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.ProjectID, entry.FilePath, entry.ChatID, entry.Decision, entry.CreatedAt,
	)
	if err != nil {
		return FileContextEntry{}, err
	}
	return entry, nil
}

// ListFileContext returns the most recent decisions for filePath (defaulting to the last 5)
// with offset/limit pagination so callers can fetch older decisions when needed.
func (s *Store) ListFileContext(projectID, filePath string, limit, offset int) (FileContextPage, error) {
	project, err := s.GetProject(strings.TrimSpace(projectID))
	if err != nil {
		return FileContextPage{}, err
	}
	normPath := NormalizeFileContextPath(project.Folder, filePath)
	if normPath == "" {
		return FileContextPage{}, fmt.Errorf("%w: file_path is required", ErrInvalidInput)
	}
	if limit <= 0 {
		limit = DefaultFileContextLimit
	}
	if limit > MaxFileContextLimit {
		limit = MaxFileContextLimit
	}
	if offset < 0 {
		offset = 0
	}

	matchClause := `file_path = ?`
	if runtime.GOOS == "windows" {
		matchClause = `file_path = ? COLLATE NOCASE`
	}

	var total int
	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM file_contexts WHERE project_id = ? AND %s`, matchClause)
	if err := s.db.QueryRow(countQuery, project.ID, normPath).Scan(&total); err != nil {
		return FileContextPage{}, err
	}

	listQuery := fmt.Sprintf(
		`SELECT id, project_id, file_path, chat_id, decision, created_at
		 FROM file_contexts
		 WHERE project_id = ? AND %s
		 ORDER BY created_at DESC, rowid DESC
		 LIMIT ? OFFSET ?`,
		matchClause,
	)
	rows, err := s.db.Query(listQuery, project.ID, normPath, limit, offset)
	if err != nil {
		return FileContextPage{}, err
	}
	defer rows.Close()

	entries := make([]FileContextEntry, 0, limit)
	for rows.Next() {
		var e FileContextEntry
		if err := rows.Scan(&e.ID, &e.ProjectID, &e.FilePath, &e.ChatID, &e.Decision, &e.CreatedAt); err != nil {
			return FileContextPage{}, err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return FileContextPage{}, err
	}

	return FileContextPage{
		FilePath: normPath,
		Entries:  entries,
		Total:    total,
		Limit:    limit,
		Offset:   offset,
		HasMore:  offset+len(entries) < total,
	}, nil
}

// ListFileContextsByChat returns recent file decisions authored by a specific chat thread.
func (s *Store) ListFileContextsByChat(projectID, chatID string, limit int) ([]FileContextEntry, error) {
	if strings.TrimSpace(chatID) == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 15
	}
	rows, err := s.db.Query(
		`SELECT id, project_id, file_path, chat_id, decision, created_at
		 FROM file_contexts
		 WHERE project_id = ? AND chat_id = ?
		 ORDER BY created_at DESC, rowid DESC
		 LIMIT ?`,
		strings.TrimSpace(projectID), strings.TrimSpace(chatID), limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]FileContextEntry, 0, limit)
	for rows.Next() {
		var e FileContextEntry
		if err := rows.Scan(&e.ID, &e.ProjectID, &e.FilePath, &e.ChatID, &e.Decision, &e.CreatedAt); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}
