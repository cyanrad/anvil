package shellenv

import (
	"os"
	"strings"
	"testing"
)

func TestExtractMarkedValueIgnoresShellNoise(t *testing.T) {
	out := "Last login: today\n" + pathMarker + "/opt/homebrew/bin:/usr/bin" + pathMarker + "\nbye\n"
	got, ok := extractMarkedValue(out)
	if !ok || got != "/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("extractMarkedValue = %q, %v", got, ok)
	}
	if _, ok := extractMarkedValue("no markers here"); ok {
		t.Fatal("expected no value without markers")
	}
	if _, ok := extractMarkedValue(pathMarker + "unterminated"); ok {
		t.Fatal("expected no value without closing marker")
	}
}

func TestMergePathListsPrefersLoginEntriesAndDedupes(t *testing.T) {
	sep := string(os.PathListSeparator)
	login := strings.Join([]string{"/opt/homebrew/bin", "/usr/bin", "", "/Users/me/.local/bin"}, sep)
	current := strings.Join([]string{"/usr/bin", "/bin", "/usr/sbin"}, sep)
	got := mergePathLists(login, current)
	want := strings.Join([]string{"/opt/homebrew/bin", "/usr/bin", "/Users/me/.local/bin", "/bin", "/usr/sbin"}, sep)
	if got != want {
		t.Fatalf("mergePathLists = %q, want %q", got, want)
	}
}
