package agent

import "testing"

func TestClassifyShellCommandTiers(t *testing.T) {
	readOnlyCases := []string{
		"git status",
		"git diff --stat",
		"git branch --list",
		"rg foo internal/",
		"cd frontend/src; grep -n import TasksView.svelte | head -20",
	}
	for _, cmd := range readOnlyCases {
		if got := classifyShellCommand(cmd); got != shellModeReadOnly {
			t.Errorf("classifyShellCommand(%q) = %v, want shellModeReadOnly", cmd, got)
		}
	}

	buildTestCases := []string{
		"go test -count=1 ./...",
		"go vet ./...; if ($?) { go test -count=1 ./... }",
		"npm run check; if ($?) { npm test }; if ($?) { npm run build }",
		"cd frontend && npm run check 2>&1 | tail -20",
		"node src/docDiff.test.ts",
		"CGO_ENABLED=0 go build ./...",
	}
	for _, cmd := range buildTestCases {
		if got := classifyShellCommand(cmd); got != shellModeBuildTest {
			t.Errorf("classifyShellCommand(%q) = %v, want shellModeBuildTest", cmd, got)
		}
	}

	mutatingCases := []string{
		"wails3 generate bindings -clean=true -ts -i",
		"git checkout main",
		"git branch -D old-branch",
		"npm install foo",
		"git status > out.txt",
		"rm -rf frontend/dist",
		`sed -i "s/a/b/" frontend/src/TasksView.svelte`,
	}
	for _, cmd := range mutatingCases {
		if got := classifyShellCommand(cmd); got != shellModeWorkspaceMutating {
			t.Errorf("classifyShellCommand(%q) = %v, want shellModeWorkspaceMutating", cmd, got)
		}
	}
}

func TestIsInPlaceShellFileEdit(t *testing.T) {
	if !isInPlaceShellFileEdit(`cd frontend/src; sed -i "8a\\ import x" TasksView.svelte`) {
		t.Fatalf("expected repo sed -i to be detected")
	}
	if !isInPlaceShellFileEdit(`perl -pi -e 's/foo/bar/g' main.go`) {
		t.Fatalf("expected repo perl -pi to be detected")
	}
	if isInPlaceShellFileEdit(`sed -n 1,50p frontend/src/TasksView.svelte`) {
		t.Fatalf("expected read-only sed -n not to be flagged")
	}
	if isInPlaceShellFileEdit(`S=/c/Users/me/AppData/Local/Temp/e2e; cd "$S/drv" && sed -i "s/a/b/" run.mjs`) {
		t.Fatalf("expected temp-dir E2E sed -i to be allowed")
	}
}
