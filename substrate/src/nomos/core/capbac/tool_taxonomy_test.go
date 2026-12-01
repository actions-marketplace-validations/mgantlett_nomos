package capbac

import "testing"

func TestToolAndShellWrapperTaxonomy(t *testing.T) {
	if !IsShellWrapperBinary("sudo") || !IsShellWrapperBinary("/usr/bin/env") || IsShellWrapperBinary("git") {
		t.Fatal("unexpected IsShellWrapperBinary classification")
	}
	if !IsExploratoryReadOrSearchTool("grep_search") || !IsExploratoryReadOrSearchTool("Read") || IsExploratoryReadOrSearchTool("edit_file") {
		t.Fatal("unexpected IsExploratoryReadOrSearchTool classification")
	}
}
