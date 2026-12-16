package inspectcmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/constants"
	"github.com/mgantlett/nomos/substrate/src/nomos/core/workspace"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/mem"
)

func TestExecCapabilitiesTool_ResolvesContractSliceInDir(t *testing.T) {
	repoDir := t.TempDir()
	specDir := filepath.Join(repoDir, "intent", "architecture", "specs")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatalf("mkdir specs: %v", err)
	}
	specBody := "# Sample Spec\n\n## 3. Types\n\n```go\npackage sample\n\n// SampleContract defines a sample (#SampleContract).\ntype SampleContract struct {\n\tName string `json:\"name\"`\n}\n```\n"
	if err := os.WriteFile(filepath.Join(specDir, "sample_spec.md"), []byte(specBody), 0o644); err != nil {
		t.Fatalf("write sample_spec.md: %v", err)
	}

	raw, isErr := CallReadOnlyTool("nomos_capabilities", map[string]any{
		"dir": repoDir,
		"id":  "#SampleContract",
	})
	if isErr {
		t.Fatalf("nomos_capabilities contract lookup failed: %s", raw)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("unmarshal capabilities contract JSON: %v", err)
	}
	if parsed["type"] != "contract" || parsed["contract"] == nil {
		t.Fatalf("expected contract detail payload, got %+v", parsed)
	}
}

// @verifies TC-MCP-04
func TestMCPShieldResourceAndStatusSchema(t *testing.T) {
	t.Setenv("NOMOS_HOME", t.TempDir())
	t.Setenv("NOMOS_MNEME_DB_PATH", filepath.Join(t.TempDir(), constants.FileMnemeDB))

	repoDir := workspace.InitHermeticGitRepo(t)
	mem.RecordShieldEvent(repoDir, mem.ShieldCategoryAntiCheat, "AntiShimGate", "feat/mcp", "stub")
	mem.RecordShieldEvent(repoDir, mem.ShieldCategoryMnemeDeflection, "MnemeRecall", "feat/mcp", "pkg/a")
	t.Chdir(repoDir)

	listResp, handled := routeResourceOrPromptMethod(MCPRequest{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: "resources/list"})
	if !handled || listResp.Error != nil {
		t.Fatalf("TC-MCP-04: resources/list failed: %+v", listResp)
	}
	listJSON, _ := json.Marshal(listResp.Result)
	if !strings.Contains(string(listJSON), "nomos://shield") {
		t.Fatalf("TC-MCP-04: resources/list missing nomos://shield: %s", string(listJSON))
	}

	readResp, handled := routeResourceOrPromptMethod(MCPRequest{
		JSONRPC: "2.0", ID: json.RawMessage("2"), Method: "resources/read",
		Params: json.RawMessage(`{"uri":"nomos://shield"}`),
	})
	if !handled || readResp.Error != nil {
		t.Fatalf("TC-MCP-04: resources/read nomos://shield failed: %+v", readResp)
	}
	var env struct {
		Contents []struct {
			URI  string `json:"uri"`
			Text string `json:"text"`
		} `json:"contents"`
	}
	readJSON, _ := json.Marshal(readResp.Result)
	if err := json.Unmarshal(readJSON, &env); err != nil || len(env.Contents) != 1 {
		t.Fatalf("TC-MCP-04: unexpected nomos://shield envelope: %s", string(readJSON))
	}
	var sum mem.ShieldSummary
	if err := json.Unmarshal([]byte(env.Contents[0].Text), &sum); err != nil {
		t.Fatalf("TC-MCP-04: invalid ShieldSummary JSON: %v", err)
	}
	if sum.ShortcutsBlocked != 1 || sum.BlockedLast30Days != 1 || sum.MnemeDeflections != 1 {
		t.Fatalf("TC-MCP-04: unexpected nomos://shield summary: %+v", sum)
	}

	foundShieldSchema := false
	for _, tool := range ReadOnlyTools() {
		if tool.Name == "nomos_status" {
			rawSchema, _ := json.Marshal(tool.OutputSchema)
			foundShieldSchema = strings.Contains(string(rawSchema), `"shortcuts_blocked"`)
		}
	}
	if !foundShieldSchema {
		t.Fatalf("TC-MCP-04: expected shield output schema on nomos_status tool descriptor")
	}

	scoreResp, scoreHandled := routeResourceOrPromptMethod(MCPRequest{
		JSONRPC: "2.0", ID: json.RawMessage("3"), Method: "resources/read",
		Params: json.RawMessage(`{"uri":"nomos://scorecard"}`),
	})
	if !scoreHandled || scoreResp.Error != nil {
		t.Fatalf("TC-SCORE-02: resources/read nomos://scorecard failed: %+v", scoreResp)
	}
	scoreJSON, _ := json.Marshal(scoreResp.Result)
	if !strings.Contains(string(scoreJSON), "nomos://scorecard") || !strings.Contains(string(scoreJSON), "overall_first_pass_pct") {
		t.Fatalf("TC-SCORE-02: unexpected nomos://scorecard payload: %s", string(scoreJSON))
	}
}
