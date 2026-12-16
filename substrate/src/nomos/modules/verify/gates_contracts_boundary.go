package verify

import (
	"bufio"
	"encoding/json"
	"fmt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/astdebt"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/impact"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/intentlint"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/polygate/presets"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/sensorsummary"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/verify/vscope"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/i18n"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

func init() {
	RegisterGate("contract_parity", func() vscope.Gate { return &ContractParityGate{} })
	RegisterGate("infra_ingress", func() vscope.Gate { return &InfraPortIngressGate{} })
}

func resolveBoundaryRoot(ctx *vscope.VerifyContext) string {
	root := vscope.ResolveTargetRoot(ctx)
	if strings.Contains(filepath.ToSlash(root), "/worktrees/") {
		return root
	}
	if repoRoot, err := workspace.FindRepoRoot(root); err == nil && repoRoot != "" {
		return repoRoot
	}
	return root
}

// ContractParityGate verifies compiled Go SSoT and JSON Schema contract parity (Cell 4.2, Law 4).
type ContractParityGate struct{}

// Name returns the canonical display name of the contract schema integrity gate.
func (g *ContractParityGate) Name() string { return "Contract Schema Integrity Invariant" }

// Evaluate validates JSON Schema artifacts against compiled Go SSoT structures and backend packages.
// @intent nomos_intent_traceability_spec.md #ContractsConfig
func (g *ContractParityGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name()}
	root := resolveBoundaryRoot(ctx)
	cfg := vscope.ResolveVerifyConfig(ctx)
	cb := cfg.Governance.QualityGates.GetContractsBoundary()
	if len(cb.Presets) > 0 {
		if presetIssues := presets.EvaluatePolyglotBoundaryPresets(root, cb.Presets, cfg.Governance.QualityGates.Exclude); len(presetIssues) > 0 {
			return spec.Fail(
				fmt.Sprintf("polyglot contract preset drift detected: %s", strings.Join(presetIssues, "; ")),
				"align consumer routes, SQL columns, Protobuf RPCs, and DTO fields with declared contract sources (Law 4)",
			), nil
		}
	}
	contracts := cb.Contracts
	if !contracts.Enabled {
		if len(cb.Presets) > 0 {
			return spec.Pass(fmt.Sprintf("polyglot contract presets verified: %d preset boundary rule(s) in parity", len(cb.Presets))), nil
		}
		return spec.Pass("contract boundary verification disabled in configuration (skip)"), nil
	}
	schemaFiles := resolveContractSchemaFiles(root, contracts.SchemaFiles)
	if !hasContractBoundaryScope(root, contracts.SchemaFiles) {
		return spec.Pass("no contract schema scope detected; skipping contract schema verification in brownfield repository"), nil
	}
	if schemaIssue := verifySchemaArtifacts(root, schemaFiles); schemaIssue != "" {
		return spec.Fail(fmt.Sprintf("contract schema verification failed: %s", schemaIssue), "regenerate nomos.schema.json from config.GenerateConfigJSONSchema() or fix schema_files in nomos.yaml (Law 4)"), nil
	}
	if i18nIssues := i18n.VerifyRepoI18nCatalogs(root); len(i18nIssues) > 0 {
		return spec.Fail(fmt.Sprintf("i18n catalog parity failed: %s", strings.Join(i18nIssues, "; ")), "align catalogs/pl.json keys, placeholders, Polish plural forms, and punctuation with catalogs/en.json (Law 4)"), nil
	}
	backendCount, bErr := countPolyglotFiles(root, contracts.BackendRoots)
	if len(contracts.BackendRoots) > 0 && (bErr != nil || backendCount == 0) {
		return spec.Fail(fmt.Sprintf("contract schema verification failed: 0 polyglot backend files discovered in roots %v", contracts.BackendRoots), "ensure backend roots contain polyglot source files"), nil
	}
	if wireIssue := sensorsummary.VerifyCorpusWireBoundaryScoped(ctx, root); wireIssue != "" {
		return spec.Fail(fmt.Sprintf("contract schema verification failed: %s", wireIssue), "replace Record<string, any|unknown>, dict[str, Any], and map[string]any DTO escape hatches with typed contracts and align snake_case wire keys to compiled json tags (Law 4)"), nil
	}
	return evaluateEngineParity(spec, ctx, root, len(schemaFiles), backendCount)
}

func resolveContractSchemaFiles(root string, configured []string) []string {
	if len(configured) > 0 {
		return configured
	}
	if vscope.FileExists(filepath.Join(root, "nomos.schema.json")) {
		return []string{"nomos.schema.json"}
	}
	return nil
}

