package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// MaxChatTitleRunes matches the rename limit in ChatHistoryPanel.svelte.
const MaxChatTitleRunes = 25

// migrateChatsIfNeeded adds newer columns to an existing chats table in place.
func migrateChatsIfNeeded(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(chats)`)
	if err != nil {
		return err
	}
	defer rows.Close()

	hasPinned := false
	hasTitleLocked := false
	hasWorkDir := false
	for rows.Next() {
		var (
			cid        int
			name, ctyp string
			notNull    int
			dflt       sql.NullString
			pk         int
		)
		if err := rows.Scan(&cid, &name, &ctyp, &notNull, &dflt, &pk); err != nil {
			return err
		}
		switch name {
		case "pinned":
			hasPinned = true
		case "title_locked":
			hasTitleLocked = true
		case "work_dir":
			hasWorkDir = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !hasPinned {
		if _, err := db.Exec(`ALTER TABLE chats ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	if !hasTitleLocked {
		if _, err := db.Exec(`ALTER TABLE chats ADD COLUMN title_locked INTEGER NOT NULL DEFAULT 0`); err != nil {
			return err
		}
	}
	if !hasWorkDir {
		if _, err := db.Exec(`ALTER TABLE chats ADD COLUMN work_dir TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	return migrateChatMessagesIfNeeded(db)
}

// migrateChatMessagesIfNeeded adds newer columns to chat_messages and chat_queued_messages in place.
func migrateChatMessagesIfNeeded(db *sql.DB) error {
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('chat_messages') WHERE name = 'parts_json'`,
	).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err := db.Exec(`ALTER TABLE chat_messages ADD COLUMN parts_json TEXT NOT NULL DEFAULT '[]'`); err != nil {
			return err
		}
	}

	if err := db.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('chat_messages') WHERE name = 'attachments_json'`,
	).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err := db.Exec(`ALTER TABLE chat_messages ADD COLUMN attachments_json TEXT NOT NULL DEFAULT '[]'`); err != nil {
			return err
		}
	}

	if err := db.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('chat_queued_messages') WHERE name = 'attachments_json'`,
	).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err := db.Exec(`ALTER TABLE chat_queued_messages ADD COLUMN attachments_json TEXT NOT NULL DEFAULT '[]'`); err != nil {
			return err
		}
	}

	if err := db.QueryRow(
		`SELECT COUNT(*) FROM pragma_table_info('chat_messages') WHERE name = 'summary'`,
	).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		if _, err := db.Exec(`ALTER TABLE chat_messages ADD COLUMN summary TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	return nil
}

// CreateChat starts a new persisted chat session under projectID and bumps project recency.
func (s *Store) CreateChat(projectID, title, providerID, modelID, effort string) (ChatSummary, error) {
	if err := s.ensureProjectExists(projectID); err != nil {
		return ChatSummary{}, err
	}

	cleanTitle := deriveChatTitle(title)
	now := nowUTC()
	c := ChatSummary{
		ID:         newID(),
		ProjectID:  projectID,
		Title:      cleanTitle,
		ProviderID: providerID,
		ModelID:    modelID,
		Effort:     effort,
		Pinned:     false,
		CreatedAt:  now,
		UpdatedAt:  now,
	}

	_, err := s.db.Exec(
		`INSERT INTO chats (id, project_id, conversation_id, title, provider_id, model_id, effort, pinned, title_locked, created_at, updated_at)
		 VALUES (?, ?, '', ?, ?, ?, ?, 0, 0, ?, ?)`,
		c.ID, c.ProjectID, c.Title, c.ProviderID, c.ModelID, c.Effort, c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		return ChatSummary{}, err
	}
	_, _ = s.db.Exec(`UPDATE projects SET updated_at = ? WHERE id = ?`, now, projectID)
	return c, nil
}

// UpdateChatSession updates the CLI conversation ID, last-used model settings, and activity timestamps.
func (s *Store) UpdateChatSession(chatID, conversationID, providerID, modelID, effort string) error {
	now := nowUTC()
	res, err := s.db.Exec(
		`UPDATE chats
		 SET conversation_id = CASE WHEN ? != '' THEN ? ELSE conversation_id END,
		     provider_id = CASE WHEN ? != '' THEN ? ELSE provider_id END,
		     model_id = CASE WHEN ? != '' THEN ? ELSE model_id END,
		     effort = CASE WHEN ? != '' THEN ? ELSE effort END,
		     updated_at = ?
		 WHERE id = ?`,
		conversationID, conversationID,
		providerID, providerID,
		modelID, modelID,
		effort, effort,
		now, chatID,
	)
	if err != nil {
		return err
	}
	if err := requireAffected(res, "chat", chatID); err != nil {
		return err
	}
	_, _ = s.db.Exec(
		`UPDATE projects SET updated_at = ? WHERE id = (SELECT project_id FROM chats WHERE id = ?)`,
		now, chatID,
	)
	return nil
}

// SetChatPinned toggles a chat's pinned state without changing its chronological updated_at timestamp.
func (s *Store) SetChatPinned(chatID string, pinned bool) (ChatSummary, error) {
	flag := 0
	if pinned {
		flag = 1
	}
	res, err := s.db.Exec(`UPDATE chats SET pinned = ? WHERE id = ?`, flag, chatID)
	if err != nil {
		return ChatSummary{}, err
	}
	if err := requireAffected(res, "chat", chatID); err != nil {
		return ChatSummary{}, err
	}
	detail, err := s.GetChat(chatID)
	if err != nil {
		return ChatSummary{}, err
	}
	return detail.Chat, nil
}

// RenameChat manually renames a chat, clamps its length, and locks it against auto-title overwrites.
func (s *Store) RenameChat(chatID, title string) (ChatSummary, error) {
	clean := ClampChatTitle(title)
	if clean == "" {
		return ChatSummary{}, fmt.Errorf("%w: chat title is required", ErrInvalidInput)
	}
	res, err := s.db.Exec(`UPDATE chats SET title = ?, title_locked = 1 WHERE id = ?`, clean, chatID)
	if err != nil {
		return ChatSummary{}, err
	}
	if err := requireAffected(res, "chat", chatID); err != nil {
		return ChatSummary{}, err
	}
	detail, err := s.GetChat(chatID)
	if err != nil {
		return ChatSummary{}, err
	}
	return detail.Chat, nil
}

// SetAutoChatTitle applies an AI-generated title only if the user has not manually renamed the chat.
func (s *Store) SetAutoChatTitle(chatID, title string) (bool, string, error) {
	clean := ClampChatTitle(title)
	if clean == "" {
		return false, "", nil
	}
	res, err := s.db.Exec(`UPDATE chats SET title = ? WHERE id = ? AND title_locked = 0`, clean, chatID)
	if err != nil {
		return false, "", err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, "", err
	}
	return n > 0, clean, nil
}

// Only a newer user message supersedes a turn, not its streaming assistant reply.
// Recheck at write time to also catch rewinds and manual renames.
const titleTurnCondition = `id = ? AND title_locked = 0 AND ? = (
	SELECT id FROM chat_messages WHERE chat_id = chats.id AND role = 'user'
	ORDER BY created_at DESC, rowid DESC LIMIT 1
)`

func CanTitleTurn(s *Store, chatID, messageID string) bool {
	var eligible bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM chats WHERE `+titleTurnCondition+`)`,
		chatID, messageID).Scan(&eligible)
	return err == nil && eligible
}

