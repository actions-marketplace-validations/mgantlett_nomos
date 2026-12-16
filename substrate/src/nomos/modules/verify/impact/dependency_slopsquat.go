// @intent go_ssot_and_json_schema_spec.md #DependencyPolicyConfig
package impact

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
)

var (
	canonicalAnchorsByEco = map[string][]string{
		depEcoNode: {
			"express", "react", "react-dom", "lodash", "axios", "next", "zod", "typescript",
			"chalk", "commander", "dotenv", "prisma", "vitest", "eslint", "prettier", "webpack",
			"svelte", "tailwindcss", "fastify", "dayjs", "uuid", "minimist", "semver", "jsonwebtoken",
		},
		depEcoPython: {
			"requests", "fastapi", "pydantic", "numpy", "pandas", "sqlalchemy", "pytest",
			"httpx", "uvicorn", "boto3", "flask", "django", "cryptography", "pillow", "scipy",
			"click", "typer", "aiohttp", "celery", "redis", "pyyaml", "jinja2", "beautifulsoup4",
		},
		depEcoRust: {
			"serde", "tokio", "reqwest", "clap", "anyhow", "thiserror", "tracing", "axum",
			"rand", "regex", "chrono", "uuid", "hyper", "futures", "sqlx", "diesel", "actix-web",
		},
		depEcoGo: {
			"github.com/spf13/cobra", "golang.org/x/crypto", "golang.org/x/net", "golang.org/x/sync",
			"gopkg.in/yaml.v3", "github.com/stretchr/testify", "google.golang.org/grpc",
			"github.com/gin-gonic/gin", "github.com/google/uuid", "github.com/gorilla/mux",
		},
	}
	placeholderPrefixes = []string{
		"github.com/example/", "github.com/your-org/", "github.com/user/", "example.com/", "your-company/",
	}
	hallucinatedWrapperPrefixes = []string{"python-", "nodejs-", "rust-", "golang-"}
	hallucinatedWrapperSuffixes = []string{"-python", "-nodejs", "-golang"}
)

func normalizeDepKey(eco, name string) string {
	clean := strings.ToLower(strings.TrimSpace(name))
	if eco == depEcoPython || eco == depEcoRust {
		clean = strings.NewReplacer("_", "-", ".", "-").Replace(clean)
	}
	return clean
}

func scanSlopsquattingDeps(added []ManifestDep, trusted []string) []string {
	trustedSet := make(map[string]bool, len(trusted))
	for _, t := range trusted {
		trustedSet[strings.ToLower(strings.TrimSpace(t))] = true
	}
	var out []string
	for _, d := range added {
		norm := normalizeDepKey(d.Ecosystem, d.Name)
		if trustedSet[strings.ToLower(strings.TrimSpace(d.Name))] || trustedSet[norm] {
			continue
		}
		if reason := detectSlopsquatReason(d.Ecosystem, d.Name, norm); reason != "" {
			out = append(out, fmt.Sprintf(
				"%s: suspected slopsquatting dependency %q (%s) [remedy: verify canonical package name or allowlist via boundary.dependency_policy.trusted_packages]",
				d.Manifest, d.Name, reason,
			))
		}
	}
	return out
}

func detectSlopsquatReason(eco, rawName, norm string) string {
	if reason := detectMalformedPackageName(rawName); reason != "" {
		return reason
	}
	anchors := canonicalAnchorsByEco[eco]
	anchorSet := make(map[string]bool, len(anchors))
	for _, a := range anchors {
		anchorSet[normalizeDepKey(eco, a)] = true
	}
	if anchorSet[norm] {
		return ""
	}
	if wrapped := matchHallucinatedWrapper(norm, anchorSet); wrapped != "" {
		return fmt.Sprintf("AI wrapper hallucination around canonical %q", wrapped)
	}
	for _, anchor := range anchors {
		if damerauLevenshteinDistance(norm, normalizeDepKey(eco, anchor)) == 1 {
			return fmt.Sprintf("edit distance 1 from canonical %q", anchor)
		}
	}
	return ""
}

