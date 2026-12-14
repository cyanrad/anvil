package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// BranchChat copies a thread through messageID (inclusive) without sharing live session state.
func (s *Store) BranchChat(chatID, messageID string) (ChatSummary, error) {
	if strings.TrimSpace(chatID) == "" || strings.TrimSpace(messageID) == "" {
		return ChatSummary{}, fmt.Errorf("%w: chat and message IDs are required", ErrInvalidInput)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return ChatSummary{}, err
	}
	defer tx.Rollback()

	// Keep the complete original title after the prefix, including for a 25-rune title.
	now := nowUTC()
	branch, err := scanChatSummary(tx.QueryRow(`
		INSERT INTO chats (id, project_id, title, provider_id, model_id, effort, work_dir, title_locked, created_at, updated_at)
		SELECT ?, project_id, '(Copy) ' || title, provider_id, model_id, effort, work_dir, 1, ?, ?
		FROM chats WHERE id = ?
		RETURNING id, project_id, conversation_id, title, provider_id, model_id, effort, work_dir, pinned, created_at, updated_at`,
		newID(), now, now, chatID))
	if errors.Is(err, sql.ErrNoRows) {
		return ChatSummary{}, fmt.Errorf("%w: chat %s", ErrNotFound, chatID)
	}
	if err != nil {
		return ChatSummary{}, err
	}

	// Match GetChat's ordering, even when timestamps tie. Requiring the cutoff
	// to belong to this chat also rejects stale clicks after an edit/rewind.
	tipID := newID()
	res, err := tx.Exec(`
		INSERT INTO chat_messages (id, chat_id, role, text, thinking, tools_json, parts_json, attachments_json,
		                           provider_id, model_name, effort, duration_seconds, error, created_at)
		SELECT CASE WHEN m.id = tip.id THEN ? ELSE lower(hex(randomblob(16))) END, ?,
		       m.role, m.text, m.thinking, m.tools_json, m.parts_json, m.attachments_json,
		       m.provider_id, m.model_name, m.effort, m.duration_seconds, m.error, m.created_at
		FROM chat_messages m JOIN chat_messages tip ON tip.chat_id = m.chat_id
		WHERE m.chat_id = ? AND tip.id = ? AND (m.created_at, m.rowid) <= (tip.created_at, tip.rowid)
		ORDER BY m.created_at, m.rowid`, tipID, branch.ID, chatID, messageID)
	if err != nil {
		return ChatSummary{}, err
	}
	if err := requireAffected(res, "chat message", messageID); err != nil {
		return ChatSummary{}, err
	}

	// Ticket links can be added during a reply, after its placeholder was
	// created. Keep links before the first omitted message, not later turns.
	if _, err := tx.Exec(`
		INSERT INTO chat_tickets (chat_id, ticket_id, created_at)
		SELECT ?, ticket_id, created_at FROM chat_tickets WHERE chat_id = ? AND created_at < COALESCE((
			SELECT m.created_at FROM chat_messages m JOIN chat_messages tip ON tip.chat_id = m.chat_id
			WHERE tip.id = ? AND (m.created_at, m.rowid) > (tip.created_at, tip.rowid)
			ORDER BY m.created_at, m.rowid LIMIT 1
		), ?) ORDER BY created_at, rowid`, branch.ID, chatID, messageID, now); err != nil {
		return ChatSummary{}, err
	}

	// This is only a fork point, never a resumable session for the copy.
	if _, err := tx.Exec(`
		INSERT INTO claude_message_points (message_id, session_id, message_uuid, work_dir, copied)
		SELECT ?, session_id, message_uuid, work_dir, 1 FROM claude_message_points WHERE message_id = ?`,
		tipID, messageID); err != nil {
		return ChatSummary{}, err
	}
	if _, err := tx.Exec(`UPDATE projects SET updated_at = ? WHERE id = ?`, now, branch.ProjectID); err != nil {
		return ChatSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		return ChatSummary{}, err
	}
	return branch, nil
}

// SaveClaudePoint records the native boundary of a completed top-level reply.
func SaveClaudePoint(s *Store, messageID, sessionID, messageUUID, workDir string) error {
	_, err := s.db.Exec(`INSERT INTO claude_message_points (message_id, session_id, message_uuid, work_dir)
		VALUES (?, ?, ?, ?)`, messageID, sessionID, messageUUID, workDir)
	return err
}

// ClaudeForkPoint is usable only while the copied message is still the last
// message and the CLI is running in the same directory as the original.
func ClaudeForkPoint(s *Store, chatID, workDir string) (sessionID, messageUUID string) {
	err := s.db.QueryRow(`
		SELECT session_id, message_uuid FROM claude_message_points
		WHERE copied = 1 AND work_dir = ? AND message_id = (
			SELECT id FROM chat_messages WHERE chat_id = ? ORDER BY created_at DESC, rowid DESC LIMIT 1
		)`, workDir, chatID).Scan(&sessionID, &messageUUID)
	if err != nil {
		return "", ""
	}
	return sessionID, messageUUID
}
