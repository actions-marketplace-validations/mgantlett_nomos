// Unit tests for zero-LLM turnkey Law 4 polyglot boundary parity presets (TC-PRESET-01..04).
// @intent go_ssot_and_json_schema_spec.md #PolyglotPresetRule
// @intent polyglot_ast_gate_spec.md
package presets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/config"
)

func writePresetFixture(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

// TestEvaluateOpenAPIPreset verifies OpenAPI route, method, and schema parity across TS, Python, and Go consumers.
// @verifies TC-PRESET-01
func TestEvaluateOpenAPIPreset(t *testing.T) {
	root := t.TempDir()
	writePresetFixture(t, root, "api/openapi.yaml", `openapi: 3.0.3
paths:
  /api/v1/users:
    get: {}
    post: {}
  /api/v1/users/{id}:
    get: {}
components:
  schemas:
    UserResponse:
      required:
        - id
        - email
      properties:
        id:
          type: string
        email:
          type: string
        role:
          type: string
`)
	writePresetFixture(t, root, "web/src/users.ts", `export interface UserResponse {
  id: string;
  email: string;
  phantom_rank: number;
}
export async function loadUsers(id: string) {
  await fetch("/api/v1/users/" + id);
  await fetch("/api/v1/users", { method: "DELETE" });
  await axios.get("/api/v1/ghost-endpoint");
}
`)
	writePresetFixture(t, root, "clients/python/client.py", `def sync(user: UserResponse):
    requests.get("https://example.test/api/v1/users/42")
    requests.post("https://example.test/api/v1/unknown-path")
    return user.missing_attr
`)
	writePresetFixture(t, root, "cmd/client.go", `package main
import "net/http"
func call() {
	http.NewRequest("GET", "https://example.test/api/v1/users/99", nil)
	http.NewRequest("PATCH", "https://example.test/api/v1/users/99", nil)
}
`)

	rule := config.PolyglotPresetRule{
		Name:   "public-api",
		Preset: config.PolyglotPresetOpenAPI,
	}
	issues := EvaluatePolyglotBoundaryPresets(root, []config.PolyglotPresetRule{rule}, nil)
	joined := strings.Join(issues, "\n")
	for _, want := range []string{
		"undeclared HTTP method DELETE on OpenAPI route /api/v1/users",
		"undeclared OpenAPI route GET /api/v1/ghost-endpoint",
		"undeclared OpenAPI route POST /api/v1/unknown-path",
		"undeclared HTTP method PATCH on OpenAPI route /api/v1/users/99",
		"UserResponse.phantom_rank",
		"UserResponse.missing_attr",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected OpenAPI drift %q in:\n%s", want, joined)
		}
	}

	// Clean consumers pass with 0 violations.
	cleanRoot := t.TempDir()
	writePresetFixture(t, cleanRoot, "openapi.yaml", `openapi: 3.0.3
paths:
  /api/v1/orders/{id}:
    get: {}
components:
  schemas:
    OrderDTO:
      required: [id]
      properties:
        id: { type: string }
        total: { type: number }
`)
	writePresetFixture(t, cleanRoot, "web/orders.ts", `export interface OrderDTO {
  id: string;
  total: number;
}
export function load(order: OrderDTO, id: string) {
  fetch(`+"`/api/v1/orders/${id}`"+`);
  return order.total;
}
`)
	cleanIssues := EvaluatePolyglotBoundaryPresets(cleanRoot, []config.PolyglotPresetRule{
		{Preset: config.PolyglotPresetOpenAPI, StrictFields: true},
	}, nil)
	if len(cleanIssues) != 0 {
		t.Fatalf("expected clean OpenAPI consumers to pass, got: %v", cleanIssues)
	}
}

// TestEvaluateSQLModelPreset verifies SQL DDL column parity across Go, Python, and TypeScript consumers.
// @verifies TC-PRESET-02
func TestEvaluateSQLModelPreset(t *testing.T) {
	root := t.TempDir()
	writePresetFixture(t, root, "migrations/001_init.sql", `-- Initial ledger schema
CREATE TABLE IF NOT EXISTS invoices (
    id BIGINT PRIMARY KEY,
    account_id TEXT NOT NULL,
    amount_cents INTEGER NOT NULL,
    legacy_flag BOOLEAN
);
ALTER TABLE invoices ADD COLUMN currency TEXT;
ALTER TABLE invoices DROP COLUMN legacy_flag;
`)
	writePresetFixture(t, root, "backend/invoice.go", `package backend
type Invoice struct {
	ID         int64  `+"`db:\"id\"`"+`
	Currency   string `+"`db:\"currency\"`"+`
	LegacyFlag bool   `+"`db:\"legacy_flag\"`"+`
}
func (Invoice) TableName() string { return "invoices" }
const q = "SELECT id, phantom_col FROM invoices"
`)
	writePresetFixture(t, root, "worker/models.py", `class InvoiceModel(Base):
    __tablename__ = "invoices"
    id = Column(Integer)
    ghost_status = mapped_column(String)
`)
	writePresetFixture(t, root, "web/types.ts", `export interface InvoiceRow {
  id: number;
  account_id: string;
  not_a_column: string;
}
`)

	issues := EvaluatePolyglotBoundaryPresets(root, []config.PolyglotPresetRule{
		{Name: "ledger-db", Preset: config.PolyglotPresetSQLModel},
	}, nil)
	joined := strings.Join(issues, "\n")
	for _, want := range []string{
		"invoices.legacy_flag",
		"invoices.phantom_col",
		"invoices.ghost_status",
		"invoices.not_a_column",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected SQL DDL drift %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "invoices.currency") || strings.Contains(joined, "invoices.account_id") {
		t.Fatalf("unexpected false positive for valid SQL columns:\n%s", joined)
	}
}

