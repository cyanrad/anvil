package agent

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"steel/internal/store"
)

func TestCollectModelPreviews(t *testing.T) {
	root := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "preview.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.CreateProject(store.CreateProjectInput{Name: "Model", Folder: root})
	if err != nil {
		t.Fatal(err)
	}
	const triangle = "v 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	work := filepath.Join(root, "tree")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(work, "Tiny Mesh.OBJ")
	write(path, triangle)
	write(filepath.Join(work, "test.gltf"), `{"asset":{"version":"2.0"}}`)
	write(filepath.Join(work, "binary.obj"), "\x00v 1 2 3")
	write(filepath.Join(work, "fake.glb"), "<html>")
	outside := filepath.Join(root, "outside.obj")
	write(outside, triangle)
	old := filepath.Join(work, "old.obj")
	write(old, triangle)
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}

	collect := func(reply string) []store.ChatAttachment {
		return collectModelPreviews(st, p.ID, work, time.Now().Add(-time.Second), reply)
	}
	for _, reply := range []string{"`" + outside + "`", "`../outside.obj`", "`old.obj`", "`binary.obj`", "`fake.glb`", "[file](https://example.org/Tiny%20Mesh.OBJ)", "no model"} {
		if got := collect(reply); len(got) != 0 {
			t.Fatalf("unexpected preview for %q: %+v", reply, got)
		}
	}
	got := collect("[source](script.py) [mesh](Tiny%20Mesh.OBJ) plus `test.gltf` and `" + path + "`")
	if len(got) != 2 || got[0].MimeType != "model/obj" || got[1].MimeType != "model/gltf+json" ||
		!strings.HasPrefix(got[0].URL, "/chat-assets/"+p.ID+"/") || !strings.HasSuffix(got[0].FileName, ".obj") {
		t.Fatalf("unexpected model snapshots: %+v", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	saved, err := st.ResolveChatAttachmentPath(p.ID, got[0].FileName)
	if err != nil {
		t.Fatal(err)
	}
	if bytes, err := os.ReadFile(saved); err != nil || string(bytes) != triangle {
		t.Fatal("snapshot should survive deletion of the source")
	}
}

func TestBinaryModelHeaders(t *testing.T) {
	glb := make([]byte, 20)
	copy(glb, "glTF")
	binary.LittleEndian.PutUint32(glb[4:], 2)
	binary.LittleEndian.PutUint32(glb[8:], uint32(len(glb)))
	stl := make([]byte, 84+50)
	binary.LittleEndian.PutUint32(stl[80:], 1)
	for name, data := range map[string][]byte{"model.glb": glb, "model.stl": stl} {
		if !looksLikeModel(name, data) || looksLikeModel(name, data[:len(data)-1]) {
			t.Fatalf("expected %s to match only with the full payload", name)
		}
	}
}
