package apps

import (
	"mu/internal/service"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppPermissions(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node unavailable")
	}
	if err := service.Register(service.Spec{Name: "permissionfixture", Scoped: true, Handler: &ContractReadServer{}, Endpoints: map[string]service.Endpoint{
		"Read": {AppPermission: "Preview your test data.", Cost: "test", Needs: service.Caller}, "Write": {AppPermission: "Update one item.", Writes: true, Needs: service.Caller},
	}}); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(t.TempDir(), "bridge.js")
	source := strings.TrimSuffix(strings.TrimPrefix(appBridgeJS("example", "owner"), "<script>"), "</script>")
	if err := os.WriteFile(fixture, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--test", "static/permissions.test.cjs")
	cmd.Env = append(os.Environ(), "APP_BRIDGE_FIXTURE="+fixture)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("permissions: %v\n%s", err, output)
	}
}