// TestEvaluateProtobufPreset verifies .proto message fields and service RPCs against polyglot consumers.
// @verifies TC-PRESET-03
func TestEvaluateProtobufPreset(t *testing.T) {
	root := t.TempDir()
	writePresetFixture(t, root, "proto/billing.proto", `syntax = "proto3";
package acme.billing.v1;

message ChargeReply {
  string charge_id = 1;
  int64 amount_cents = 2;
}

service BillingService {
  rpc CreateCharge(ChargeRequest) returns (ChargeReply);
  rpc GetCharge(ChargeRequest) returns (ChargeReply);
}
`)
	writePresetFixture(t, root, "web/billing.ts", `export interface ChargeReply {
  chargeId: string;
  amountCents: number;
  phantomFee: number;
}
export function invoke(billingClient: any) {
  billingClient.createCharge({});
  billingClient.deleteCharge({});
  return "/acme.billing.v1.BillingService/RefundCharge";
}
`)
	issues := EvaluatePolyglotBoundaryPresets(root, []config.PolyglotPresetRule{
		{Name: "billing-rpc", Preset: config.PolyglotPresetProtobuf},
	}, nil)
	joined := strings.Join(issues, "\n")
	for _, want := range []string{
		"ChargeReply.phantomFee",
		"BillingService.deleteCharge",
		"BillingService/RefundCharge",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected Protobuf drift %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "chargeId") || strings.Contains(joined, "createCharge") {
		t.Fatalf("unexpected false positive on valid Protobuf field/RPC:\n%s", joined)
	}
}

// TestEvaluateBackendStructPresetAndDowngradeGuard verifies backend DTO parity and worktree downgrade locks.
// @verifies TC-PRESET-04
func TestEvaluateBackendStructPresetAndDowngradeGuard(t *testing.T) {
	root := t.TempDir()
	writePresetFixture(t, root, "backend/dto.go", `package backend
type TaskSummary struct {
	TaskID string `+"`json:\"task_id\"`"+`
	Title  string `+"`json:\"title\"`"+`
	Notes  string `+"`json:\"notes,omitempty\"`"+`
}
`)
	writePresetFixture(t, root, "backend/schemas.py", `class AuditEvent(BaseModel):
    event_id: str
    severity: str = "info"
`)
	writePresetFixture(t, root, "web/dto.ts", `export interface TaskSummary {
  task_id: string;
  phantom_flag: boolean;
}
export function read(ev: AuditEvent) {
  return ev.unknown_field;
}
`)

	rule := config.PolyglotPresetRule{
		Name:         "dto-parity",
		Preset:       config.PolyglotPresetBackendStruct,
		Sources:      []string{"backend"},
		Consumers:    []string{"web"},
		StrictFields: true,
	}
	issues := EvaluatePolyglotBoundaryPresets(root, []config.PolyglotPresetRule{rule}, nil)
	joined := strings.Join(issues, "\n")
	for _, want := range []string{
		"TaskSummary.phantom_flag",
		"omits required contract field TaskSummary.title",
		"AuditEvent.unknown_field",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected backend struct drift %q in:\n%s", want, joined)
		}
	}

	trunkCfg := config.DefaultNomosConfig()
	trunkCfg.Governance.QualityGates.Contracts = &config.ContractsBoundaryConfig{
		Presets: []config.PolyglotPresetRule{rule},
	}
	wtDrop := config.DefaultNomosConfig()
	if msg := CheckPolyglotPresetsDowngrade(trunkCfg, wtDrop); msg == "" {
		t.Fatalf("expected worktree removing contracts.presets to be rejected")
	}
	wtRelax := config.DefaultNomosConfig()
	relaxed := rule
	relaxed.StrictFields = false
	wtRelax.Governance.QualityGates.Contracts = &config.ContractsBoundaryConfig{
		Presets: []config.PolyglotPresetRule{relaxed},
	}
	if msg := CheckPolyglotPresetsDowngrade(trunkCfg, wtRelax); !strings.Contains(msg, "strict_fields") {
		t.Fatalf("expected strict_fields downgrade rejection, got %q", msg)
	}
	wtSame := config.DefaultNomosConfig()
	wtSame.Governance.QualityGates.Contracts = &config.ContractsBoundaryConfig{
		Presets: []config.PolyglotPresetRule{rule},
	}
	if msg := CheckPolyglotPresetsDowngrade(trunkCfg, wtSame); msg != "" {
		t.Fatalf("expected matching worktree presets to pass, got %q", msg)
	}
}
