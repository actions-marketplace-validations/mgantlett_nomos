package physast

import (
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polyast"
)

var leafProcessExitRe = regexp.MustCompile(`\b(?:os\.Exit|log\.Fatal(?:f|ln)?|panic|process\.exit|sys\.exit|os\._exit|std::process::exit|System\.exit|Environment\.Exit|Kernel\.exit|die)\s*\(`)

var auxiliaryLeafDirs = map[string]bool{
	"telemetry": true, "analytics": true, "metrics": true, "webhook": true, "webhooks": true,
	"notify": true, "notifications": true, "plugins": true, "integrations": true, "auditlog": true,
}

// ScanSingleFileWave2ABreaches evaluates flow_causality and error_conservation on one file for <15ms radar hooks.
func ScanSingleFileWave2ABreaches(relFile string, data, base []byte, hasBase bool, rules []config.ArchitectureBoundaryRule) []string {
	cur := map[string][]byte{relFile: data}
	baseFlow, baseErr := make(map[string]bool), make(map[string]bool)
	if hasBase {
		bm := map[string][]byte{relFile: base}
		for _, bf := range ScanCorpusFlowCausality(bm) {
			baseFlow[bf.Function+"|"+bf.Kind] = true
		}
		for _, be := range ScanCorpusErrorConservation(bm, rules) {
			baseErr[be.Function+"|"+be.Kind] = true
		}
	}
	var breaches []string
	for _, f := range ScanCorpusFlowCausality(cur) {
		if !baseFlow[f.Function+"|"+f.Kind] {
			breaches = append(breaches, "flow_causality: "+FormatFlowCausalityFinding(f))
		}
	}
	for _, e := range ScanCorpusErrorConservation(cur, rules) {
		if !baseErr[e.Function+"|"+e.Kind] {
			breaches = append(breaches, "error_conservation: "+FormatErrorConservationFinding(e))
		}
	}
	return breaches
}

func scanLeafProcessExits(rel, lang string, data []byte) []ErrorConservationFinding {
	cleaned := polyast.StripSourceForPhysics(lang, string(data))
	lines := strings.Split(cleaned, "\n")
	var out []ErrorConservationFinding
	for i, line := range lines {
		if leafProcessExitRe.MatchString(line) {
			out = append(out, ErrorConservationFinding{
				File: rel, Line: i + 1, Function: filepath.Base(rel), Kind: kindLeafProcessExit,
				Detail: "auxiliary bulkhead leaf invokes process exit or panic",
			})
		}
	}
	return out
}

func isAuxiliaryOrBulkheadFile(rel string, rules []config.ArchitectureBoundaryRule) bool {
	slash := filepath.ToSlash(filepath.Clean(rel))
	for _, r := range rules {
		if r.Bulkhead && matchBulkheadGlob(r.From, slash) {
			return true
		}
	}
	low := strings.ToLower(slash)
	if strings.HasPrefix(low, "cmd/") || strings.Contains(low, "/cmd/") || strings.HasSuffix(low, "/main.go") || low == "main.go" {
		return false
	}
	for _, seg := range strings.Split(polyast.DirOfSlashPath(low), "/") {
		if auxiliaryLeafDirs[seg] {
			return true
		}
	}
	return false
}

func matchBulkheadGlob(pattern, slashRel string) bool {
	cleanPat := strings.TrimPrefix(strings.TrimSpace(filepath.ToSlash(pattern)), "./")
	cleanRel := strings.TrimPrefix(slashRel, "./")
	if strings.HasSuffix(cleanPat, "/**") {
		pfx := strings.TrimSuffix(cleanPat, "/**")
		return cleanRel == pfx || strings.HasPrefix(cleanRel, pfx+"/")
	}
	ok, err := path.Match(cleanPat, cleanRel)
	return err == nil && ok
}