func detectMalformedPackageName(rawName string) string {
	for _, r := range rawName {
		if r > unicode.MaxASCII || unicode.IsControl(r) {
			return "non-ASCII or homoglyph character in package name"
		}
	}
	lowerRaw := strings.ToLower(strings.TrimSpace(rawName))
	if strings.Contains(lowerRaw, "--") || strings.Contains(lowerRaw, "__") {
		return "malformed repeated separator in package name"
	}
	for _, pref := range placeholderPrefixes {
		if strings.HasPrefix(lowerRaw, pref) {
			return "placeholder example module path"
		}
	}
	return ""
}

func matchHallucinatedWrapper(norm string, anchorSet map[string]bool) string {
	for _, pref := range hallucinatedWrapperPrefixes {
		if base, ok := strings.CutPrefix(norm, pref); ok && anchorSet[base] {
			return base
		}
	}
	for _, suf := range hallucinatedWrapperSuffixes {
		if base, ok := strings.CutSuffix(norm, suf); ok && anchorSet[base] {
			return base
		}
	}
	return ""
}

func damerauLevenshteinDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if absDiffInt(la, lb) > 1 {
		return 2
	}
	dp := make([][]int, la+1)
	for i := range dp {
		dp[i] = make([]int, lb+1)
		dp[i][0] = i
	}
	for j := 0; j <= lb; j++ {
		dp[0][j] = j
	}
	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			val := min(dp[i-1][j]+1, min(dp[i][j-1]+1, dp[i-1][j-1]+cost))
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				val = min(val, dp[i-2][j-2]+1)
			}
			dp[i][j] = val
		}
	}
	return dp[la][lb]
}

func absDiffInt(a, b int) int {
	if a > b {
		return a - b
	}
	return b - a
}

func checkOfflineLicenseViolations(
	root, slashRel, manifestLicense string,
	added []ManifestDep,
	allowed []string,
) []string {
	allowSet := make(map[string]bool, len(allowed))
	for _, lic := range allowed {
		if clean := strings.ToUpper(strings.TrimSpace(lic)); clean != "" {
			allowSet[clean] = true
		}
	}
	var out []string
	if manifestLicense != "" && !isSPDXExpressionAllowed(manifestLicense, allowSet) {
		out = append(out, fmt.Sprintf(
			"%s: license %q violates boundary.dependency_policy.allowed_licenses [remedy: use an allowlisted SPDX license]",
			slashRel, manifestLicense,
		))
	}
	for _, d := range added {
		if msg := checkAddedNodePackageLicense(root, slashRel, d, allowSet); msg != "" {
			out = append(out, msg)
		}
	}
	return out
}

func checkAddedNodePackageLicense(root, slashRel string, d ManifestDep, allowSet map[string]bool) string {
	if d.Ecosystem != depEcoNode {
		return ""
	}
	depPkgPath := filepath.Join(root, filepath.Dir(filepath.FromSlash(slashRel)), "node_modules", filepath.FromSlash(d.Name), "package.json")
	raw, err := os.ReadFile(depPkgPath)
	if err != nil {
		return ""
	}
	var doc struct {
		License string `json:"license"`
	}
	if json.Unmarshal(raw, &doc) != nil || strings.TrimSpace(doc.License) == "" {
		return ""
	}
	if isSPDXExpressionAllowed(doc.License, allowSet) {
		return ""
	}
	return fmt.Sprintf(
		"%s: added package %q carries disallowed license %q [remedy: replace package or approve license in nomos.yaml on main]",
		slashRel, d.Name, doc.License,
	)
}