func SetTurnTitle(s *Store, chatID, messageID, title string) bool {
	clean := ClampChatTitle(title)
	if clean == "" {
		return false
	}
	res, err := s.db.Exec(`UPDATE chats SET title = ? WHERE `+titleTurnCondition+` AND title <> ?`,
		clean, chatID, messageID, clean)
	if err != nil {
		return false
	}
	n, err := res.RowsAffected()
	return err == nil && n == 1
}

// SetMessageSummary persists a concise summary title on a specific user message for thread traversal.
func SetMessageSummary(s *Store, chatID, messageID, summary string) bool {
	clean := ClampChatTitle(summary)
	if clean == "" || strings.TrimSpace(chatID) == "" || strings.TrimSpace(messageID) == "" {
		return false
	}
	res, err := s.db.Exec(
		`UPDATE chat_messages SET summary = ? WHERE id = ? AND chat_id = ? AND role = 'user' AND summary <> ?`,
		clean, messageID, chatID, clean,
	)
	if err != nil {
		return false
	}
	n, err := res.RowsAffected()
	return err == nil && n == 1
}

// DeleteChat removes a chat session and cascades its messages.
func (s *Store) DeleteChat(chatID string) error {
	res, err := s.db.Exec(`DELETE FROM chats WHERE id = ?`, chatID)
	if err != nil {
		return err
	}
	return requireAffected(res, "chat", chatID)
}

