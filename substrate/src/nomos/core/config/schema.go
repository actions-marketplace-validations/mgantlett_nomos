// Package config provides deterministic JSON Schema Draft 2020-12 synthesis
// and byte-parity verification derived directly from EcosystemConfig (Law 4).
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/i18n"
)

const (
	// JSONSchemaDraft202012URI is the canonical JSON Schema Draft 2020-12 meta-schema identifier.
	JSONSchemaDraft202012URI = "https://json-schema.org/draft/2020-12/schema"
	// NomosConfigSchemaID is the canonical public schema identifier for nomos.yaml.
	NomosConfigSchemaID = "https://github.com/mgantlett/nomos/blob/main/nomos.schema.json"
)

// JSONSchemaNode models a deterministic JSON Schema Draft 2020-12 node.
type JSONSchemaNode struct {
	Schema               string                     `json:"$schema,omitempty"`
	ID                   string                     `json:"$id,omitempty"`
	Title                string                     `json:"title,omitempty"`
	Description          string                     `json:"description,omitempty"`
	Type                 string                     `json:"type,omitempty"`
	Enum                 []string                   `json:"enum,omitempty"`
	Default              any                        `json:"default,omitempty"`
	Minimum              *int                       `json:"minimum,omitempty"`
	Maximum              *int                       `json:"maximum,omitempty"`
	Items                *JSONSchemaNode            `json:"items,omitempty"`
	Properties           map[string]*JSONSchemaNode `json:"properties,omitempty"`
	PatternProperties    map[string]*JSONSchemaNode `json:"patternProperties,omitempty"`
	AdditionalProperties *bool                      `json:"additionalProperties,omitempty"`
}

// GenerateConfigJSONSchema synthesizes the deterministic Draft 2020-12 JSON Schema
// for nomos.yaml directly from EcosystemConfig and DefaultNomosConfig (@intent: #EcosystemConfig).
func GenerateConfigJSONSchema() ([]byte, error) {
	defaults := DefaultNomosConfig()
	rootNode := reflectStructSchema(reflect.TypeOf(*defaults), reflect.ValueOf(*defaults))
	rootNode.Schema = JSONSchemaDraft202012URI
	rootNode.ID = NomosConfigSchemaID
	rootNode.Title = "Nomos Ecosystem Configuration (nomos.yaml)"
	rootNode.Description = "Deterministic configuration schema synthesized via Go reflection from config.EcosystemConfig (Law 4 Single Source of Truth)."

	encoded, err := json.MarshalIndent(rootNode, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed marshaling EcosystemConfig JSON schema: %w", err)
	}
	return append(encoded, '\n'), nil
}

// VerifyConfigJSONSchemaParity asserts that the on-disk nomos.schema.json matches
// the compiled EcosystemConfig SSoT byte-for-byte (@intent: #EcosystemConfig).
func VerifyConfigJSONSchemaParity(onDisk []byte) error {
	expected, err := GenerateConfigJSONSchema()
	if err != nil {
		return err
	}
	if !bytes.Equal(bytes.TrimSpace(onDisk), bytes.TrimSpace(expected)) {
		return fmt.Errorf("nomos.schema.json has drifted from compiled config.EcosystemConfig SSoT (Law 4)")
	}
	return nil
}

func reflectStructSchema(t reflect.Type, defVal reflect.Value) *JSONSchemaNode {
	closed := false
	props := make(map[string]*JSONSchemaNode)

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name, skip := parseJSONTagName(field)
		if skip {
			continue
		}
		var fieldDef reflect.Value
		if defVal.IsValid() && defVal.Kind() == reflect.Struct {
			fieldDef = defVal.Field(i)
		}
		propNode := reflectFieldSchema(field.Type, fieldDef, name)
		if t.Name() == "ContractsBoundaryConfig" && name == "contracts" {
			propNode.Description = "Specification, JSON Schema, and backend source contract parity settings."
		} else if desc, ok := configFieldDescriptions[name]; ok && propNode.Description == "" {
			propNode.Description = desc
		}
		applyStringEnumMetadata(name, propNode)
		applyNumericBounds(name, propNode)
		props[name] = propNode
	}

	return &JSONSchemaNode{
		Type:                 "object",
		Properties:           props,
		AdditionalProperties: &closed,
	}
}

type stringEnumSpec struct {
	enum []string
	def  string
}

