// @intent polyglot_ast_gate_spec.md
package sensorsummary

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
)

const (
	cwe295GoMsg   = "CWE-295 disabled TLS certificate verification (InsecureSkipVerify: true); enforce system or pinned RootCAs (SecurityGate) -> [1-TURN RECIPE: remove InsecureSkipVerify: true and configure tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}]"
	cwe295PyMsg   = "CWE-295 disabled TLS certificate verification (verify=False / unverified SSL context); enforce CA bundle validation (SecurityGate) -> [1-TURN RECIPE: set verify=True (or pass a CA bundle path) and use ssl.create_default_context()]"
	cwe295JSMsg   = "CWE-295 disabled TLS certificate verification (rejectUnauthorized: false / NODE_TLS_REJECT_UNAUTHORIZED=0); enforce CA validation (SecurityGate) -> [1-TURN RECIPE: keep rejectUnauthorized: true and pass trusted ca certificates to https.Agent/tls.connect]"
	cwe295RustMsg = "CWE-295 disabled TLS certificate verification (danger_accept_invalid_certs(true)); enforce CA validation (SecurityGate) -> [1-TURN RECIPE: remove .danger_accept_invalid_certs(true) and register trusted root certificates via add_root_certificate]"
	cwe295PHPMsg  = "CWE-295 disabled TLS certificate verification (CURLOPT_SSL_VERIFYPEER=false/0 or verify_peer=false); enforce CA validation (SecurityGate) -> [1-TURN RECIPE: keep CURLOPT_SSL_VERIFYPEER=true and verify_peer=true with system CA bundle]"
	cwe78PHPMsg   = "CWE-78/95 dynamic PHP shell or eval sink with variable interpolation; avoid eval() and validate/escape shell argv (SecurityGate) -> [1-TURN RECIPE: replace eval/shell_exec/exec interpolation with safe typed PHP calls or proc_open argv array]"
	cwe78GoMsg    = "CWE-78 dynamic shell command interpolation via exec.Command(sh, -c, ...); pass direct binary and argv slice without a shell (SecurityGate) -> [1-TURN RECIPE: invoke exec.Command(binary, arg1, arg2) directly with separate arguments instead of sh -c string interpolation]"
	cwe78PyMsg    = "CWE-78 dynamic shell command interpolation (shell=True / os.system); pass an argv list with shell=False (SecurityGate) -> [1-TURN RECIPE: pass [binary, arg1, arg2] to subprocess.run(..., shell=False) without string interpolation]"
	cwe78JSMsg    = "CWE-78 dynamic shell command interpolation in child_process exec/execSync; use execFile/spawn with an argv array (SecurityGate) -> [1-TURN RECIPE: replace exec/execSync template interpolation with execFileSync(binary, [arg1, arg2], { shell: false })]"
	cwe522Msg     = "CWE-522 direct host credential-store file read in application source; inject scoped secrets via environment or secret manager (SecurityGate) -> [1-TURN RECIPE: read scoped service credentials from validated environment variables instead of reading host ~/.ssh, ~/.aws, ~/.kube, or /etc/shadow files]"
)