func verifySchemaArtifacts(root string, schemaFiles []string) string {
	for _, relPath := range schemaFiles {
		fullPath := filepath.Join(root, relPath)
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return fmt.Sprintf("missing or unreadable schema artifact %s", relPath)
		}
		if !json.Valid(data) {
			return fmt.Sprintf("invalid JSON syntax in schema artifact %s", relPath)
		}
		if filepath.Base(relPath) == "nomos.schema.json" {
			if issue := astdebt.VerifyNomosSchemaArtifact(root, data); issue != "" {
				return issue
			}
		}
	}
	return ""
}

func evaluateEngineParity(spec vscope.GateIdentity, ctx *vscope.VerifyContext, root string, schemaCount, backendCount int) (*vscope.GateResult, error) {
	engines := AuditArchitecturalEngines(root)
	var missingEngines []string
	implementedCount := 0
	for _, eng := range engines {
		if eng.IsImplemented {
			implementedCount++
		} else {
			missingEngines = append(missingEngines, eng.Name)
		}
	}
	if ctx.Strict && len(missingEngines) > 0 {
		return spec.Fail(
			fmt.Sprintf("contract schema verification failed: %d ungrounded architectural engine(s): %s", len(missingEngines), strings.Join(missingEngines, ", ")),
			"implement declared architectural engines in the configured substrate root or align engine contracts",
		), nil
	}
	msg := fmt.Sprintf("contract schema verified: %d JSON schema(s) and %d Go backend files in parity (%d/%d engines active",
		schemaCount, backendCount, implementedCount, len(engines))
	if len(missingEngines) > 0 {
		msg += fmt.Sprintf("; %d pending: %s)", len(missingEngines), strings.Join(missingEngines, ", "))
	} else {
		msg += ")"
	}
	return spec.Pass(msg), nil
}

// InfraPortIngressGate verifies environment variable usage and infrastructure ingress parity.
type InfraPortIngressGate struct{}

// Name returns the canonical display name of the infra port ingress gate.
func (g *InfraPortIngressGate) Name() string { return "Port Ingress Invariant" }

// Evaluate scans Go and polyglot source code for environment variable references and asserts declaration parity.
func (g *InfraPortIngressGate) Evaluate(ctx *vscope.VerifyContext) (*vscope.GateResult, error) {
	spec := vscope.GateIdentity{Name: g.Name()}
	root := resolveBoundaryRoot(ctx)
	cfg := vscope.ResolveVerifyConfig(ctx)
	infra := cfg.Governance.QualityGates.GetContractsBoundary().Infra
	if infra.IsExplicitlyDisabled() {
		return scopedGateResult(g.Name(), sensorsummary.ScopeConfigDisabled, "infra port ingress disabled in configuration (skip)", true), nil
	}
	declFiles, autoArmed := resolveInfraEnvDeclFiles(root, infra)
	if !infra.Enabled && !autoArmed {
		return scopedGateResult(g.Name(), sensorsummary.ScopeNotApplicable, "no .env.example or infra declarations detected (not applicable)", true), nil
	}
	diffScoped := isInfraDiffScoped(ctx, root, cfg)
	envVars, scannedFiles := findCodeEnvVars(ctx, root, diffScoped, cfg.Governance.QualityGates.Exclude)
	if diffScoped && scannedFiles == 0 {
		return scopedGateResult(g.Name(), sensorsummary.ScopeNoFilesInScope, "0 modified files in diff scope", true), nil
	}
	if (infra.FailOnOrphanEnv || autoArmed) && len(declFiles) > 0 {
		if failRes := checkInfraOrphanEnvVars(spec, root, declFiles, envVars); failRes != nil {
			return failRes, nil
		}
	}
	return spec.Pass(fmt.Sprintf("infra port ingress verified: %d environment variables inspected", len(envVars))), nil
}

func isInfraDiffScoped(ctx *vscope.VerifyContext, root string, cfg *config.EcosystemConfig) bool {
	if cfg == nil || cfg.Governance.QualityGates.StrictMode || vscope.ResolveEffectiveVerifyScope(ctx) != config.VerifyScopeDiff {
		return false
	}
	if !vscope.HasGitMetadata(root) {
		return false
	}
	return ctx == nil || (!ctx.AllFiles && !ctx.IsBaseline)
}

func resolveInfraEnvDeclFiles(root string, infra config.InfraConfig) ([]string, bool) {
	if len(infra.EnvDeclarations) > 0 {
		return infra.EnvDeclarations, false
	}
	if vscope.FileExists(filepath.Join(root, ".env.example")) {
		return []string{".env.example"}, true
	}
	return nil, false
}

