package store

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// ChatAttachmentsDir returns the directory storing image attachments for a project's chats.
func (s *Store) ChatAttachmentsDir(projectID string) string {
	return filepath.Join(s.DataDir(), "chat-attachments", projectID)
}

// SaveChatAttachment decodes a base64 image payload, stores it under ~/.cardivore/chat-attachments/<projectId>/,
// and returns a ChatAttachment record ready to attach to a prompt and render in the UI.
func (s *Store) SaveChatAttachment(projectID, filename, base64Data string) (ChatAttachment, error) {
	if err := s.ensureProjectExists(projectID); err != nil {
		return ChatAttachment{}, err
	}

	raw := strings.TrimSpace(base64Data)
	detectedExt := ""
	mimeType := "image/png"
	if strings.HasPrefix(raw, "data:") {
		if comma := strings.Index(raw, ","); comma >= 0 {
			header := strings.ToLower(raw[:comma])
			switch {
			case strings.Contains(header, "image/png"):
				detectedExt = ".png"
				mimeType = "image/png"
			case strings.Contains(header, "image/jpeg"), strings.Contains(header, "image/jpg"):
				detectedExt = ".jpg"
				mimeType = "image/jpeg"
			case strings.Contains(header, "image/gif"):
				detectedExt = ".gif"
				mimeType = "image/gif"
			case strings.Contains(header, "image/webp"):
				detectedExt = ".webp"
				mimeType = "image/webp"
			case strings.Contains(header, "image/svg"):
				detectedExt = ".svg"
				mimeType = "image/svg+xml"
			case strings.Contains(header, "image/bmp"):
				detectedExt = ".bmp"
				mimeType = "image/bmp"
			}
			raw = raw[comma+1:]
		}
	}

	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return ChatAttachment{}, fmt.Errorf("%w: invalid base64 image data", ErrInvalidInput)
	}
	if len(data) == 0 {
		return ChatAttachment{}, fmt.Errorf("%w: empty image data", ErrInvalidInput)
	}
	if len(data) > 20*1024*1024 {
		return ChatAttachment{}, fmt.Errorf("%w: image exceeds 20MB limit", ErrInvalidInput)
	}

	cleanName := strings.TrimSpace(filepath.Base(filename))
	if cleanName == "" || cleanName == "." || cleanName == "/" {
		cleanName = "image.png"
	}

	ext := strings.ToLower(filepath.Ext(cleanName))
	switch ext {
	case ".png":
		mimeType = "image/png"
	case ".jpg", ".jpeg":
		mimeType = "image/jpeg"
	case ".gif":
		mimeType = "image/gif"
	case ".webp":
		mimeType = "image/webp"
	case ".svg":
		mimeType = "image/svg+xml"
	case ".bmp":
		mimeType = "image/bmp"
	default:
		if detectedExt != "" {
			ext = detectedExt
		} else {
			ext = ".png"
			mimeType = "image/png"
		}
	}

	stem := strings.TrimSuffix(cleanName, filepath.Ext(cleanName))
	stem = strings.Trim(safeAssetName.ReplaceAllString(strings.ToLower(stem), "-"), "-")
	if stem == "" {
		stem = "image"
	}
	if len(stem) > 40 {
		stem = stem[:40]
	}

	id := newID()
	savedName := fmt.Sprintf("%s-%s%s", stem, id[:8], ext)
	dir := s.ChatAttachmentsDir(projectID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ChatAttachment{}, fmt.Errorf("create chat attachments dir: %w", err)
	}
	fullPath := filepath.Join(dir, savedName)
	if err := os.WriteFile(fullPath, data, 0o644); err != nil {
		return ChatAttachment{}, fmt.Errorf("write chat attachment: %w", err)
	}

	return ChatAttachment{
		ID:       id,
		Name:     cleanName,
		FileName: savedName,
		MimeType: mimeType,
		URL:      "/chat-assets/" + url.PathEscape(projectID) + "/" + url.PathEscape(savedName),
	}, nil
}

// ResolveChatAttachmentPath validates and returns the on-disk path for a saved chat attachment.
func (s *Store) ResolveChatAttachmentPath(projectID, filename string) (string, error) {
	pid := strings.TrimSpace(projectID)
	fname := strings.TrimSpace(filename)
	if pid == "" || fname == "" || filepath.Base(pid) != pid || filepath.Base(fname) != fname || strings.Contains(pid, "..") || strings.Contains(fname, "..") {
		return "", ErrNotFound
	}
	full := filepath.Join(s.ChatAttachmentsDir(pid), fname)
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		return "", ErrNotFound
	}
	return full, nil
}