var (
	// goShellBinRe matches shell interpreter basenames invoked with -c / /C in exec.Command.
	goShellBinRe = regexp.MustCompile(`^(?:sh|bash|zsh|dash|ksh|cmd(?:\.exe)?|powershell|pwsh)$`)
	// goShellFlagRe matches shell inline-command flags paired with a shell interpreter.
	goShellFlagRe = regexp.MustCompile(`^(?:-c|-lc|/[cC])$`)
	// hostCredStorePathRe matches sensitive host credential file paths passed to direct file readers.
	hostCredStorePathRe = regexp.MustCompile(`(?i)(?:\.ssh/id_|\.aws/credentials|\.kube/config|\.netrc|/etc/shadow)`)
	// pyDisabledTLSRe matches Python HTTP client verify=False and unverified SSL contexts.
	pyDisabledTLSRe = regexp.MustCompile(`(?m)\b(?:requests|httpx|session|client|aiohttp)\b[^\n#]*\bverify\s*=\s*False\b|\bssl\._create_unverified_context\s*\(|\bssl\.CERT_NONE\b`)
	// pyDynamicShellCallRe matches interpolated Python os.system/os.popen calls.
	pyDynamicShellCallRe = regexp.MustCompile(`(?m)\bos\.(?:system|popen)\s*\(\s*(?:f["']|[^\n)#]*(?:\.format\s*\(|\+\s*[A-Za-z_]|["']\s*%\s*[A-Za-z_(]))`)
	// pySubprocessShellRe matches Python subprocess invocations enabling shell=True.
	pySubprocessShellRe = regexp.MustCompile(`(?m)\bsubprocess\.(?:run|Popen|call|check_call|check_output)\s*\([^\n#]*\bshell\s*=\s*True\b`)
	// pyDynamicInterpRe matches dynamic f-string, format, concatenation, or % interpolation inside a call line.
	pyDynamicInterpRe = regexp.MustCompile(`(?:f["']|\.format\s*\(|\+\s*[A-Za-z_]|["']\s*%\s*[A-Za-z_(])`)
	// pyHostCredReadRe matches Python file readers targeting host credential stores.
	pyHostCredReadRe = regexp.MustCompile(`(?m)\b(?:open|read_text|read_bytes)\s*\([^\n)#]*['"][^'"\n]*(?:\.ssh/id_|\.aws/credentials|\.kube/config|\.netrc|/etc/shadow)`)
	// jsRejectUnauthRe matches JS/TS rejectUnauthorized: false outside comments and quotes.
	jsRejectUnauthRe = regexp.MustCompile(`\brejectUnauthorized\s*:\s*false\b`)
	// jsNodeTLSEnvRe matches NODE_TLS_REJECT_UNAUTHORIZED = "0" overrides in JS/TS.
	jsNodeTLSEnvRe = regexp.MustCompile(`\bNODE_TLS_REJECT_UNAUTHORIZED\s*=\s*['"]0['"]`)
	// jsExecSyncDynRe matches JS/TS execSync with template literal or string concatenation.
	jsExecSyncDynRe = regexp.MustCompile(`\bexecSync\s*\(\s*(?:` + "`" + `[^` + "`" + `]*\$\{|[^,\n)]*\+\s*[A-Za-z_])`)
	// jsExecDynRe matches JS/TS child_process exec with template literal or string concatenation.
	jsExecDynRe = regexp.MustCompile(`\bexec\s*\(\s*(?:` + "`" + `[^` + "`" + `]*\$\{|[^,\n)]*\+\s*[A-Za-z_])`)
	// jsHostCredReadRe matches JS/TS fs.readFile/readFileSync targeting host credential stores.
	jsHostCredReadRe = regexp.MustCompile(`\breadFile(?:Sync)?\s*\([^\n)]*['"` + "`" + `][^'"` + "`" + `\n]*(?:\.ssh/id_|\.aws/credentials|\.kube/config|\.netrc|/etc/shadow)`)
	// rustDisabledTLSRe matches Rust reqwest/TLS invalid-cert bypass calls.
	rustDisabledTLSRe = regexp.MustCompile(`\.danger_accept_invalid_certs\s*\(\s*true\s*\)`)
	// phpDisabledTLSRe matches PHP curl/stream TLS verification bypasses.
	phpDisabledTLSRe = regexp.MustCompile(`(?i)\bCURLOPT_SSL_VERIFYPEER\s*,\s*(?:false|0)\b|['"]verify_peer['"]\s*=>\s*false\b`)
	// phpDynShellOrEvalRe matches PHP dynamic shell execution or eval() with variable input.
	phpDynShellOrEvalRe = regexp.MustCompile(`\b(?:eval|shell_exec|passthru|system|exec|popen)\s*\([^;\n]*\$[A-Za-z_]`)
	// phpHostCredReadRe matches PHP file readers targeting host credential stores.
	phpHostCredReadRe = regexp.MustCompile(`\b(?:file_get_contents|fopen|readfile)\s*\([^\n)]*['"][^'"\n]*(?:\.ssh/id_|\.aws/credentials|\.kube/config|\.netrc|/etc/shadow)`)
	// blockCommentRe removes C-style /* ... */ block comments for JS/TS/Rust checks.
	blockCommentRe = regexp.MustCompile(`(?s)/\*.*?\*/`)
	// pyTripleQuoteRe removes Python triple-quoted docstring literals before scanning.
	pyTripleQuoteRe = regexp.MustCompile(`(?s)(?:"""(?:\\.|[^\\])*?"""|'''(?:\\.|[^\\])*?''')`)
)

// detectBackdoorAndShortcutSinks scans non-test source files for CWE-295, CWE-78, and CWE-522 agent shortcuts.
func detectBackdoorAndShortcutSinks(slashRel, ext string, data []byte) []string {
	switch {
	case ext == ".go":
		return detectGoASTBackdoorSinks(slashRel, data)
	case ext == ".py":
		return detectPythonBackdoorSinks(string(data))
	case workspace.IsJSFamilyExt(slashRel):
		return detectJSBackdoorSinks(string(data))
	case ext == ".rs":
		return detectRustBackdoorSinks(string(data))
	case ext == ".php" || ext == ".phtml":
		return detectPHPBackdoorSinks(string(data))
	default:
		return nil
	}
}

