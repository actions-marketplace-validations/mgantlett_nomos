// @intent software_physics_engine_spec.md #FederatedConsumerSignal
// @verifies TC-PHY-10
package impact

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectFederatedConsumerImpacts_FindsTemplateAndGoRefsWithinDeadline(t *testing.T) {
	upstream := t.TempDir()
	consumer := t.TempDir()

	writeImpactFixture(t, filepath.Join(upstream, "substrate", "go.mod"), "module example.com/nomos/substrate\n\ngo 1.24\n")
	writeImpactFixture(t, filepath.Join(upstream, "substrate", "cli", "templates", "hooks", "nomos-hook.sh"), "#!/bin/sh\necho ok\n")
	writeImpactFixture(t, filepath.Join(upstream, "substrate", "src", "core", "api.go"), "package core\n\nfunc Hello() {}\n")
	writeImpactFixture(t, filepath.Join(consumer, "runner", "stage.go"), "package runner\n\nimport _ \"example.com/nomos/substrate/src/core\"\nconst script = \"nomos-hook.sh\"\n")

	t.Setenv("NOMOS_FEDERATED_CONSUMERS", consumer)
	modified := []string{"substrate/cli/templates/hooks/nomos-hook.sh", "substrate/src/core/api.go"}
	rep := ComputeWorkspaceImpactReport(upstream, modified)
	if rep == nil || len(rep.FederatedImpacts) != 2 {
		t.Fatalf("expected 2 federated consumer signals, got %+v", rep)
	}
	if rep.FederatedImpacts[0].ConsumerFile != "runner/stage.go" {
		t.Fatalf("expected consumer runner/stage.go reference, got %+v", rep.FederatedImpacts[0])
	}
}

func writeImpactFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
