package appdir

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureLayoutCreatesHomeAndMigratesLegacyDB(t *testing.T) {
	tmp := t.TempDir()
	legacyDir := filepath.Join(tmp, "legacy", "cardivore")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyDB := filepath.Join(legacyDir, "cardivore.db")
	if err := os.WriteFile(legacyDB, []byte("sqlite-db-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyDB+"-wal", []byte("wal-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	homeDir := filepath.Join(tmp, ".cardivore")
	paths, err := EnsureLayout(homeDir, legacyDB)
	if err != nil {
		t.Fatalf("EnsureLayout: %v", err)
	}

	if paths.Root != homeDir || paths.DBPath != filepath.Join(homeDir, "cardivore.db") {
		t.Fatalf("unexpected paths: %+v", paths)
	}
	if info, err := os.Stat(paths.HandoffsDir); err != nil || !info.IsDir() {
		t.Fatalf("expected handoffs dir to exist, err=%v", err)
	}

	// Legacy DB + WAL migrated into ~/.cardivore without deleting legacy source.
	gotDB, err := os.ReadFile(paths.DBPath)
	if err != nil || string(gotDB) != "sqlite-db-bytes" {
		t.Fatalf("migrated DB mismatch: %q err=%v", string(gotDB), err)
	}
	gotWAL, err := os.ReadFile(paths.DBPath + "-wal")
	if err != nil || string(gotWAL) != "wal-bytes" {
		t.Fatalf("migrated WAL mismatch: %q err=%v", string(gotWAL), err)
	}
	if _, err := os.Stat(legacyDB); err != nil {
		t.Fatalf("expected legacy DB to remain untouched as backup: %v", err)
	}

	// AGENTS.md seeded automatically and preserved across subsequent calls.
	agentsData, err := os.ReadFile(paths.AgentsMD)
	if err != nil || !strings.Contains(string(agentsData), "Cardivore Global Agent Instructions") {
		t.Fatalf("unexpected AGENTS.md: %q err=%v", string(agentsData), err)
	}
	customAgents := "# Custom Rules\nAlways write tests.\n"
	if err := os.WriteFile(paths.AgentsMD, []byte(customAgents), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureLayout(homeDir, legacyDB); err != nil {
		t.Fatalf("second EnsureLayout: %v", err)
	}
	afterAgents, _ := os.ReadFile(paths.AgentsMD)
	if string(afterAgents) != customAgents {
		t.Fatalf("EnsureLayout should not overwrite user AGENTS.md, got %q", string(afterAgents))
	}
}

func TestResolveHomeDirHonorsEnvOverride(t *testing.T) {
	custom := filepath.Join(t.TempDir(), "custom-cardivore")
	t.Setenv("CARDIVORE_HOME", custom)
	got, err := ResolveHomeDir()
	if err != nil {
		t.Fatalf("ResolveHomeDir: %v", err)
	}
	if got != custom {
		t.Fatalf("expected %q, got %q", custom, got)
	}
}