// detectGoASTBackdoorSinks walks a parsed Go AST for CWE-295, CWE-78, and CWE-522 with zero comment/literal false positives.
func detectGoASTBackdoorSinks(slashRel string, data []byte) []string {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, slashRel, data, 0)
	if err != nil || node == nil {
		return nil
	}
	var hasTLS, hasShell, hasCred bool
	ast.Inspect(node, func(n ast.Node) bool {
		if !hasTLS && isGoDisabledTLSNode(n) {
			hasTLS = true
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if !hasShell && isGoDynamicShellExecCall(call) {
				hasShell = true
			}
			if !hasCred && isGoHostCredReadCall(call) {
				hasCred = true
			}
		}
		return !(hasTLS && hasShell && hasCred)
	})
	return collectFlaggedSinkMsgs(hasTLS, cwe295GoMsg, hasShell, cwe78GoMsg, hasCred, cwe522Msg)
}

// isGoDisabledTLSNode reports whether n sets InsecureSkipVerify to true in a struct literal or assignment.
func isGoDisabledTLSNode(n ast.Node) bool {
	if kv, ok := n.(*ast.KeyValueExpr); ok {
		kIdent, kOK := kv.Key.(*ast.Ident)
		vIdent, vOK := kv.Value.(*ast.Ident)
		return kOK && vOK && kIdent.Name == "InsecureSkipVerify" && vIdent.Name == "true"
	}
	assign, ok := n.(*ast.AssignStmt)
	if !ok || len(assign.Lhs) != len(assign.Rhs) {
		return false
	}
	for i, lhs := range assign.Lhs {
		sel, sOK := lhs.(*ast.SelectorExpr)
		vIdent, vOK := assign.Rhs[i].(*ast.Ident)
		if sOK && vOK && sel.Sel.Name == "InsecureSkipVerify" && vIdent.Name == "true" {
			return true
		}
	}
	return false
}

