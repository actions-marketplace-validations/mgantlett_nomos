// Package prproof builds and renders test-deletion approval audits for Pull Request proof receipts (Law 2 & Law 4).
// @intent nomos_intent_traceability_spec.md
package prproof

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
)

func buildTestDeletionAudit(absTarget, baseRef string) *TestDeletionAudit {
	enforce := true
	var approvals []string
	cfg, err := config.LoadConfig(filepath.Join(absTarget, constants.FileNomosYAML))
	if err == nil && cfg != nil {
		enforce = cfg.Governance.QualityGates.IsForbidAssertionWeakeningEnabled()
		approvals = cfg.Governance.QualityGates.ApprovedTestDeletions
	}
	deletedFiles, deletedCases, approved := sensorsummary.AuditGitTestDeletions(absTarget, baseRef, approvals)
	unapproved := len(deletedFiles) + len(deletedCases)
	return &TestDeletionAudit{
		DeletedFiles:      deletedFiles,
		DeletedCases:      deletedCases,
		ApprovedDeletions: approved,
		UnapprovedCount:   unapproved,
		ApprovalRequired:  enforce && unapproved > 0,
	}
}

func formatTestDeletionTableRow(audit *TestDeletionAudit) string {
	if audit == nil {
		return ""
	}
	switch {
	case audit.ApprovalRequired:
		return fmt.Sprintf("| **Test Deletion Guard** | `APPROVAL REQUIRED (%d unapproved test deletion(s))` |\n", audit.UnapprovedCount)
	case len(audit.ApprovedDeletions) > 0:
		return fmt.Sprintf("| **Test Deletion Guard** | `APPROVED (%d approved via nomos.yaml)` |\n", len(audit.ApprovedDeletions))
	case audit.UnapprovedCount > 0:
		return fmt.Sprintf("| **Test Deletion Guard** | `ADVISORY (%d test deletion(s); ratchet disabled)` |\n", audit.UnapprovedCount)
	default:
		return "| **Test Deletion Guard** | `0 deleted (clean)` |\n"
	}
}

func formatTestDeletionDetails(audit *TestDeletionAudit) string {
	if audit == nil || (len(audit.DeletedFiles) == 0 && len(audit.DeletedCases) == 0) {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n### Test Deletions Requiring Explicit Approval\n\n")
	for _, f := range audit.DeletedFiles {
		fmt.Fprintf(&b, "- Deleted suite file: `%s`\n", f)
	}
	for _, c := range audit.DeletedCases {
		fmt.Fprintf(&b, "- Deleted test case: `%s`\n", c)
	}
	b.WriteString("\nRestore removed checks or record explicit human approval under `governance.quality_gates.approved_test_deletions` in `nomos.yaml`.\n")
	return b.String()
}
