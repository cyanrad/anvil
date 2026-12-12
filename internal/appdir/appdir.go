package appdir

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// HomeDirName is the dot-directory placed inside the user's home folder (like ~/.claude and ~/.codex).
	HomeDirName = ".cardivore"

	// DefaultAgentsMD is created on first launch when ~/.cardivore/AGENTS.md does not exist yet.
	DefaultAgentsMD = "# Cardivore Global Agent Instructions\n\n" +
		"<!-- Add persistent rules, conventions, and context here that apply across all Cardivore projects and providers. -->\n"
)

// Paths describes every non-executable file and directory managed inside ~/.cardivore.
type Paths struct {
	Root        string
	DBPath      string
	ConfigPath  string
	AgentsMD    string
	HandoffsDir string
}

// ResolveHomeDir returns $CARDIVORE_HOME if set, otherwise ~/.cardivore.
func ResolveHomeDir() (string, error) {
	if override := strings.TrimSpace(os.Getenv("CARDIVORE_HOME")); override != "" {
		return filepath.Clean(override), nil
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return filepath.Join(userHome, HomeDirName), nil
}

// PathsFor returns the standard file paths rooted at homeDir.
func PathsFor(homeDir string) Paths {
	root := filepath.Clean(homeDir)
	return Paths{
		Root:        root,
		DBPath:      filepath.Join(root, "cardivore.db"),
		ConfigPath:  filepath.Join(root, "config.json"),
		AgentsMD:    filepath.Join(root, "AGENTS.md"),
		HandoffsDir: filepath.Join(root, "handoffs"),
	}
}

// Init resolves ~/.cardivore, ensures its directory layout & starter files exist,
// and non-destructively migrates any legacy %APPDATA%/cardivore/cardivore.db into ~/.cardivore/cardivore.db.
func Init() (Paths, error) {
	homeDir, err := ResolveHomeDir()
	if err != nil {
		return Paths{}, err
	}
	var legacyDB string
	if cfgDir, err := os.UserConfigDir(); err == nil {
		legacyDB = filepath.Join(cfgDir, "cardivore", "cardivore.db")
	}
	return EnsureLayout(homeDir, legacyDB)
}

// EnsureLayout creates ~/.cardivore, migrates legacyDBPath if present and target DB is absent,
// and seeds AGENTS.md if missing.
func EnsureLayout(homeDir, legacyDBPath string) (Paths, error) {
	paths := PathsFor(homeDir)

	if err := os.MkdirAll(paths.Root, 0o755); err != nil {
		return Paths{}, fmt.Errorf("create cardivore home: %w", err)
	}
	if err := os.MkdirAll(paths.HandoffsDir, 0o755); err != nil {
		return Paths{}, fmt.Errorf("create handoffs dir: %w", err)
	}

	if err := migrateLegacyDB(legacyDBPath, paths.DBPath); err != nil {
		return Paths{}, fmt.Errorf("migrate legacy database: %w", err)
	}

	if _, err := os.Stat(paths.AgentsMD); os.IsNotExist(err) {
		if err := os.WriteFile(paths.AgentsMD, []byte(DefaultAgentsMD), 0o644); err != nil {
			return Paths{}, fmt.Errorf("seed AGENTS.md: %w", err)
		}
	}

	return paths, nil
}

func migrateLegacyDB(legacyDBPath, targetDBPath string) error {
	legacyDBPath = strings.TrimSpace(legacyDBPath)
	if legacyDBPath == "" || filepath.Clean(legacyDBPath) == filepath.Clean(targetDBPath) {
		return nil
	}
	if _, err := os.Stat(targetDBPath); err == nil {
		return nil
	}
	if _, err := os.Stat(legacyDBPath); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}

	// Copy main DB plus any SQLite WAL/SHM sidecars so uncheckpointed writes are preserved non-destructively.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		src := legacyDBPath + suffix
		if _, err := os.Stat(src); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		if err := copyFileAtomic(src, targetDBPath+suffix); err != nil {
			return err
		}
	}
	return nil
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".migrating"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
