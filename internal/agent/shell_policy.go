package agent

import "strings"

type shellCommandMode int

const (
	shellModeReadOnly shellCommandMode = iota
	shellModeBuildTest
	shellModeWorkspaceMutating
)

// isInPlaceShellFileEdit detects shell commands that mutate repository source files in-place
// (e.g. `sed -i`, `perl -pi`) and would otherwise bypass native per-file write locks.
// Commands explicitly scoped to OS temp directories (e.g. isolated E2E test harnesses) are allowed.
func isInPlaceShellFileEdit(cmd string) bool {
	low := strings.ToLower(cmd)
	if isTempDirScopedCommand(low) {
		return false
	}
	for _, seg := range splitShellSegments(low) {
		fields := stripShellSegmentWrappers(strings.Fields(seg))
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case "sed":
			for _, f := range fields[1:] {
				if f == "-i" || (strings.HasPrefix(f, "-i") && !strings.HasPrefix(f, "--")) || strings.HasPrefix(f, "--in-place") {
					return true
				}
			}
		case "perl":
			for _, f := range fields[1:] {
				if strings.HasPrefix(f, "-") && !strings.HasPrefix(f, "--") && strings.Contains(f, "i") {
					return true
				}
			}
		}
	}
	return false
}

func isTempDirScopedCommand(lowCmd string) bool {
	return strings.Contains(lowCmd, "appdata/local/temp") ||
		strings.Contains(lowCmd, `appdata\local\temp`) ||
		strings.Contains(lowCmd, "/tmp/") ||
		strings.Contains(lowCmd, "$tmpdir") ||
		strings.Contains(lowCmd, "%temp%")
}

// classifyShellCommand partitions shell commands into:
//   - shellModeReadOnly: no barrier (parallel inspection)
//   - shellModeBuildTest: serializes against other shell commands without blocking sibling file edits
//   - shellModeWorkspaceMutating: exclusive workspace barrier blocking both shell commands and file edits
func classifyShellCommand(cmd string) shellCommandMode {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return shellModeReadOnly
	}
	if isSingleReadOnlyShellSegment(trimmed) {
		return shellModeReadOnly
	}
	if hasUnsafeRedirection(trimmed) {
		return shellModeWorkspaceMutating
	}
	segments := splitShellSegments(trimmed)
	if len(segments) == 0 {
		return shellModeWorkspaceMutating
	}
	allReadOnlyOrNav := true
	for _, seg := range segments {
		segMode := classifySingleShellSegment(seg)
		if segMode == shellModeWorkspaceMutating {
			return shellModeWorkspaceMutating
		}
		if segMode == shellModeBuildTest {
			allReadOnlyOrNav = false
		}
	}
	if allReadOnlyOrNav {
		return shellModeReadOnly
	}
	return shellModeBuildTest
}

func hasUnsafeRedirection(cmd string) bool {
	cleaned := cmd
	for _, safe := range []string{
		"2>&1", "1>&2", ">/dev/null", "2>/dev/null", "1>/dev/null",
		"> /dev/null", "2> /dev/null", ">$null", "2>$null", "> $null", "2> $null",
	} {
		cleaned = strings.ReplaceAll(cleaned, safe, " ")
	}
	return strings.Contains(cleaned, ">")
}

