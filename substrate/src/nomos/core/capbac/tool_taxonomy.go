// Package capbac provides shell wrapper and agent tool-action classification primitives.
package capbac

import (
	"path/filepath"
	"strings"
)

var shellWrapperBins = map[string]bool{
	"env":     true,
	"command": true,
	"nohup":   true,
	"nice":    true,
	"sudo":    true,
	"exec":    true,
	"timeout": true,
}

var exploratoryReadOrSearchTools = map[string]bool{
	"read":                true,
	"read_file":           true,
	"view_file":           true,
	"view_file_outline":   true,
	"view_code_item":      true,
	"grep":                true,
	"grep_search":         true,
	"search_file_content": true,
	"ripgrep":             true,
	"rg":                  true,
	"glob":                true,
	"find_by_name":        true,
	"list":                true,
	"list_dir":            true,
	"list_directory":      true,
	"ls":                  true,
	"lsp":                 true,
	"search":              true,
	"codebase_search":     true,
}

// IsShellWrapperBinary reports whether exe (or path basename) is a POSIX command-prefix wrapper binary.
func IsShellWrapperBinary(exe string) bool {
	trimmed := strings.TrimSpace(exe)
	if trimmed == "" {
		return false
	}
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(trimmed, `\`, "/")))
	return shellWrapperBins[base]
}

// IsExploratoryReadOrSearchTool reports whether toolName is a read-only file inspection or codebase search tool.
func IsExploratoryReadOrSearchTool(toolName string) bool {
	lower := strings.ToLower(strings.TrimSpace(toolName))
	if lower == "" {
		return false
	}
	if exploratoryReadOrSearchTools[lower] {
		return true
	}
	return strings.HasPrefix(lower, "read_") || strings.HasPrefix(lower, "view_") || strings.HasPrefix(lower, "list_")
}
