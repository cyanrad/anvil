package store

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestChatAttachmentsStorageAndPersistence(t *testing.T) {
	st := openTestStore(t)
	proj, err := st.CreateProject(CreateProjectInput{Name: "Cardivore", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	tinyPNG := base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	att, err := st.SaveChatAttachment(proj.ID, "Screenshot 1.png", "data:image/png;base64,"+tinyPNG)
	if err != nil {
		t.Fatalf("SaveChatAttachment: %v", err)
	}
	if att.ID == "" || !strings.HasPrefix(att.FileName, "screenshot-1-") || !strings.HasSuffix(att.FileName, ".png") {
		t.Fatalf("unexpected attachment metadata: %+v", att)
	}
	if !strings.HasPrefix(att.URL, "/chat-assets/"+proj.ID+"/") {
		t.Fatalf("unexpected attachment url: %q", att.URL)
	}

	absPath, err := st.ResolveChatAttachmentPath(proj.ID, att.FileName)
	if err != nil {
		t.Fatalf("ResolveChatAttachmentPath: %v", err)
	}
	if _, err := os.Stat(absPath); err != nil {
		t.Fatalf("attachment missing on disk at %s: %v", absPath, err)
	}

	// Reject path traversal.
	if _, err := st.ResolveChatAttachmentPath(proj.ID, "../secret.png"); err == nil {
		t.Fatalf("expected path traversal rejection")
	}

	// Persist attachments on chat_messages and chat_queued_messages.
	chat, err := st.CreateChat(proj.ID, "Image chat", "claude", "opus", "high")
	if err != nil {
		t.Fatalf("CreateChat: %v", err)
	}
	rawAtts, _ := json.Marshal([]ChatAttachment{att})
	if _, err := st.AppendChatMessage(ChatMessageRecord{
		ChatID:          chat.ID,
		Role:            "user",
		Text:            "",
		AttachmentsJSON: string(rawAtts),
	}); err != nil {
		t.Fatalf("AppendChatMessage with attachments: %v", err)
	}

	// Image-only queued message (empty text, non-empty attachments) must persist cleanly.
	if err := st.ReplaceChatQueuedMessages(chat.ID, []QueuedMessageRecord{
		{
			ID:          "q-img",
			Text:        "",
			Attachments: []ChatAttachment{att},
			ProviderID:  "claude",
			ModelID:     "opus",
			ModelName:   "Opus",
			Effort:      "high",
		},
	}); err != nil {
		t.Fatalf("ReplaceChatQueuedMessages: %v", err)
	}

	detail, err := st.GetChat(chat.ID)
	if err != nil {
		t.Fatalf("GetChat: %v", err)
	}
	if len(detail.Messages) != 1 || !strings.Contains(detail.Messages[0].AttachmentsJSON, att.FileName) {
		t.Fatalf("expected message attachmentsJson to round-trip, got %+v", detail.Messages)
	}
	if len(detail.QueuedMessages) != 1 || len(detail.QueuedMessages[0].Attachments) != 1 || detail.QueuedMessages[0].Attachments[0].FileName != att.FileName {
		t.Fatalf("expected queued message attachments to round-trip, got %+v", detail.QueuedMessages)
	}
}
