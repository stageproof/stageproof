package main

import "strings"

// formatFlagError rejects a --format value the report writer does not know.
// md, github, and gitlab-mr stay accepted spellings of markdown.
func formatFlagError(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "text", "json", "sarif", "markdown", "md", "github", "gitlab-mr":
		return ""
	default:
		return "error: --format must be text, markdown, json, or sarif"
	}
}

// applyModeFlag reports whether --apply-mode turns server-side apply on.
// An empty value is client-side, the same as omitting the flag.
func applyModeFlag(mode string) (ssa bool, ok bool) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "client":
		return false, true
	case "ssa", "server-side":
		return true, true
	default:
		return false, false
	}
}