// RewindChatMessages keeps only the first keepCount chronological messages in chatID,
// removes all subsequent messages and any approvals queued after the rewind point,
// and resets provider conversation state so the next turn hands off cleanly from the kept prefix.
func (s *Store) RewindChatMessages(chatID string, keepCount int) error {
	if strings.TrimSpace(chatID) == "" {
		return fmt.Errorf("%w: chat id is required", ErrInvalidInput)
	}
	if keepCount < 0 {
		return fmt.Errorf("%w: keepCount must be non-negative", ErrInvalidInput)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM chats WHERE id = ?`, chatID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return fmt.Errorf("%w: chat %s", ErrNotFound, chatID)
	}

	rows, err := tx.Query(
		`SELECT id, created_at FROM chat_messages WHERE chat_id = ? ORDER BY created_at ASC, rowid ASC`,
		chatID,
	)
	if err != nil {
		return err
	}
	type msgRef struct {
		id        string
		createdAt string
	}
	var all []msgRef
	for rows.Next() {
		var m msgRef
		if err := rows.Scan(&m.id, &m.createdAt); err != nil {
			rows.Close()
			return err
		}
		all = append(all, m)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if keepCount < len(all) {
		firstDeletedAt := all[keepCount].createdAt
		for _, m := range all[keepCount:] {
			if _, err := tx.Exec(`DELETE FROM chat_messages WHERE id = ?`, m.id); err != nil {
				return err
			}
		}
		if firstDeletedAt != "" {
			if _, err := tx.Exec(
				`DELETE FROM pending_approvals WHERE chat_id = ? AND created_at >= ?`,
				chatID, firstDeletedAt,
			); err != nil {
				return err
			}
		}
	}

	if _, err := tx.Exec(`DELETE FROM chat_provider_sessions WHERE chat_id = ?`, chatID); err != nil {
		return err
	}
	if _, err := tx.Exec(
		`UPDATE chats SET conversation_id = '', updated_at = ? WHERE id = ?`,
		nowUTC(), chatID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// AppendChatMessage persists one user or assistant message in a chat session.
func (s *Store) AppendChatMessage(msg ChatMessageRecord) (ChatMessageRecord, error) {
	if strings.TrimSpace(msg.ChatID) == "" {
		return ChatMessageRecord{}, fmt.Errorf("%w: chat id is required", ErrInvalidInput)
	}
	if msg.Role != "user" && msg.Role != "assistant" {
		return ChatMessageRecord{}, fmt.Errorf("%w: invalid chat role %q", ErrInvalidInput, msg.Role)
	}
	if msg.ID == "" {
		msg.ID = newID()
	}
	if msg.ToolsJSON == "" {
		msg.ToolsJSON = "[]"
	}
	if msg.PartsJSON == "" {
		msg.PartsJSON = "[]"
	}
	if msg.AttachmentsJSON == "" {
		msg.AttachmentsJSON = "[]"
	}
	if msg.CreatedAt == "" {
		msg.CreatedAt = nowUTC()
	}

	_, err := s.db.Exec(
		`INSERT INTO chat_messages (
			id, chat_id, role, text, summary, thinking, tools_json, parts_json, attachments_json,
			provider_id, model_name, effort, duration_seconds, error, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		msg.ID, msg.ChatID, msg.Role, msg.Text, ClampChatTitle(msg.Summary), msg.Thinking, msg.ToolsJSON, msg.PartsJSON, msg.AttachmentsJSON,
		msg.ProviderID, msg.ModelName, msg.Effort, msg.DurationSeconds, msg.Error, msg.CreatedAt,
	)
	if err != nil {
		return ChatMessageRecord{}, mapConstraintError(err)
	}
	_, _ = s.db.Exec(`UPDATE chats SET updated_at = ? WHERE id = ?`, msg.CreatedAt, msg.ChatID)
	_, _ = s.db.Exec(
		`UPDATE projects SET updated_at = ? WHERE id = (SELECT project_id FROM chats WHERE id = ?)`,
		msg.CreatedAt, msg.ChatID,
	)
	return msg, nil
}

// UpdateChatMessage overwrites the streamed content of an existing message so in-progress runs survive restarts.
func (s *Store) UpdateChatMessage(msg ChatMessageRecord) error {
	if msg.ToolsJSON == "" {
		msg.ToolsJSON = "[]"
	}
	if msg.PartsJSON == "" {
		msg.PartsJSON = "[]"
	}
	res, err := s.db.Exec(
		`UPDATE chat_messages
		 SET text = ?, thinking = ?, tools_json = ?, parts_json = ?, duration_seconds = ?, error = ?,
		     attachments_json = COALESCE(NULLIF(?, ''), attachments_json)
		 WHERE id = ?`,
		msg.Text, msg.Thinking, msg.ToolsJSON, msg.PartsJSON, msg.DurationSeconds, msg.Error, msg.AttachmentsJSON, msg.ID,
	)
	if err != nil {
		return err
	}
	return requireAffected(res, "chat message", msg.ID)
}

// SetChatWorkDir binds a chat session to a specific working directory (e.g. a git worktree).
// When the directory changes, native CLI provider sessions are cleared so the next turn hands off cleanly
// into the new working directory instead of resuming a CLI session bound to the old folder.
func (s *Store) SetChatWorkDir(chatID, workDir string) (ChatSummary, error) {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return ChatSummary{}, fmt.Errorf("%w: chat id is required", ErrInvalidInput)
	}
	cleanDir := strings.TrimSpace(workDir)

	var prevDir string
	err := s.db.QueryRow(`SELECT work_dir FROM chats WHERE id = ?`, chatID).Scan(&prevDir)
	if errors.Is(err, sql.ErrNoRows) {
		return ChatSummary{}, fmt.Errorf("%w: chat %s", ErrNotFound, chatID)
	}
	if err != nil {
		return ChatSummary{}, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return ChatSummary{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`UPDATE chats SET work_dir = ? WHERE id = ?`, cleanDir, chatID); err != nil {
		return ChatSummary{}, err
	}
	if !strings.EqualFold(strings.TrimSpace(prevDir), cleanDir) {
		if _, err := tx.Exec(`DELETE FROM chat_provider_sessions WHERE chat_id = ?`, chatID); err != nil {
			return ChatSummary{}, err
		}
		if _, err := tx.Exec(`UPDATE chats SET conversation_id = '' WHERE id = ?`, chatID); err != nil {
			return ChatSummary{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ChatSummary{}, err
	}
	return LookupChatSummary(s, chatID)
}

// LookupChatSummary reads only the chat row, without hydrating its transcript.
func LookupChatSummary(s *Store, chatID string) (ChatSummary, error) {
	c, err := scanChatSummary(s.db.QueryRow(
		`SELECT id, project_id, conversation_id, title, provider_id, model_id, effort, work_dir, pinned, created_at, updated_at
		 FROM chats WHERE id = ?`,
		chatID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return ChatSummary{}, fmt.Errorf("%w: chat %s", ErrNotFound, chatID)
	}
	return c, err
}

// GetChat returns a chat session and all of its messages in chronological order.
func (s *Store) GetChat(chatID string) (ChatDetail, error) {
	c, err := LookupChatSummary(s, chatID)
	if err != nil {
		return ChatDetail{}, err
	}

	rows, err := s.db.Query(
		`SELECT id, chat_id, role, text, summary, thinking, tools_json, parts_json, attachments_json,
		        provider_id, model_name, effort, duration_seconds, error, created_at
		 FROM chat_messages
		 WHERE chat_id = ?
		 ORDER BY created_at ASC, rowid ASC`,
		chatID,
	)
	if err != nil {
		return ChatDetail{}, err
	}
	defer rows.Close()

	msgs := make([]ChatMessageRecord, 0)
	for rows.Next() {
		var m ChatMessageRecord
		if err := rows.Scan(
			&m.ID, &m.ChatID, &m.Role, &m.Text, &m.Summary, &m.Thinking, &m.ToolsJSON, &m.PartsJSON, &m.AttachmentsJSON,
			&m.ProviderID, &m.ModelName, &m.Effort, &m.DurationSeconds, &m.Error, &m.CreatedAt,
		); err != nil {
			return ChatDetail{}, err
		}
		msgs = append(msgs, m)
	}
	if err := rows.Err(); err != nil {
		return ChatDetail{}, err
	}

	approvals, err := s.ListChatPendingApprovals(chatID)
	if err != nil {
		return ChatDetail{}, err
	}

	referenced, err := s.ListChatTickets(chatID)
	if err != nil {
		return ChatDetail{}, err
	}

	queued, err := s.ListChatQueuedMessages(chatID)
	if err != nil {
		return ChatDetail{}, err
	}

	return ChatDetail{
		Chat:              c,
		Messages:          msgs,
		PendingApprovals:  approvals,
		ReferencedTickets: referenced,
		QueuedMessages:    queued,
	}, nil
}

// ListChatQueuedMessages returns persisted follow-up prompts queued for a chat in FIFO order.
func (s *Store) ListChatQueuedMessages(chatID string) ([]QueuedMessageRecord, error) {
	rows, err := s.db.Query(
		`SELECT id, chat_id, text, ticket_ids_json, attachments_json, provider_id, model_id, model_name, effort, created_at
		 FROM chat_queued_messages
		 WHERE chat_id = ?
		 ORDER BY position ASC, rowid ASC`,
		chatID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]QueuedMessageRecord, 0)
	for rows.Next() {
		var rec QueuedMessageRecord
		var ticketIDsJSON string
		var attachmentsJSON string
		if err := rows.Scan(
			&rec.ID, &rec.ChatID, &rec.Text, &ticketIDsJSON, &attachmentsJSON,
			&rec.ProviderID, &rec.ModelID, &rec.ModelName, &rec.Effort, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(ticketIDsJSON), &rec.TicketIDs); err != nil || rec.TicketIDs == nil {
			rec.TicketIDs = []string{}
		}
		if err := json.Unmarshal([]byte(attachmentsJSON), &rec.Attachments); err != nil || rec.Attachments == nil {
			rec.Attachments = []ChatAttachment{}
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ReplaceChatQueuedMessages atomically persists the ordered follow-up queue for a chat.
func (s *Store) ReplaceChatQueuedMessages(chatID string, items []QueuedMessageRecord) error {
	chatID = strings.TrimSpace(chatID)
	if chatID == "" {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM chat_queued_messages WHERE chat_id = ?`, chatID); err != nil {
		return err
	}

	now := nowUTC()
	for i, item := range items {
		text := strings.TrimSpace(item.Text)
		if text == "" && len(item.Attachments) == 0 {
			continue
		}
		id := strings.TrimSpace(item.ID)
		if id == "" {
			id = newID()
		}
		ticketIDs := item.TicketIDs
		if ticketIDs == nil {
			ticketIDs = []string{}
		}
		ticketIDsBytes, err := json.Marshal(ticketIDs)
		if err != nil {
			return err
		}
		attachments := item.Attachments
		if attachments == nil {
			attachments = []ChatAttachment{}
		}
		attachmentsBytes, err := json.Marshal(attachments)
		if err != nil {
			return err
		}
		createdAt := strings.TrimSpace(item.CreatedAt)
		if createdAt == "" {
			createdAt = now
		}
		if _, err := tx.Exec(
			`INSERT INTO chat_queued_messages
			 (id, chat_id, position, text, ticket_ids_json, attachments_json, provider_id, model_id, model_name, effort, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, chatID, i, text, string(ticketIDsBytes), string(attachmentsBytes),
			item.ProviderID, item.ModelID, item.ModelName, item.Effort, createdAt,
		); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// AddChatTicket links a ticket to a chat session idempotently so the chat panel can display referenced tickets.
func (s *Store) AddChatTicket(chatID, ticketID string) error {
	chatID = strings.TrimSpace(chatID)
	ticketID = strings.TrimSpace(ticketID)
	if chatID == "" || ticketID == "" {
		return nil
	}
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO chat_tickets (chat_id, ticket_id, created_at) VALUES (?, ?, ?)`,
		chatID, ticketID, nowUTC(),
	)
	return err
}

// ListChatTickets returns all existing tickets referenced in a chat session, combining explicit
// chat_tickets links with any @<Title> mentions found in prior user messages (so older chats work too).
func (s *Store) ListChatTickets(chatID string) ([]Ticket, error) {
	linked, err := s.queryTickets(
		`SELECT t.id, t.project_id, t.parent_id, t.title, t.status, t.importance, t.urgency,
		        t.description, t.documentation, t.context, t.created_at, t.updated_at, t.closed_at, t.images_json
		 FROM chat_tickets ct
		 JOIN tickets t ON t.id = ct.ticket_id
		 WHERE ct.chat_id = ?
		 ORDER BY ct.created_at ASC, ct.rowid ASC`,
		chatID,
	)
	if err != nil {
		return nil, err
	}

	var projectID string
	err = s.db.QueryRow(`SELECT project_id FROM chats WHERE id = ?`, chatID).Scan(&projectID)
	if errors.Is(err, sql.ErrNoRows) {
		return linked, nil
	}
	if err != nil {
		return nil, err
	}

	projectTickets, err := s.ListProjectTickets(projectID)
	if err != nil || len(projectTickets) == 0 {
		return linked, nil
	}

	msgRows, err := s.db.Query(
		`SELECT text FROM chat_messages WHERE chat_id = ? AND role = 'user' ORDER BY created_at ASC, rowid ASC`,
		chatID,
	)
	if err != nil {
		return linked, nil
	}
	defer msgRows.Close()

	seen := make(map[string]struct{}, len(linked))
	out := make([]Ticket, 0, len(linked))
	for _, t := range linked {
		seen[t.ID] = struct{}{}
		out = append(out, t)
	}

	for msgRows.Next() {
		var text string
		if err := msgRows.Scan(&text); err != nil {
			continue
		}
		if !strings.Contains(text, "@") {
			continue
		}
		lower := strings.ToLower(text)
		for _, t := range projectTickets {
			if _, ok := seen[t.ID]; ok {
				continue
			}
			titleLower := strings.ToLower(strings.TrimSpace(t.Title))
			if titleLower == "" {
				continue
			}
			if strings.Contains(lower, `@"`+titleLower+`"`) || strings.Contains(lower, "@"+titleLower) {
				seen[t.ID] = struct{}{}
				out = append(out, t)
			}
		}
	}

	return out, nil
}

// CurrentProviderConversation returns a native session only if it already covers
// the newest message. Check both in one snapshot, using GetChat's ordering.
func CurrentProviderConversation(s *Store, chatID, providerID string) string {
	var id string
	err := s.db.QueryRow(
		`SELECT conversation_id FROM chat_provider_sessions
		 WHERE chat_id = ? AND provider_id = ? AND last_message_id = (
		   SELECT id FROM chat_messages WHERE chat_id = ?
		   ORDER BY created_at DESC, rowid DESC LIMIT 1
		 )`, chatID, providerID, chatID,
	).Scan(&id)
	if err != nil {
		return "" // No match or unavailable: fall back to normal handoff resolution.
	}
	return strings.TrimSpace(id)
}

// GetChatProviderSession returns the stored native CLI session for a specific provider inside a chat.
func (s *Store) GetChatProviderSession(chatID, providerID string) (ChatProviderSession, bool, error) {
	var sess ChatProviderSession
	err := s.db.QueryRow(
		`SELECT chat_id, provider_id, conversation_id, last_message_id, updated_at
		 FROM chat_provider_sessions
		 WHERE chat_id = ? AND provider_id = ?`,
		chatID, providerID,
	).Scan(&sess.ChatID, &sess.ProviderID, &sess.ConversationID, &sess.LastMessageID, &sess.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ChatProviderSession{}, false, nil
	}
	if err != nil {
		return ChatProviderSession{}, false, err
	}
	return sess, true, nil
}

// UpsertChatProviderSession records the provider's native CLI conversation ID and latest message ID in a chat.
func (s *Store) UpsertChatProviderSession(chatID, providerID, conversationID, lastMessageID string) error {
	chatID = strings.TrimSpace(chatID)
	providerID = strings.TrimSpace(providerID)
	if chatID == "" || providerID == "" {
		return nil
	}
	now := nowUTC()
	_, err := s.db.Exec(
		`INSERT INTO chat_provider_sessions (chat_id, provider_id, conversation_id, last_message_id, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(chat_id, provider_id) DO UPDATE SET
		   conversation_id = CASE WHEN excluded.conversation_id != '' THEN excluded.conversation_id ELSE chat_provider_sessions.conversation_id END,
		   last_message_id = CASE WHEN excluded.last_message_id != '' THEN excluded.last_message_id ELSE chat_provider_sessions.last_message_id END,
		   updated_at = excluded.updated_at`,
		chatID, providerID, strings.TrimSpace(conversationID), strings.TrimSpace(lastMessageID), now,
	)
	return err
}

// ListGlobalChatHistory returns projects ordered by most recent activity.
// Each project includes all pinned chats first, followed by up to limitPerProject unpinned recent chats.
func (s *Store) ListGlobalChatHistory(limitPerProject int) ([]ProjectChatGroup, error) {
	if limitPerProject <= 0 {
		limitPerProject = 5
	}

	projRows, err := s.db.Query(
		`SELECT p.id, p.name,
		        COUNT(c.id) AS total_chats,
		        COALESCE(SUM(CASE WHEN c.pinned = 0 THEN 1 ELSE 0 END), 0) AS unpinned_count
		 FROM projects p
		 LEFT JOIN chats c ON c.project_id = p.id
		 GROUP BY p.id
		 ORDER BY MAX(COALESCE(c.updated_at, p.updated_at)) DESC, p.created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer projRows.Close()

	groups := make([]ProjectChatGroup, 0)
	for projRows.Next() {
		var g ProjectChatGroup
		if err := projRows.Scan(&g.ProjectID, &g.ProjectName, &g.TotalChats, &g.UnpinnedCount); err != nil {
			return nil, err
		}
		g.Chats = make([]ChatSummary, 0)
		groups = append(groups, g)
	}
	if err := projRows.Err(); err != nil {
		return nil, err
	}

	for i := range groups {
		pinned, err := s.queryProjectChats(groups[i].ProjectID, true, 0)
		if err != nil {
			return nil, err
		}
		recent, err := s.queryProjectChats(groups[i].ProjectID, false, limitPerProject)
		if err != nil {
			return nil, err
		}
		groups[i].Chats = append(pinned, recent...)
	}

	return groups, nil
}

// ListProjectChats returns all chat sessions for a project, pinned first then unpinned, ordered by most recent activity.
func (s *Store) ListProjectChats(projectID string) ([]ChatSummary, error) {
	pinned, err := s.queryProjectChats(projectID, true, 0)
	if err != nil {
		return nil, err
	}
	unpinned, err := s.queryProjectChats(projectID, false, 0)
	if err != nil {
		return nil, err
	}
	return append(pinned, unpinned...), nil
}

func (s *Store) queryProjectChats(projectID string, pinned bool, limit int) ([]ChatSummary, error) {
	flag := 0
	if pinned {
		flag = 1
	}
	var (
		rows *sql.Rows
		err  error
	)
	if limit > 0 {
		rows, err = s.db.Query(
			`SELECT id, project_id, conversation_id, title, provider_id, model_id, effort, work_dir, pinned, created_at, updated_at
			 FROM chats
			 WHERE project_id = ? AND pinned = ?
			 ORDER BY updated_at DESC, created_at DESC
			 LIMIT ?`,
			projectID, flag, limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT id, project_id, conversation_id, title, provider_id, model_id, effort, work_dir, pinned, created_at, updated_at
			 FROM chats
			 WHERE project_id = ? AND pinned = ?
			 ORDER BY updated_at DESC, created_at DESC`,
			projectID, flag,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	chats := make([]ChatSummary, 0)
	for rows.Next() {
		c, err := scanChatSummary(rows)
		if err != nil {
			return nil, err
		}
		chats = append(chats, c)
	}
	return chats, rows.Err()
}

func scanChatSummary(sc scanner) (ChatSummary, error) {
	var (
		c      ChatSummary
		pinned int
	)
	err := sc.Scan(
		&c.ID, &c.ProjectID, &c.ConversationID, &c.Title,
		&c.ProviderID, &c.ModelID, &c.Effort, &c.WorkDir, &pinned, &c.CreatedAt, &c.UpdatedAt,
	)
	c.Pinned = pinned != 0
	return c, err
}

// ClampChatTitle normalizes single-line whitespace, strips wrapping quotes/markdown, and caps length to MaxChatTitleRunes.
func ClampChatTitle(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if idx := strings.IndexAny(trimmed, "\r\n"); idx >= 0 {
		trimmed = strings.TrimSpace(trimmed[:idx])
	}
	trimmed = strings.TrimLeft(trimmed, "#*-• \t")
	trimmed = strings.Trim(trimmed, "\"'`")
	trimmed = strings.TrimRight(trimmed, ".!?:;…")
	trimmed = strings.Join(strings.Fields(trimmed), " ")
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	if len(runes) <= MaxChatTitleRunes {
		return trimmed
	}
	return strings.TrimRight(string(runes[:MaxChatTitleRunes]), " .!?:;…")
}

func deriveChatTitle(raw string) string {
	if clean := ClampChatTitle(raw); clean != "" {
		return clean
	}
	return "Untitled chat"
}

// ListAllChats returns lightweight thread headers across all projects ordered by most recent activity.
// Intended for the Ctrl+O thread quick switcher (title & metadata only, never message content).
func (s *Store) ListAllChats() ([]ChatSwitchItem, error) {
	rows, err := s.db.Query(
		`SELECT c.id, c.project_id, p.name, c.title, c.provider_id, c.pinned, c.updated_at
		 FROM chats c
		 JOIN projects p ON p.id = c.project_id
		 ORDER BY c.updated_at DESC, c.created_at DESC, c.rowid DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ChatSwitchItem, 0)
	for rows.Next() {
		var (
			item   ChatSwitchItem
			pinned int
		)
		if err := rows.Scan(
			&item.ID, &item.ProjectID, &item.ProjectName, &item.Title,
			&item.ProviderID, &pinned, &item.UpdatedAt,
		); err != nil {
			return nil, err
		}
		item.Pinned = pinned != 0
		out = append(out, item)
	}
	return out, rows.Err()
}

// SearchChatContent searches visible message content across all chat threads,
// excluding tool calls and thinking tokens. Results are ordered most recent first.
func (s *Store) SearchChatContent(query string, limit int) ([]ChatContentSearchHit, error) {
	cleanQuery := normalizeSearchWhitespace(query)
	if cleanQuery == "" {
		return []ChatContentSearchHit{}, nil
	}
	if limit <= 0 {
		limit = 60
	} else if limit > 200 {
		limit = 200
	}

	var (
		rows *sql.Rows
		err  error
	)
	if isASCII(cleanQuery) && !strings.Contains(cleanQuery, " ") {
		likePattern := "%" + escapeSQLLike(strings.ToLower(cleanQuery)) + "%"
		rows, err = s.db.Query(
			`SELECT m.id, m.chat_id, m.role, m.text, m.parts_json, m.created_at,
			        c.title, c.project_id, c.updated_at, p.name
			 FROM chat_messages m
			 JOIN chats c ON c.id = m.chat_id
			 JOIN projects p ON p.id = c.project_id
			 WHERE (m.text != '' AND LOWER(m.text) LIKE ? ESCAPE '\')
			    OR (m.role = 'assistant' AND m.parts_json != '' AND m.parts_json != '[]' AND LOWER(m.parts_json) LIKE ? ESCAPE '\')
			 ORDER BY m.created_at DESC, m.rowid DESC`,
			likePattern, likePattern,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT m.id, m.chat_id, m.role, m.text, m.parts_json, m.created_at,
			        c.title, c.project_id, c.updated_at, p.name
			 FROM chat_messages m
			 JOIN chats c ON c.id = m.chat_id
			 JOIN projects p ON p.id = c.project_id
			 WHERE m.text != '' OR (m.role = 'assistant' AND m.parts_json != '' AND m.parts_json != '[]')
			 ORDER BY m.created_at DESC, m.rowid DESC`,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hits := make([]ChatContentSearchHit, 0)
	for rows.Next() {
		var (
			msgID, chatID, role, text, partsJSON, createdAt string
			chatTitle, projectID, updatedAt, projectName    string
		)
		if err := rows.Scan(
			&msgID, &chatID, &role, &text, &partsJSON, &createdAt,
			&chatTitle, &projectID, &updatedAt, &projectName,
		); err != nil {
			return nil, err
		}

		searchable := extractSearchableMessageText(role, text, partsJSON)
		if searchable == "" {
			continue
		}
		snippet, ok := buildSearchSnippet(searchable, cleanQuery)
		if !ok {
			continue
		}

		hits = append(hits, ChatContentSearchHit{
			ChatID:      chatID,
			ChatTitle:   chatTitle,
			ProjectID:   projectID,
			ProjectName: projectName,
			MessageID:   msgID,
			Role:        role,
			Snippet:     snippet,
			CreatedAt:   createdAt,
			UpdatedAt:   updatedAt,
		})
		if len(hits) >= limit {
			break
		}
	}
	return hits, rows.Err()
}

type searchablePart struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// extractSearchableMessageText returns only user prompts and assistant prose text parts,
// strictly excluding thinking tokens, tool calls, checklists, and structured payloads.
func extractSearchableMessageText(role, text, partsJSON string) string {
	if role == "user" {
		return text
	}
	if role != "assistant" {
		return ""
	}
	trimmedParts := strings.TrimSpace(partsJSON)
	if trimmedParts != "" && trimmedParts != "[]" {
		var parts []searchablePart
		if err := json.Unmarshal([]byte(trimmedParts), &parts); err == nil && len(parts) > 0 {
			var chunks []string
			for _, p := range parts {
				if p.Kind == "text" && strings.TrimSpace(p.Text) != "" {
					chunks = append(chunks, p.Text)
				}
			}
			return strings.Join(chunks, "\n")
		}
	}
	return text
}

func normalizeSearchWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > unicode.MaxASCII {
			return false
		}
	}
	return true
}

func escapeSQLLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

func buildSearchSnippet(content, cleanQuery string) (string, bool) {
	normalized := normalizeSearchWhitespace(content)
	if normalized == "" || cleanQuery == "" {
		return "", false
	}
	lowerNorm := strings.ToLower(normalized)
	lowerQuery := strings.ToLower(cleanQuery)
	byteIdx := strings.Index(lowerNorm, lowerQuery)
	if byteIdx < 0 {
		return "", false
	}

	// Map match position to runes so slicing never splits multi-byte UTF-8 characters.
	matchRuneStart := len([]rune(lowerNorm[:byteIdx]))
	matchRuneLen := len([]rune(lowerQuery))
	runes := []rune(normalized)
	if matchRuneStart > len(runes) {
		matchRuneStart = len(runes)
	}

	const beforeContext = 48
	const afterContext = 112

	start := matchRuneStart - beforeContext
	if start < 0 {
		start = 0
	}
	end := matchRuneStart + matchRuneLen + afterContext
	if end > len(runes) {
		end = len(runes)
	}

	// Snap start forward to a word boundary when truncating the leading prefix.
	if start > 0 {
		for i := start; i < matchRuneStart && i-start < 16; i++ {
			if unicode.IsSpace(runes[i]) {
				start = i + 1
				break
			}
		}
	}
	// Snap end backward to a word boundary when truncating the trailing suffix.
	if end < len(runes) {
		matchEnd := matchRuneStart + matchRuneLen
		for i := end; i > matchEnd && end-i < 16; i-- {
			if unicode.IsSpace(runes[i-1]) {
				end = i - 1
				break
			}
		}
	}

	snippet := strings.TrimSpace(string(runes[start:end]))
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet = snippet + "…"
	}
	return snippet, true
}
