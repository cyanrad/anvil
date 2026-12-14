package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Coordinates belong to the local canvas, not to the architectural model.
type DiagramNode struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Role  string   `json:"role"`
	Paths []string `json:"paths"`
}

type DiagramEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Label string `json:"label"`
}

type DiagramGraph struct {
	Nodes []DiagramNode `json:"nodes"`
	Edges []DiagramEdge `json:"edges"`
}

type DiagramReview struct {
	RunID   string   `json:"runId"`
	WorkDir string   `json:"workDir"`
	Seq     int64    `json:"seq"`
	Paths   []string `json:"paths"`
}

type ProjectDiagram struct {
	Revision int             `json:"revision"`
	Graph    DiagramGraph    `json:"graph"`
	Pending  []DiagramReview `json:"pending"`
}

var nodeID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,48}$`)

func canonicalGraph(g DiagramGraph) (string, error) {
	if len(g.Nodes) < 1 || len(g.Nodes) > 32 || len(g.Edges) > 80 {
		return "", errors.New("use 1–32 high-level components and at most 80 connections")
	}
	ids := map[string]bool{}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		n.Label = strings.TrimSpace(n.Label)
		n.Role = strings.TrimSpace(n.Role)
		if !nodeID.MatchString(n.ID) || ids[n.ID] || n.Label == "" || n.Role == "" {
			return "", errors.New("each component needs a unique slug ID, label and responsibility")
		}
		ids[n.ID] = true
		for j, raw := range n.Paths {
			p := path.Clean(strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/"))
			if p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.HasPrefix(p, "/") || strings.ContainsAny(p, ":*?\n\r") {
				return "", fmt.Errorf("use project-relative files or directories, not %q", raw)
			}
			n.Paths[j] = p
		}
		slices.Sort(n.Paths)
		n.Paths = slices.Compact(n.Paths)
		if n.Paths == nil {
			n.Paths = []string{}
		}
	}
	seen := map[[2]string]bool{}
	for i := range g.Edges {
		e := &g.Edges[i]
		e.Label = strings.TrimSpace(e.Label)
		pair := [2]string{e.From, e.To}
		if !ids[e.From] || !ids[e.To] || e.From == e.To || seen[pair] || e.Label == "" {
			return "", errors.New("connections need a label and two different components; combine duplicate directions")
		}
		seen[pair] = true
	}
	if g.Edges == nil {
		g.Edges = []DiagramEdge{}
	}
	slices.SortFunc(g.Nodes, func(a, b DiagramNode) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(g.Edges, func(a, b DiagramEdge) int {
		if a.From != b.From {
			return strings.Compare(a.From, b.From)
		}
		return strings.Compare(a.To, b.To)
	})
	b, err := json.Marshal(g)
	if len(b) > 16000 {
		return "", errors.New("keep the architecture high level (16 KB maximum)")
	}
	return string(b), err
}

func (s *Store) GetProjectDiagram(projectID string) (ProjectDiagram, error) {
	d := ProjectDiagram{Graph: DiagramGraph{Nodes: []DiagramNode{}, Edges: []DiagramEdge{}}, Pending: []DiagramReview{}}
	rows, err := s.db.Query(`SELECT d.revision, d.graph, IFNULL(c.run_id,''), IFNULL(c.work_dir,''), IFNULL(c.seq,0), IFNULL(c.path,'')
		FROM project_diagrams d LEFT JOIN diagram_changes c ON c.project_id=d.project_id
		WHERE d.project_id=? ORDER BY c.run_id,c.seq`, projectID)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	var raw string
	for rows.Next() {
		var run, dir, file string
		var seq int64
		if err := rows.Scan(&d.Revision, &raw, &run, &dir, &seq, &file); err != nil {
			return d, err
		}
		if seq == 0 {
			continue
		}
		if len(d.Pending) == 0 || d.Pending[len(d.Pending)-1].RunID != run {
			d.Pending = append(d.Pending, DiagramReview{RunID: run, WorkDir: dir})
		}
		p := &d.Pending[len(d.Pending)-1]
		p.Seq = seq
		p.Paths = append(p.Paths, file)
	}
	if err := rows.Err(); err != nil || d.Revision == 0 {
		return d, err
	}
	err = json.Unmarshal([]byte(raw), &d.Graph)
	return d, err
}

// Repeated edits to the same path get a fresh sequence number, invalidating
// any in-flight review. An uninitialized project never acquires pending rows.
func MarkDiagramChange(s *Store, projectID, runID, workDir, file string) (bool, error) {
	result, err := s.db.Exec(`INSERT OR REPLACE INTO diagram_changes(project_id,run_id,work_dir,path)
		SELECT project_id,?,?,? FROM project_diagrams WHERE project_id=?`, runID, workDir, file, projectID)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

func (s *Store) SaveProjectDiagram(projectID string, revision int, graph DiagramGraph) error {
	return CommitDiagram(s, projectID, revision, &graph, "", 0)
}

// A nil graph is an explicit unchanged verdict. Manual edits never clear
// pending agent work; a review can clear only the exact run snapshot it saw.
func CommitDiagram(s *Store, projectID string, revision int, graph *DiagramGraph, runID string, seq int64) error {
	var next string
	var err error
	if graph != nil {
		if next, err = canonicalGraph(*graph); err != nil {
			return err
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current int
	var prior string
	err = tx.QueryRow(`SELECT revision, graph FROM project_diagrams WHERE project_id=?`, projectID).Scan(&current, &prior)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if current != revision {
		return errors.New("diagram changed; reload it before editing")
	}
	if current == 0 {
		if graph == nil || runID != "" {
			return errors.New("create a diagram from project documentation first")
		}
		_, err = tx.Exec(`INSERT INTO project_diagrams(project_id,revision,graph) VALUES(?,1,?)`, projectID, next)
	} else if graph != nil && next != prior {
		_, err = tx.Exec(`UPDATE project_diagrams SET revision=revision+1,graph=? WHERE project_id=?`, next, projectID)
	}
	if err != nil {
		return err
	}
	if runID != "" {
		var latest int64
		if err := tx.QueryRow(`SELECT COALESCE(MAX(seq),0) FROM diagram_changes WHERE project_id=? AND run_id=?`, projectID, runID).Scan(&latest); err != nil {
			return err
		}
		if seq != latest {
			return errors.New("files changed during review; read the diagram again")
		}
		if _, err := tx.Exec(`DELETE FROM diagram_changes WHERE project_id=? AND run_id=?`, projectID, runID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
