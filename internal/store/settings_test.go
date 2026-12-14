package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGlobalContextPreservesExternalEdits(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SaveGlobalContext("", "original"); err != nil {
		t.Fatal(err)
	}
	const external = "# Rules\r\n  Keep indentation.  \r\n<!-- note -->\r\n"
	if err := os.WriteFile(filepath.Join(st.DataDir(), "AGENTS.md"), []byte(external), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveGlobalContext("original", "stale draft"); err == nil {
		t.Fatal("expected conflict after external edit")
	}
	if got, err := st.GetGlobalContext(); err != nil || got != external {
		t.Fatalf("external content changed: %q, %v", got, err)
	}
}

func TestModelConfigRoundTrip(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	// Fresh DB returns an empty config with an initialized map.
	got, err := st.GetModelConfig()
	if err != nil {
		t.Fatalf("GetModelConfig (empty): %v", err)
	}
	if got.DefaultProviderID != "" || got.DefaultModelID != "" || len(got.ProviderDefaults) != 0 || got.ProviderDefaults == nil {
		t.Fatalf("unexpected empty ModelConfig: %+v", got)
	}

	want := ModelConfig{
		DefaultProviderID: "claude",
		DefaultModelID:    "sonnet",
		DefaultEffort:     "low",

		DisableTitleGeneration: true,
		TitleProviderID:        "gemini",
		TitleModelID:           "carbon",
		TitleEffort:            "medium",

		ProviderDefaults: map[string]string{
			"gemini": "hydrogen",
			"claude": "sonnet",
			"cursor": "auto",
		},
		ProviderEfforts: map[string]string{
			"gemini": "xhigh",
			"claude": "low",
		},
	}
	saved, err := st.SaveModelConfig(want)
	if err != nil {
		t.Fatalf("SaveModelConfig: %v", err)
	}
	if saved.DefaultProviderID != "claude" || saved.DefaultModelID != "sonnet" || saved.DefaultEffort != "low" || saved.ProviderDefaults["cursor"] != "auto" || saved.ProviderEfforts["gemini"] != "xhigh" {
		t.Fatalf("unexpected saved ModelConfig: %+v", saved)
	}

	reloaded, err := st.GetModelConfig()
	if err != nil {
		t.Fatalf("GetModelConfig (reloaded): %v", err)
	}
	if reloaded.DefaultProviderID != want.DefaultProviderID || reloaded.DefaultModelID != want.DefaultModelID || reloaded.DefaultEffort != want.DefaultEffort {
		t.Fatalf("overall default mismatch: got %+v, want %+v", reloaded, want)
	}
	if !reloaded.DisableTitleGeneration || reloaded.TitleProviderID != want.TitleProviderID ||
		reloaded.TitleModelID != want.TitleModelID || reloaded.TitleEffort != want.TitleEffort {
		t.Fatalf("title preferences mismatch: got %+v, want %+v", reloaded, want)
	}
	for k, v := range want.ProviderDefaults {
		if reloaded.ProviderDefaults[k] != v {
			t.Fatalf("provider default %q mismatch: got %q, want %q", k, reloaded.ProviderDefaults[k], v)
		}
	}

	// Overwrite with updated values and confirm upsert replaces cleanly.
	updated, err := st.SaveModelConfig(ModelConfig{
		DefaultProviderID: "cursor",
		DefaultModelID:    "opus",
		ProviderDefaults: map[string]string{
			"cursor": "opus",
			"  ":     "ignored",
		},
	})
	if err != nil {
		t.Fatalf("SaveModelConfig (update): %v", err)
	}
	if updated.DefaultProviderID != "cursor" || updated.DefaultModelID != "opus" || len(updated.ProviderDefaults) != 1 {
		t.Fatalf("unexpected updated ModelConfig: %+v", updated)
	}

	// Verify config.json is materialized in the data dir and manual edits are honored on read.
	cfgPath := filepath.Join(st.DataDir(), "config.json")
	manual := `{"defaultProviderId":"gemini","defaultModelId":"neon","defaultEffort":"xhigh","providerDefaults":{"gemini":"neon"},"providerEfforts":{"gemini":"xhigh"}}`
	if err := os.WriteFile(cfgPath, []byte(manual), 0o600); err != nil {
		t.Fatalf("write manual config.json: %v", err)
	}
	fromFile, err := st.GetModelConfig()
	if err != nil {
		t.Fatalf("GetModelConfig (from config.json): %v", err)
	}
	if fromFile.DefaultProviderID != "gemini" || fromFile.DefaultEffort != "xhigh" {
		t.Fatalf("expected manual config.json override, got %+v", fromFile)
	}
	if fromFile.DisableTitleGeneration || fromFile.TitleProviderID != "" {
		t.Fatal("legacy configs should generate titles using the overall default")
	}
}