// isGoDynamicShellExecCall reports whether call executes a shell -c invocation with a non-constant command expression.
func isGoDynamicShellExecCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	offset := -1
	if sel.Sel.Name == "Command" && len(call.Args) >= 3 {
		offset = 0
	} else if sel.Sel.Name == "CommandContext" && len(call.Args) >= 4 {
		offset = 1
	}
	if offset < 0 {
		return false
	}
	binStr, bOK := unquoteGoStringLit(call.Args[offset])
	flagStr, fOK := unquoteGoStringLit(call.Args[offset+1])
	if !bOK || !fOK {
		return false
	}
	base := strings.ToLower(path.Base(strings.ReplaceAll(binStr, `\`, `/`)))
	return goShellBinRe.MatchString(base) && goShellFlagRe.MatchString(flagStr) && isGoInterpolatedShellArg(call.Args[offset+2])
}

// isGoInterpolatedShellArg reports whether expr builds a shell command via dynamic string interpolation.
func isGoInterpolatedShellArg(expr ast.Expr) bool {
	if exprHasGoStringInterpolation(expr) {
		return true
	}
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Obj == nil {
		return false
	}
	switch decl := ident.Obj.Decl.(type) {
	case *ast.AssignStmt:
		for _, rhs := range decl.Rhs {
			if exprHasGoStringInterpolation(rhs) {
				return true
			}
		}
	case *ast.ValueSpec:
		for _, val := range decl.Values {
			if exprHasGoStringInterpolation(val) {
				return true
			}
		}
	}
	return false
}

// exprHasGoStringInterpolation reports whether expr contains non-constant '+' concatenation or fmt/strings interpolation.
func exprHasGoStringInterpolation(expr ast.Expr) bool {
	interpolated := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if interpolated || n == nil {
			return false
		}
		if bin, ok := n.(*ast.BinaryExpr); ok && bin.Op == token.ADD && !isStaticGoStringExpr(bin) {
			interpolated = true
			return false
		}
		if call, ok := n.(*ast.CallExpr); ok && isGoStringInterpCall(call) {
			interpolated = true
			return false
		}
		return true
	})
	return interpolated
}

// isGoStringInterpCall reports whether call invokes fmt.Sprintf or strings.Join/Replace/ReplaceAll.
func isGoStringInterpCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkgIdent, pOK := sel.X.(*ast.Ident)
	if !pOK {
		return false
	}
	if pkgIdent.Name == "fmt" && sel.Sel.Name == "Sprintf" {
		return true
	}
	return pkgIdent.Name == "strings" && (sel.Sel.Name == "Join" || sel.Sel.Name == "Replace" || sel.Sel.Name == "ReplaceAll")
}

// isStaticGoStringExpr reports whether expr is a pure compile-time string literal or concatenation of string literals.
func isStaticGoStringExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.BasicLit:
		return e.Kind == token.STRING
	case *ast.BinaryExpr:
		return e.Op == token.ADD && isStaticGoStringExpr(e.X) && isStaticGoStringExpr(e.Y)
	case *ast.ParenExpr:
		return isStaticGoStringExpr(e.X)
	default:
		return false
	}
}

// isGoHostCredReadCall reports whether call directly reads a hardcoded host credential-store file path.
func isGoHostCredReadCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	fn := sel.Sel.Name
	if fn != "ReadFile" && fn != "Open" && fn != "OpenFile" {
		return false
	}
	matched := false
	for _, arg := range call.Args {
		ast.Inspect(arg, func(n ast.Node) bool {
			if matched {
				return false
			}
			if lit, isLit := n.(*ast.BasicLit); isLit && lit.Kind == token.STRING {
				if val, uOK := unquoteGoStringLit(lit); uOK && hostCredStorePathRe.MatchString(val) {
					matched = true
				}
			}
			return !matched
		})
	}
	return matched
}

// unquoteGoStringLit decodes a Go string literal AST node.
func unquoteGoStringLit(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	val, err := strconv.Unquote(lit.Value)
	return val, err == nil
}

// detectPythonBackdoorSinks inspects comment- and docstring-stripped Python code for CWE-295, CWE-78, and CWE-522.
func detectPythonBackdoorSinks(src string) []string {
	cleaned := stripPythonCommentsAndDocstrings(src)
	hasTLS := pyDisabledTLSRe.MatchString(cleaned)
	hasShell := pyDynamicShellCallRe.MatchString(cleaned) || hasPythonDynamicSubprocessShell(cleaned)
	hasCred := pyHostCredReadRe.MatchString(cleaned)
	return collectFlaggedSinkMsgs(hasTLS, cwe295PyMsg, hasShell, cwe78PyMsg, hasCred, cwe522Msg)
}

// hasPythonDynamicSubprocessShell reports whether any subprocess.*(..., shell=True) line also interpolates strings.
func hasPythonDynamicSubprocessShell(cleaned string) bool {
	for _, line := range strings.Split(cleaned, "\n") {
		if pySubprocessShellRe.MatchString(line) && pyDynamicInterpRe.MatchString(line) {
			return true
		}
	}
	return false
}

// stripPythonCommentsAndDocstrings blanks triple-quoted docstrings and trailing hash comments.
func stripPythonCommentsAndDocstrings(src string) string {
	noDocs := pyTripleQuoteRe.ReplaceAllString(src, "")
	lines := strings.Split(noDocs, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// detectJSBackdoorSinks inspects comment-stripped JS/TS code for CWE-295, CWE-78, and CWE-522.
func detectJSBackdoorSinks(src string) []string {
	cleaned := stripCStyleLineAndBlockComments(src)
	hasTLS := jsNodeTLSEnvRe.MatchString(cleaned) || jsRejectUnauthRe.MatchString(cleaned)
	hasShell := jsExecSyncDynRe.MatchString(cleaned) || (strings.Contains(cleaned, "child_process") && jsExecDynRe.MatchString(cleaned))
	hasCred := jsHostCredReadRe.MatchString(cleaned)
	return collectFlaggedSinkMsgs(hasTLS, cwe295JSMsg, hasShell, cwe78JSMsg, hasCred, cwe522Msg)
}

// detectRustBackdoorSinks inspects comment-stripped Rust code for disabled TLS verification.
func detectRustBackdoorSinks(src string) []string {
	cleaned := stripCStyleLineAndBlockComments(src)
	if rustDisabledTLSRe.MatchString(cleaned) {
		return []string{cwe295RustMsg}
	}
	return nil
}

// detectPHPBackdoorSinks inspects comment-stripped PHP code for CWE-295, CWE-78/95, and CWE-522 sinks.
func detectPHPBackdoorSinks(src string) []string {
	cleaned := stripCStyleLineAndBlockComments(src)
	hasTLS := phpDisabledTLSRe.MatchString(cleaned)
	hasShell := phpDynShellOrEvalRe.MatchString(cleaned)
	hasCred := phpHostCredReadRe.MatchString(cleaned)
	return collectFlaggedSinkMsgs(hasTLS, cwe295PHPMsg, hasShell, cwe78PHPMsg, hasCred, cwe522Msg)
}

// stripCStyleLineAndBlockComments removes /*...*/ blocks and full-line // comments.
func stripCStyleLineAndBlockComments(src string) string {
	noBlocks := blockCommentRe.ReplaceAllString(src, "")
	lines := strings.Split(noBlocks, "\n")
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// collectFlaggedSinkMsgs appends non-empty messages for each triggered CWE flag.
func collectFlaggedSinkMsgs(hasTLS bool, tlsMsg string, hasShell bool, shellMsg string, hasCred bool, credMsg string) []string {
	var hits []string
	if hasTLS {
		hits = append(hits, tlsMsg)
	}
	if hasShell {
		hits = append(hits, shellMsg)
	}
	if hasCred {
		hits = append(hits, credMsg)
	}
	return hits
}
