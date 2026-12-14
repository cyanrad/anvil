package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Approval actions: ticket moves and deletes, or enabling a capability tool (#Computer, #Image) for a chat.
const (
	ApprovalActionMove   = "move"
	ApprovalActionDelete = "delete"
	ApprovalActionTool   = "tool"
)

const approvalColumns = `id, chat_id, message_id, action, ticket_id, ticket_title, target_status, tool, reason, created_at`

// CreatePendingApproval persists a non-blocking approval prompt for a chat (deduplicating identical pending requests).
func (s *Store) CreatePendingApproval(a PendingApproval) (PendingApproval, error) {
	if strings.TrimSpace(a.ChatID) == "" {
		return PendingApproval{}, fmt.Errorf("%w: chat id is required", ErrInvalidInput)
	}
	switch a.Action {
	case ApprovalActionMove, ApprovalActionDelete:
		if strings.TrimSpace(a.TicketID) == "" {
			return PendingApproval{}, fmt.Errorf("%w: ticket id is required", ErrInvalidInput)
		}
		a.Tool, a.Reason = "", ""
	case ApprovalActionTool:
		if strings.TrimSpace(a.Tool) == "" {
			return PendingApproval{}, fmt.Errorf("%w: tool is required", ErrInvalidInput)
		}
		a.TicketID, a.TicketTitle, a.TargetStatus = "", "", ""
	default:
		return PendingApproval{}, fmt.Errorf("%w: invalid approval action %q", ErrInvalidInput, a.Action)
	}

	// Replace any identical unanswered prompt so retries don't stack duplicates.
	_, _ = s.db.Exec(
		`DELETE FROM pending_approvals WHERE chat_id = ? AND action = ? AND ticket_id = ? AND target_status = ? AND tool = ?`,
		a.ChatID, a.Action, a.TicketID, a.TargetStatus, a.Tool,
	)

	if strings.TrimSpace(a.ID) == "" {
		a.ID = newID()
	}
	if strings.TrimSpace(a.CreatedAt) == "" {
		a.CreatedAt = nowUTC()
	}

	_, err := s.db.Exec(
		`INSERT INTO pending_approvals (`+approvalColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.ChatID, a.MessageID, a.Action, a.TicketID, a.TicketTitle, a.TargetStatus, a.Tool, a.Reason, a.CreatedAt,
	)
	if err != nil {
		return PendingApproval{}, mapConstraintError(err)
	}
	return a, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanApproval(row rowScanner) (PendingApproval, error) {
	var a PendingApproval
	err := row.Scan(&a.ID, &a.ChatID, &a.MessageID, &a.Action, &a.TicketID, &a.TicketTitle, &a.TargetStatus, &a.Tool, &a.Reason, &a.CreatedAt)
	return a, err
}

// GetPendingApproval returns one persisted pending approval by ID.
func (s *Store) GetPendingApproval(id string) (PendingApproval, error) {
	a, err := scanApproval(s.db.QueryRow(`SELECT `+approvalColumns+` FROM pending_approvals WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return PendingApproval{}, fmt.Errorf("%w: pending approval %s", ErrNotFound, id)
	}
	return a, err
}

// ListChatPendingApprovals returns all unanswered approval prompts for chatID in chronological order.
func (s *Store) ListChatPendingApprovals(chatID string) ([]PendingApproval, error) {
	rows, err := s.db.Query(
		`SELECT `+approvalColumns+`
		 FROM pending_approvals
		 WHERE chat_id = ?
		 ORDER BY created_at ASC, rowid ASC`,
		chatID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PendingApproval, 0)
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListAllPendingApprovals returns all unanswered approval prompts across every project/chat, newest first.
func (s *Store) ListAllPendingApprovals() ([]PendingApprovalItem, error) {
	rows, err := s.db.Query(
		`SELECT pa.id, pa.chat_id, COALESCE(c.title, ''), COALESCE(c.project_id, ''), COALESCE(p.name, ''),
		        pa.message_id, pa.action, pa.ticket_id, pa.ticket_title, pa.target_status, pa.tool, pa.reason, pa.created_at
		 FROM pending_approvals pa
		 LEFT JOIN chats c ON c.id = pa.chat_id
		 LEFT JOIN projects p ON p.id = c.project_id
		 ORDER BY pa.created_at DESC, pa.rowid DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PendingApprovalItem, 0)
	for rows.Next() {
		var item PendingApprovalItem
		if err := rows.Scan(
			&item.ID, &item.ChatID, &item.ChatTitle, &item.ProjectID, &item.ProjectName,
			&item.MessageID, &item.Action, &item.TicketID, &item.TicketTitle, &item.TargetStatus,
			&item.Tool, &item.Reason, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// DeletePendingApproval removes an approval prompt once the user has answered it.
func (s *Store) DeletePendingApproval(id string) error {
	_, err := s.db.Exec(`DELETE FROM pending_approvals WHERE id = ?`, id)
	return err
}