func isSPDXExpressionAllowed(expr string, allowSet map[string]bool) bool {
	clean := strings.TrimSpace(strings.Trim(expr, "()"))
	if clean == "" {
		return true
	}
	if orParts := splitSPDXKeyword(clean, "OR"); len(orParts) > 1 {
		for _, part := range orParts {
			if isSPDXExpressionAllowed(part, allowSet) {
				return true
			}
		}
		return false
	}
	if andParts := splitSPDXKeyword(clean, "AND"); len(andParts) > 1 {
		for _, part := range andParts {
			if !isSPDXExpressionAllowed(part, allowSet) {
				return false
			}
		}
		return true
	}
	return allowSet[strings.ToUpper(clean)]
}

func splitSPDXKeyword(expr, kw string) []string {
	var parts, cur []string
	for _, tok := range strings.Fields(expr) {
		if strings.EqualFold(tok, kw) {
			parts = append(parts, strings.Join(cur, " "))
			cur = nil
			continue
		}
		cur = append(cur, tok)
	}
	if len(cur) > 0 {
		parts = append(parts, strings.Join(cur, " "))
	}
	return parts
}

// CheckDependencyPolicyDowngrade rejects worktree nomos.yaml mutations that weaken trunk boundary.dependency_policy (#DependencyPolicyConfig).
func CheckDependencyPolicyDowngrade(trunkCfg, wtCfg *config.EcosystemConfig) string {
	if trunkCfg == nil || wtCfg == nil || trunkCfg.Governance.Boundary.DependencyPolicy == nil {
		return ""
	}
	tp := trunkCfg.Governance.Boundary.DependencyPolicy
	wp := wtCfg.Governance.Boundary.DependencyPolicy
	if wp == nil {
		return "worktree nomos.yaml illegally removes governance.boundary.dependency_policy from trunk baseline"
	}
	if msg := checkDepBudgetAndFlagsDowngrade(tp, wp); msg != "" {
		return msg
	}
	return checkDepAllowlistDowngrade(tp, wp)
}

func checkDepBudgetAndFlagsDowngrade(tp, wp *config.DependencyPolicyConfig) string {
	if tp.MaxNewDependencies != nil && (wp.MaxNewDependencies == nil || *wp.MaxNewDependencies > *tp.MaxNewDependencies) {
		return "worktree nomos.yaml illegally relaxes governance.boundary.dependency_policy.max_new_dependencies from trunk baseline"
	}
	if tp.MaxLockfileChurn > 0 && (wp.MaxLockfileChurn == 0 || wp.MaxLockfileChurn > tp.MaxLockfileChurn) {
		return "worktree nomos.yaml illegally relaxes governance.boundary.dependency_policy.max_lockfile_churn from trunk baseline"
	}
	if tp.RequirePinned && !wp.RequirePinned {
		return "worktree nomos.yaml illegally disables governance.boundary.dependency_policy.require_pinned from trunk baseline"
	}
	if tp.IsSlopsquattingGuardEnabled() && !wp.IsSlopsquattingGuardEnabled() {
		return "worktree nomos.yaml illegally disables governance.boundary.dependency_policy.guard_slopsquatting from trunk baseline"
	}
	return ""
}

func checkDepAllowlistDowngrade(tp, wp *config.DependencyPolicyConfig) string {
	if hasUnapprovedStringExpansion(tp.TrustedPackages, wp.TrustedPackages) {
		return "worktree nomos.yaml illegally expands governance.boundary.dependency_policy.trusted_packages from trunk baseline"
	}
	if len(tp.AllowedLicenses) > 0 && (len(wp.AllowedLicenses) == 0 || hasUnapprovedStringExpansion(tp.AllowedLicenses, wp.AllowedLicenses)) {
		return "worktree nomos.yaml illegally expands or clears governance.boundary.dependency_policy.allowed_licenses from trunk baseline"
	}
	return ""
}

func hasUnapprovedStringExpansion(trunkList, wtList []string) bool {
	allowed := make(map[string]bool, len(trunkList))
	for _, s := range trunkList {
		allowed[strings.ToLower(strings.TrimSpace(s))] = true
	}
	for _, s := range wtList {
		if !allowed[strings.ToLower(strings.TrimSpace(s))] {
			return true
		}
	}
	return false
}