var stringEnumMetadata = map[string]stringEnumSpec{
	"ratchet_mode":         {enum: []string{RatchetModeStandard, RatchetModeUpstream}, def: RatchetModeStandard},
	"verify_scope":         {enum: []string{VerifyScopeDiff, VerifyScopeRepo}, def: VerifyScopeDiff},
	"intent_twin_mode":     {enum: []string{IntentTwinModeOff, IntentTwinModeFeat, IntentTwinModeStrict}, def: IntentTwinModeOff},
	"tdd_mode":             {enum: []string{TDDModeOff, TDDModeRatchet, TDDModeDiff, TDDModeStrict}, def: TDDModeStrict},
	"coverage_mode":        {enum: []string{CoverageModeOff, CoverageModeArtifact, CoverageModeLive}, def: CoverageModeLive},
	"egress_mode":          {enum: []string{EgressModeStandard, EgressModeOffline, EgressModeAllowlist}, def: EgressModeStandard},
	"credential_read_mode": {enum: []string{CredentialReadModeHostDeny, CredentialReadModeStrict, CredentialReadModeTaintOnly}, def: CredentialReadModeHostDeny},
	"control_plane_lock":   {enum: []string{ControlPlaneLockAsk, ControlPlaneLockDeny, ControlPlaneLockOff}},
	"git_ingress_mode":     {enum: []string{GitIngressModeWarn, GitIngressModeQuarantine, GitIngressModeOff}, def: GitIngressModeWarn},
	"isolation_mode":       {enum: []string{IsolationModeWorktree, IsolationModeBranch}, def: IsolationModeWorktree},
	"mode":                 {enum: []string{CoordinationModeLocal, CoordinationModeDistributed}, def: CoordinationModeLocal},
	"remote":               {def: DefaultCoordinationRemote},
	"collision_policy":     {enum: []string{CollisionPolicyAdvisory, CollisionPolicyBlock}, def: CollisionPolicyAdvisory},
	"locale":               {enum: []string{i18n.LocaleEN, i18n.LocalePL, i18n.LocalePTBR}, def: i18n.LocaleEN},
	"severity":             {enum: []string{ProbeSeverityError, ProbeSeverityWarn}, def: ProbeSeverityError},
	"preset":               {enum: []string{PolyglotPresetOpenAPI, PolyglotPresetSQLModel, PolyglotPresetProtobuf, PolyglotPresetBackendStruct}},
}

func applyStringEnumMetadata(name string, propNode *JSONSchemaNode) {
	spec, ok := stringEnumMetadata[name]
	if !ok {
		return
	}
	if len(spec.enum) > 0 {
		propNode.Enum = spec.enum
	}
	if spec.def != "" {
		propNode.Default = spec.def
	}
}

func reflectFieldSchema(ft reflect.Type, defVal reflect.Value, fieldName string) *JSONSchemaNode {
	if ft.Kind() == reflect.Ptr {
		var elemVal reflect.Value
		if defVal.IsValid() && !defVal.IsNil() {
			elemVal = defVal.Elem()
		}
		return reflectFieldSchema(ft.Elem(), elemVal, fieldName)
	}

	switch ft.Kind() {
	case reflect.Struct:
		return reflectStructSchema(ft, defVal)
	case reflect.Slice:
		elemNode := reflectFieldSchema(ft.Elem(), reflect.Value{}, "")
		return &JSONSchemaNode{Type: "array", Items: elemNode}
	case reflect.Map:
		return reflectMapSchema(ft, fieldName)
	default:
		return reflectScalarSchema(ft, defVal, fieldName)
	}
}

func reflectMapSchema(ft reflect.Type, fieldName string) *JSONSchemaNode {
	closed := false
	valNode := reflectFieldSchema(ft.Elem(), reflect.Value{}, "")
	pattern := "^[a-z0-9_]+$"
	if fieldName == "probe_severities" {
		valNode.Enum = []string{ProbeSeverityError, ProbeSeverityWarn}
	} else if fieldName == "pinned_agent_configs" {
		pattern = "^[A-Za-z0-9_./-]+$"
	}
	return &JSONSchemaNode{
		Type:                 "object",
		PatternProperties:    map[string]*JSONSchemaNode{pattern: valNode},
		AdditionalProperties: &closed,
	}
}

func reflectScalarSchema(ft reflect.Type, defVal reflect.Value, fieldName string) *JSONSchemaNode {
	switch ft.Kind() {
	case reflect.Bool:
		node := &JSONSchemaNode{Type: "boolean"}
		if defVal.IsValid() && defVal.Bool() {
			node.Default = true
		}
		return node
	case reflect.Int, reflect.Int64:
		node := &JSONSchemaNode{Type: "integer"}
		if defVal.IsValid() && defVal.Int() != 0 {
			node.Default = defVal.Int()
		}
		return node
	default:
		node := &JSONSchemaNode{Type: "string"}
		if isNonEmptyDefaultString(defVal, fieldName) {
			node.Default = defVal.String()
		}
		return node
	}
}

func isNonEmptyDefaultString(defVal reflect.Value, fieldName string) bool {
	if !defVal.IsValid() || defVal.Kind() != reflect.String {
		return false
	}
	return defVal.String() != "" && fieldName != "project"
}

func parseJSONTagName(field reflect.StructField) (string, bool) {
	raw := field.Tag.Get("json")
	if raw == "-" {
		return "", true
	}
	if raw == "" {
		raw = field.Tag.Get("yaml")
	}
	if raw == "-" || raw == "" {
		return strings.ToLower(field.Name), raw == "-"
	}
	parts := strings.Split(raw, ",")
	name := strings.TrimSpace(parts[0])
	if name == "" || name == "-" {
		return "", true
	}
	return name, false
}

func applyNumericBounds(fieldName string, node *JSONSchemaNode) {
	if node == nil || node.Type != "integer" {
		return
	}
	zero := 0
	one := 1
	hundred := 100
	if strings.HasSuffix(fieldName, "_pct") {
		node.Minimum = &zero
		node.Maximum = &hundred
		return
	}
	if strings.HasPrefix(fieldName, "max_") || strings.HasPrefix(fieldName, "min_") {
		node.Minimum = &one
		return
	}
	if fieldName == "claim_ttl_seconds" {
		minTTL := MinClaimTTLSeconds
		node.Minimum = &minTTL
		node.Default = DefaultClaimTTLSeconds
		return
	}
	if fieldName == "timeout_seconds" {
		maxTimeout := MaxCustomGateTimeoutSeconds
		node.Minimum = &one
		node.Maximum = &maxTimeout
		node.Default = DefaultCustomGateTimeoutSeconds
	}
}