func checkInfraOrphanEnvVars(spec vscope.GateIdentity, root string, declFiles []string, envVars map[string]bool) *vscope.GateResult {
	for _, declFile := range declFiles {
		declared, rErr := readDeclaredEnvVars(filepath.Join(root, declFile))
		if rErr != nil || len(declared) == 0 {
			continue
		}
		var missing []string
		for ev := range envVars {
			if !declared[ev] {
				missing = append(missing, ev)
			}
		}
		if len(missing) > 0 {
			sort.Strings(missing)
			return spec.Fail(fmt.Sprintf("infra port ingress detected %d undeclared environment variable(s) not in %s: %s", len(missing), declFile, strings.Join(missing, ", ")), "declare all runtime environment variables in .env.example (Law 5)")
		}
	}
	return nil
}

func hasContractBoundaryScope(root string, schemaFiles []string) bool {
	for _, sf := range schemaFiles {
		cand := filepath.Join(root, sf)
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			return true
		}
	}
	if vscope.FileExists(filepath.Join(root, "nomos.schema.json")) {
		return true
	}
	intentDir := filepath.Join(root, "intent")
	if fi, err := os.Stat(intentDir); err == nil && fi.IsDir() {
		return true
	}
	return false
}

func findCodeEnvVars(ctx *vscope.VerifyContext, root string, diffScoped bool, excludes []string) (map[string]bool, int) {
	envVars := make(map[string]bool)
	scanned := 0
	fset := token.NewFileSet()
	visit := func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info == nil || info.IsDir() || impact.IsVerificationSuiteFile(info.Name()) {
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			if vscope.IsSupportedPolyglotSourceFile(path) {
				scanned++
				intentlint.ExtractPolyglotEnvVarsFromFile(path, envVars)
			}
			return nil
		}
		scanned++
		node, parseErr := parser.ParseFile(fset, path, nil, 0)
		if parseErr != nil {
			return nil
		}
		ast.Inspect(node, func(n ast.Node) bool {
			inspectCallForEnv(n, envVars)
			return true
		})
		return nil
	}
	var err error
	if diffScoped {
		err = vscope.WalkTargetFiles(ctx, root, visit)
	} else {
		err = workspace.WalkWithExcludes(root, excludes, visit)
	}
	if err != nil {
		return envVars, scanned
	}
	return envVars, scanned
}

func inspectCallForEnv(n ast.Node, envVars map[string]bool) {
	call, ok := n.(*ast.CallExpr)
	if !ok || len(call.Args) == 0 {
		return
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel == nil || (sel.Sel.Name != "Getenv" && sel.Sel.Name != "LookupEnv") {
		return
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "os" {
		return
	}
	if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
		val := strings.Trim(lit.Value, `"`)
		if val != "" {
			envVars[val] = true
		}
	}
}

func readDeclaredEnvVars(filePath string) (map[string]bool, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	declared := make(map[string]bool)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		name := strings.TrimSpace(parts[0])
		if name != "" {
			declared[name] = true
		}
	}
	return declared, scanner.Err()
}

func scanProhibitedCommands(root string, prohibited []string) []string {
	if len(prohibited) == 0 {
		return nil
	}
	banned := make(map[string]bool, len(prohibited))
	for _, p := range prohibited {
		if clean := strings.TrimSpace(p); clean != "" {
			banned[clean] = true
		}
	}
	cliDirs := []string{filepath.Join(root, "substrate", "cli"), filepath.Join(root, "cli")}
	fset := token.NewFileSet()
	var violations []string
	for _, dir := range cliDirs {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			continue
		}
		if wErr := filepath.Walk(dir, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			violations = append(violations, scanFileProhibitedCobraUse(fset, path, banned)...)
			return nil
		}); wErr != nil {
			continue
		}
	}
	return violations
}

func scanFileProhibitedCobraUse(fset *token.FileSet, path string, banned map[string]bool) []string {
	node, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return nil
	}
	var out []string
	ast.Inspect(node, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		ident, ok := kv.Key.(*ast.Ident)
		if !ok || ident.Name != "Use" {
			return true
		}
		lit, ok := kv.Value.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		fields := strings.Fields(strings.Trim(lit.Value, "`\""))
		if len(fields) > 0 && banned[fields[0]] {
			out = append(out, fmt.Sprintf("%s: registers prohibited CLI command %q", path, fields[0]))
		}
		return true
	})
	return out
}
