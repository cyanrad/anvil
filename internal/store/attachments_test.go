package store

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChatAttachmentsStorageAndPersistence(t *testing.T) {
	st := openTestStore(t)
	proj, err := st.CreateProject(CreateProjectInput{Name: "Steel", Folder: t.TempDir()})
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

func TestTicketDescriptionImages(t *testing.T) {
	st := openTestStore(t)
	p, err := st.CreateProject(CreateProjectInput{Name: "Screens", Folder: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	in := CreateTicketInput{
		ProjectID: p.ID, Title: "Compare screens", Description: "Check alignment",
		Status: StatusTodo, Importance: ImportanceValuable, Urgency: UrgencyLater,
	}
	task, err := st.CreateTicket(in)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the schema immediately before task images were introduced.
	if _, err := st.db.Exec("ALTER TABLE tickets DROP COLUMN images_json"); err != nil {
		t.Fatal(err)
	}
	if err := migrateTicketsIfNeeded(st.db); err != nil {
		t.Fatal(err)
	}
	legacy, err := st.GetTicket(task.ID)
	if err != nil || len(legacy.Images) != 0 || legacy.Description != in.Description {
		t.Fatalf("legacy task: %+v, %v", legacy, err)
	}
	image, err := st.SaveChatAttachment(p.ID, "before.png", "iVBORw0KGgo=")
	if err != nil {
		t.Fatal(err)
	}
	edit := UpdateTicketInput{
		Title: task.Title, Status: StatusTodo, Importance: task.Importance, Urgency: task.Urgency,
		Description: task.Description, Images: []ChatAttachment{image},
	}
	if _, err := st.UpdateTicket(task.ID, edit); err != nil {
		t.Fatal(err)
	}
	edit.Status, edit.Images = StatusInProgress, nil
	updated, err := st.UpdateTicket(task.ID, edit)
	if err != nil || len(updated.Images) != 1 || updated.Images[0] != image {
		t.Fatalf("status edit lost the image: %+v, %v", updated, err)
	}
	chat, err := st.CreateChat(p.ID, "Review", "claude", "opus", "high")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddChatTicket(chat.ID, task.ID); err != nil {
		t.Fatal(err)
	}
	linked, err := st.ListChatTickets(chat.ID)
	if err != nil || len(linked) != 1 || len(linked[0].Images) != 1 || linked[0].Images[0] != image {
		t.Fatalf("linked task: %+v, %v", linked, err)
	}
	edit.Images = []ChatAttachment{}
	cleared, err := st.UpdateTicket(task.ID, edit)
	if err != nil || len(cleared.Images) != 0 || cleared.Description != task.Description {
		t.Fatalf("clear task images: %+v, %v", cleared, err)
	}

	table, err := st.SaveChatAttachment(p.ID, "data.csv", "YQ==")
	if err != nil {
		t.Fatal(err)
	}
	foreign := image
	foreign.URL = "/chat-assets/other/" + image.FileName
	for _, invalid := range []ChatAttachment{table, foreign} {
		in.Images = []ChatAttachment{invalid}
		if _, err := st.CreateTicket(in); err == nil {
			t.Fatalf("accepted invalid image: %+v", invalid)
		}
	}
}

func TestTabularAttachmentsAndReadProjectTable(t *testing.T) {
	st := openTestStore(t)
	projDir := t.TempDir()
	proj, err := st.CreateProject(CreateProjectInput{Name: "DataProj", Folder: projDir})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	// CSV attachment
	csvPayload := base64.StdEncoding.EncodeToString([]byte("metric,value\nrev,100\nfee,25\n"))
	csvAtt, err := st.SaveChatAttachment(proj.ID, "metrics.csv", "data:text/csv;base64,"+csvPayload)
	if err != nil {
		t.Fatalf("SaveChatAttachment csv: %v", err)
	}
	if !strings.HasSuffix(csvAtt.FileName, ".csv") || csvAtt.MimeType != "text/csv" {
		t.Fatalf("unexpected csv attachment: %+v", csvAtt)
	}
	csvTbl, err := st.ReadChatAttachmentTable(proj.ID, csvAtt.FileName)
	if err != nil {
		t.Fatalf("ReadChatAttachmentTable csv: %v", err)
	}
	if csvTbl.Format != "csv" || len(csvTbl.Sheets) != 1 || len(csvTbl.Sheets[0].Rows) != 2 {
		t.Fatalf("unexpected csv table: %+v", csvTbl)
	}

	// XLSX attachment
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"xl/workbook.xml":            `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   `<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row r="1"><c r="A1" t="inlineStr"><is><t>Item</t></is></c><c r="B1" t="inlineStr"><is><t>Qty</t></is></c></row><row r="2"><c r="A2" t="inlineStr"><is><t>Widget</t></is></c><c r="B2"><v>7</v></c></row></sheetData></worksheet>`,
	} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(body))
	}
	_ = zw.Close()

	xlsxPayload := base64.StdEncoding.EncodeToString(buf.Bytes())
	xlsxAtt, err := st.SaveChatAttachment(proj.ID, "book.xlsx", xlsxPayload)
	if err != nil {
		t.Fatalf("SaveChatAttachment xlsx: %v", err)
	}
	if !strings.HasSuffix(xlsxAtt.FileName, ".xlsx") {
		t.Fatalf("expected .xlsx extension, got %+v", xlsxAtt)
	}
	xlsxTbl, err := st.ReadChatAttachmentTable(proj.ID, xlsxAtt.FileName)
	if err != nil {
		t.Fatalf("ReadChatAttachmentTable xlsx: %v", err)
	}
	if xlsxTbl.Format != "xlsx" || len(xlsxTbl.Sheets) != 1 || xlsxTbl.Sheets[0].Rows[0][0] != "Widget" {
		t.Fatalf("unexpected xlsx table: %+v", xlsxTbl)
	}

	// ReadProjectTable inside project dir + path escape rejection.
	tsvPath := filepath.Join(projDir, "nested", "metrics.tsv")
	if err := os.MkdirAll(filepath.Dir(tsvPath), 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}
	if err := os.WriteFile(tsvPath, []byte("a\tb\n1\t2\n"), 0o644); err != nil {
		t.Fatalf("write tsv: %v", err)
	}
	projTbl, err := st.ReadProjectTable(proj.ID, "", "nested/metrics.tsv")
	if err != nil {
		t.Fatalf("ReadProjectTable: %v", err)
	}
	if projTbl.Format != "tsv" || len(projTbl.Sheets[0].Rows) != 1 {
		t.Fatalf("unexpected project tsv table: %+v", projTbl)
	}
	if _, err := st.ReadProjectTable(proj.ID, "", "../escape.tsv"); err == nil {
		t.Fatalf("expected path escape error")
	}
}

func TestEnsureChatAttachmentsForProjectCopiesCrossProject(t *testing.T) {
	st := openTestStore(t)
	projA, err := st.CreateProject(CreateProjectInput{Name: "ProjA", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject A: %v", err)
	}
	projB, err := st.CreateProject(CreateProjectInput{Name: "ProjB", Folder: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateProject B: %v", err)
	}

	tinyPNG := base64.StdEncoding.EncodeToString([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3})
	att, err := st.SaveChatAttachment(projA.ID, "carry.png", "data:image/png;base64,"+tinyPNG)
	if err != nil {
		t.Fatalf("SaveChatAttachment: %v", err)
	}

	adopted := EnsureChatAttachmentsForProject(st, projB.ID, []ChatAttachment{att})
	if len(adopted) != 1 {
		t.Fatalf("expected 1 adopted attachment, got %d", len(adopted))
	}
	expectedPrefix := "/chat-assets/" + projB.ID + "/"
	if !strings.HasPrefix(adopted[0].URL, expectedPrefix) {
		t.Fatalf("expected URL rewritten to project B (%q), got %q", expectedPrefix, adopted[0].URL)
	}
	dstPath, err := st.ResolveChatAttachmentPath(projB.ID, adopted[0].FileName)
	if err != nil {
		t.Fatalf("expected copied file under project B: %v", err)
	}
	srcPath, _ := st.ResolveChatAttachmentPath(projA.ID, att.FileName)
	srcBytes, _ := os.ReadFile(srcPath)
	dstBytes, _ := os.ReadFile(dstPath)
	if !bytes.Equal(srcBytes, dstBytes) {
		t.Fatalf("copied attachment bytes mismatch")
	}
}
