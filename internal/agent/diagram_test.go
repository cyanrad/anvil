package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"steel/internal/store"
)

const sampleDiagram = `{"graph":{"nodes":[
	{"id":"ui","label":"Client","role":"Renders views","paths":["ui"]},
	{"id":"api","label":"Service","role":"Serves data","paths":["server"]}
],"edges":[{"from":"ui","to":"api","label":"HTTP"}]}}`

func TestDiagramLifecycle(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "diagram.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dir := t.TempDir()
	project, err := st.CreateProject(store.CreateProjectInput{Name: "Architecture", Folder: dir})
	if err != nil {
		t.Fatal(err)
	}
	r := NewRunner(st)
	ctx := context.Background()
	c := mcpCallContext{projectID: project.ID, runID: "worker"}
	start := func() *diagramWatch {
		w, err := r.watchDiagram(project.ID, c.runID, dir)
		if err != nil {
			t.Fatal(err)
		}
		r.active[c.runID] = activeRun{diagram: w}
		return w
	}
	read := func() store.ProjectDiagram {
		d, err := st.GetProjectDiagram(project.ID)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	stub := func(result string) diagramInspector {
		return func(_ context.Context, _ titleModel, workDir, prompt string) (string, error) {
			if workDir != dir || !strings.Contains(prompt, "read-only") {
				t.Fatalf("wrong inspection context: %q %q", workDir, prompt)
			}
			return result, nil
		}
	}
	w := start()
	r.noteDiagramEdit(project.ID, c.runID, map[string]any{"path": "ui"})
	if w.instructions() != "" || read().Revision != 0 || len(read().Pending) != 0 {
		t.Fatal("normal runs must not create diagrams or pending work")
	}
	if !r.executeMCPTool(ctx, "review_project_diagram", json.RawMessage(sampleDiagram), c).IsError {
		t.Fatal("agent was able to bootstrap a diagram")
	}
	if err := r.runDiagramReview(ctx, project.ID, read(), store.DiagramReview{WorkDir: dir}, titleModel{}, stub(sampleDiagram)); err == nil || read().Revision != 0 {
		t.Fatal("accepted nonexistent generated source paths")
	}
	if err := os.Mkdir(filepath.Join(dir, "ui"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server"), []byte("service"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.runDiagramReview(ctx, project.ID, read(), store.DiagramReview{WorkDir: dir}, titleModel{}, stub(sampleDiagram)); err != nil {
		t.Fatal(err)
	}
	w = start()
	if !strings.Contains(w.instructions(), "review_project_diagram") {
		t.Fatal("missing maintenance instructions")
	}
	// Formatting/order-only edits are not new architecture revisions.
	g := read().Graph
	g.Nodes[0], g.Nodes[1] = g.Nodes[1], g.Nodes[0]
	g.Nodes[0].Paths = []string{"ui/", "./ui"}
	if err := st.SaveProjectDiagram(project.ID, 1, g); err != nil || read().Revision != 1 {
		t.Fatalf("no-op changed diagram: %v", err)
	}
	g.Edges[0].To = "absent"
	if err := st.SaveProjectDiagram(project.ID, 1, g); err == nil {
		t.Fatal("accepted dangling connection")
	}
	// Exercise the HTTP post-hook including failed operations and patch headers.
	post := func(failed bool) {
		postMCP(t, r.ensureBridge()+"/hook/post-tool", nil, hookRequest{
			ProjectID: project.ID, RunID: c.runID, ToolName: "ApplyPatch", Failed: failed,
			ToolInput: map[string]any{"patch": "*** Begin Patch\n*** Update File: ui/app.ts\n*** End Patch"},
		})
	}
	post(true)
	if len(read().Pending) != 0 {
		t.Fatal("failed edit marked diagram dirty")
	}
	post(false)
	get := r.executeMCPTool(ctx, "get_project_diagram", nil, c)
	var snapshot struct {
		Seq   int64
		Paths []string
	}
	if get.IsError || json.Unmarshal([]byte(get.Content[0].Text), &snapshot) != nil || snapshot.Seq == 0 || strings.Join(snapshot.Paths, ",") != "ui/app.ts" {
		t.Fatalf("wrong MCP snapshot: %+v", get)
	}
	ack := func(seq int64) bool {
		args := fmt.Sprintf(`{"revision":1,"seq":%d,"unchanged":true}`, seq)
		return !r.executeMCPTool(ctx, "review_project_diagram", json.RawMessage(args), c).IsError
	}
	post(false)
	if ack(snapshot.Seq) || !ack(read().Pending[0].Seq) || read().Revision != 1 || len(read().Pending) != 0 {
		t.Fatal("stale or unchanged review mishandled")
	}
	if err := r.finishDiagramReview(ctx, w, titleModel{}); err != nil {
		t.Fatalf("unexpected second inspection: %v", err)
	}
	// Missed hooks and edits after an acknowledgement still require inspection.
	if err := os.WriteFile(filepath.Join(dir, "server"), []byte("new service"), 0600); err != nil {
		t.Fatal(err)
	}
	d, p, err := r.diagramSnapshot(w)
	if err != nil || p.Seq == 0 || p.Paths[0] != "server" {
		t.Fatalf("missed mapped file: %+v %v", p, err)
	}
	if err := r.runDiagramReview(ctx, project.ID, d, p, titleModel{}, stub("bad output")); err == nil || len(read().Pending) != 1 {
		t.Fatal("invalid response cleared review")
	}
	if _, err := store.MarkDiagramChange(st, project.ID, "sibling", dir, "ui"); err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(sampleDiagram, "HTTP", "gRPC", 1)
	if err := r.runDiagramReview(ctx, project.ID, d, p, titleModel{}, stub(updated)); err != nil {
		t.Fatal(err)
	}
	latest := read()
	if latest.Revision != 2 || latest.Graph.Edges[0].Label != "gRPC" || len(latest.Pending) != 1 || latest.Pending[0].RunID != "sibling" {
		t.Fatalf("review overwrote unrelated state: %+v", latest)
	}
	if err := st.SaveProjectDiagram(project.ID, 1, d.Graph); err == nil {
		t.Fatal("stale user edit overwrote newer agent changes")
	}
	post(false)
	latest = read()
	latest.Graph.Nodes[0].Role = "Serves streamed data"
	args, _ := json.Marshal(diagramVerdict{Revision: latest.Revision, Seq: pendingReview(latest, c.runID).Seq, Graph: &latest.Graph})
	if result := r.executeMCPTool(ctx, "review_project_diagram", args, c); result.IsError || read().Revision != 3 || len(read().Pending) != 1 {
		t.Fatalf("agent could not update an existing graph: %+v", result)
	}
}
