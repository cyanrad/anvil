package agent

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"steel/internal/store"
)

func TestImageGenerationCapabilities(t *testing.T) {
	tools := map[string]string{"gemini": "image-generator", "cursor": "GenerateImage", "openai": "image_gen"}
	for _, p := range (&Runner{}).ListProviders() {
		if p.SupportsImageGeneration != (tools[p.ID] != "") {
			t.Errorf("unexpected image capability for %s: %v", p.ID, p.SupportsImageGeneration)
		}
	}
	for provider, tool := range tools {
		for _, prompt := range []string{"#Image draw a logo", "draw (#IMAGE)", "#Computer #image!"} {
			if !strings.Contains(buildImageGenerationPromptPrefix(provider, prompt), tool) {
				t.Errorf("%s: expected %s for %q", provider, tool, prompt)
			}
		}
	}
	for _, provider := range []string{"claude", "unknown"} {
		if buildImageGenerationPromptPrefix(provider, "#Image draw a logo") != "" {
			t.Errorf("unexpected image instructions for %s", provider)
		}
	}
}

func TestImageGenerationRequiresExplicitCommand(t *testing.T) {
	for _, prompt := range []string{
		"image", "# Image", "#Images", "#image-edit", "abc#Image", "https://host/#image", "#Computer",
		`Implement @"Add #Image support"`,
	} {
		if buildImageGenerationPromptPrefix("gemini", prompt) != "" {
			t.Errorf("unexpected image instructions for %q", prompt)
		}
	}
}

func TestGeneratedImagePreview(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	project, err := st.CreateProject(store.CreateProjectInput{Name: "Preview", Folder: dir})
	if err != nil {
		t.Fatal(err)
	}
	c := newImageCollector("cursor", dir, time.Now().Add(-time.Second))
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "New Design.png")
	old := filepath.Join(dir, "old.png")
	outside := filepath.Join(t.TempDir(), "other.png")
	write(path, buf.Bytes())
	write(old, buf.Bytes())
	write(outside, buf.Bytes())
	write(filepath.Join(dir, "fake.png"), []byte("<html>not a raster</html>"))
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{outside, old, "`../other.png`", "`fake.png`", "https://example.com/image.png"} {
		if got := c.collect(st, project.ID, output); len(got) != 0 {
			t.Fatalf("unexpected preview for %q: %+v", output, got)
		}
	}
	got := c.collect(st, project.ID, "Generated image: "+path)
	if len(got) != 1 || got[0].MimeType != "image/png" || !strings.HasPrefix(got[0].URL, "/chat-assets/"+project.ID+"/") {
		t.Fatalf("unexpected preview: %+v", got)
	}
	if dup := c.collect(st, project.ID, "`New Design.png`"); len(dup) != 0 {
		t.Fatal("final reply duplicated tool preview")
	}
	var second bytes.Buffer
	if err := png.Encode(&second, image.NewRGBA(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(dir, "Second Design.png"), second.Bytes())
	next := c.collect(st, project.ID, "[version two](Second%20Design.png)")
	if len(next) != 1 || next[0].ID == got[0].ID {
		t.Fatalf("missing second preview: %+v", next)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	saved, err := st.ResolveChatAttachmentPath(project.ID, got[0].FileName)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(saved); err != nil || !bytes.Equal(data, buf.Bytes()) {
		t.Fatal("preview did not survive removal of the original")
	}
}

func TestNativeImageToolResults(t *testing.T) {
	ev, ok := parseCursorStreamLine("run", `{"type":"tool_call","subtype":"completed","tool_call":{"generateImageToolCall":{"result":{"success":{"filePath":"C:\\Images\\new art.png"}}}}}`)
	if !ok || !isImageTool(ev.ToolName, ev.ToolSummary) || !strings.Contains(ev.ToolOutput, `C:\Images\new art.png`) {
		t.Fatalf("lost Cursor result: %+v", ev)
	}
	ev, ok = parseStreamLine("run", `{"event":"step_update","step_update":{"step_type":"tool","state":"DONE","tool_info":{"name":"invoke_subagent","parameters":{"agent_name":"image-generator","title":"Render"},"output":"Saved: C:\\Images\\poster.png"}}}`)
	if !ok || ev.Kind != "tool_done" || !isImageTool(ev.ToolName, ev.ToolSummary) || !strings.Contains(ev.ToolOutput, "poster.png") {
		t.Fatalf("lost AGY image subagent result: %+v", ev)
	}
	if !isImageTool("invoke_subagent", "image-generator") || !isImageTool("generate_image", "") || isImageTool("read", "logo.png") {
		t.Fatal("unexpected native image tool identification")
	}
}
