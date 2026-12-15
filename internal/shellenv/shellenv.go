// Package shellenv repairs the process environment for GUI launches that do not inherit the user's shell setup.
package shellenv

import (
	"os"
	"strings"
)

// pathMarker brackets the PATH value in shell output so login banners and rc-file noise can be ignored.
const pathMarker = "__STEEL_SHELL_PATH__"

// extractMarkedValue returns the text between the first pair of pathMarker delimiters in out.
func extractMarkedValue(out string) (string, bool) {
	start := strings.Index(out, pathMarker)
	if start < 0 {
		return "", false
	}
	rest := out[start+len(pathMarker):]
	end := strings.Index(rest, pathMarker)
	if end < 0 {
		return "", false
	}
	return rest[:end], true
}

// mergePathLists returns preferred's entries followed by any entries of fallback not already present, without empties.
func mergePathLists(preferred, fallback string) string {
	sep := string(os.PathListSeparator)
	seen := map[string]bool{}
	var merged []string
	for _, list := range []string{preferred, fallback} {
		for _, dir := range strings.Split(list, sep) {
			if dir == "" || seen[dir] {
				continue
			}
			seen[dir] = true
			merged = append(merged, dir)
		}
	}
	return strings.Join(merged, sep)
}