func splitShellSegments(cmd string) []string {
	normalized := cmd
	for _, sep := range []string{"&&", "||", ";", "\n", "|"} {
		normalized = strings.ReplaceAll(normalized, sep, "\x00")
	}
	raw := strings.Split(normalized, "\x00")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func stripShellSegmentWrappers(fields []string) []string {
	for len(fields) > 0 {
		tok := strings.ToLower(strings.Trim(fields[0], "{}()"))
		if tok == "" || tok == "{" || tok == "}" {
			fields = fields[1:]
			continue
		}
		// Unwrap PowerShell `if ($?) { <cmd> }` guards.
		if tok == "if" && len(fields) >= 2 && strings.Contains(fields[1], "$?") {
			fields = fields[2:]
			continue
		}
		// Strip leading KEY=VALUE env assignments (e.g. CGO_ENABLED=0 go test ./...).
		if strings.Contains(fields[0], "=") && !strings.HasPrefix(fields[0], "-") {
			fields = fields[1:]
			continue
		}
		fields[0] = strings.TrimLeft(fields[0], "{(")
		break
	}
	if len(fields) > 0 {
		last := len(fields) - 1
		fields[last] = strings.TrimRight(fields[last], "})")
		if fields[last] == "" {
			fields = fields[:last]
		}
	}
	return fields
}

func isSingleReadOnlyShellSegment(cmd string) bool {
	for _, token := range []string{">", ">>", ";", "&&", "||", "\n", "|"} {
		if strings.Contains(cmd, token) {
			return false
		}
	}
	return classifySingleShellSegment(cmd) == shellModeReadOnly
}

func classifySingleShellSegment(seg string) shellCommandMode {
	fields := stripShellSegmentWrappers(strings.Fields(seg))
	if len(fields) == 0 {
		return shellModeReadOnly
	}
	first := strings.ToLower(fields[0])
	switch first {
	case "ls", "dir", "pwd", "cat", "type", "head", "tail", "wc", "rg", "grep", "where", "which",
		"cd", "set-location", "pushd", "popd", "echo", "true", "exit",
		"get-content", "get-childitem", "select-string", "select-object", "test-path", "get-location":
		return shellModeReadOnly
	case "git":
		if len(fields) < 2 {
			return shellModeReadOnly
		}
		sub := strings.ToLower(fields[1])
		switch sub {
		case "status", "diff", "log", "show", "rev-parse", "describe", "ls-files":
			return shellModeReadOnly
		case "branch":
			for _, arg := range fields[2:] {
				low := strings.ToLower(arg)
				if low == "-d" || low == "-m" || low == "-c" || strings.HasPrefix(low, "--delete") || strings.HasPrefix(low, "--move") {
					return shellModeWorkspaceMutating
				}
			}
			return shellModeReadOnly
		default:
			return shellModeWorkspaceMutating
		}
	case "go":
		if len(fields) >= 2 {
			switch strings.ToLower(fields[1]) {
			case "test", "vet", "build", "list", "version", "env":
				return shellModeBuildTest
			}
		}
		return shellModeWorkspaceMutating
	case "npm", "pnpm", "yarn":
		if len(fields) >= 2 {
			sub := strings.ToLower(fields[1])
			if sub == "test" {
				return shellModeBuildTest
			}
			if sub == "run" && len(fields) >= 3 {
				switch strings.ToLower(fields[2]) {
				case "check", "test", "build", "lint", "typecheck":
					return shellModeBuildTest
				}
			}
		}
		return shellModeWorkspaceMutating
	case "npx":
		if len(fields) >= 2 {
			switch strings.ToLower(fields[1]) {
			case "svelte-check", "tsc", "vitest", "jest":
				return shellModeBuildTest
			case "vite":
				if len(fields) >= 3 && strings.ToLower(fields[2]) == "build" {
					return shellModeBuildTest
				}
			}
		}
		return shellModeWorkspaceMutating
	case "svelte-check", "tsc", "vitest", "jest", "pytest":
		return shellModeBuildTest
	case "vite":
		if len(fields) >= 2 && strings.ToLower(fields[1]) == "build" {
			return shellModeBuildTest
		}
		return shellModeWorkspaceMutating
	case "cargo":
		if len(fields) >= 2 {
			switch strings.ToLower(fields[1]) {
			case "test", "check", "clippy", "build":
				return shellModeBuildTest
			}
		}
		return shellModeWorkspaceMutating
	case "node":
		if len(fields) >= 2 {
			arg := strings.ToLower(fields[1])
			if arg == "--test" || strings.HasSuffix(arg, ".test.ts") || strings.HasSuffix(arg, ".test.js") || strings.HasSuffix(arg, ".test.mjs") {
				return shellModeBuildTest
			}
		}
		return shellModeWorkspaceMutating
	default:
		return shellModeWorkspaceMutating
	}
}
