package hello_web

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// appManifests is every file deploy-dev applies, and the only ones it may:
// the data stores and sealed secrets stay one-time admin
// applies (deploy/dev/README.md).
var appManifests = []string{"api.yaml", "ui.yaml", "ingress.yaml"}

// TestDeployDevAppliesOnlyTheAppManifests pins the apply: deploy-dev renders
// exactly the app manifests and applies exactly those rendered copies, never
// deploy/dev itself (which would apply the placeholder tag and the
// secrets) and never `set image` alone, which would leave env and spec
// changes off the cluster.
func TestDeployDevAppliesOnlyTheAppManifests(t *testing.T) {
	cmds := strings.Join(pipelineStepNamed(t, "deploy-dev").Commands, "\n")

	if !strings.Contains(cmds, "for f in "+strings.Join(appManifests, " ")+"; do") {
		t.Errorf("deploy-dev does not render exactly %v", appManifests)
	}
	var applies []string
	for _, line := range strings.Split(cmds, "\n") {
		if strings.Contains(line, "kubectl") && strings.Contains(line, " apply ") {
			applies = append(applies, strings.TrimSpace(line))
		}
	}
	want := `kubectl -n "$${NAMESPACE}" apply -f "$${OUT}/api.yaml" -f "$${OUT}/ui.yaml" -f "$${OUT}/ingress.yaml"`
	if len(applies) != 1 || applies[0] != want {
		t.Errorf("deploy-dev apply lines = %q, want exactly [%q]", applies, want)
	}
	for _, never := range []string{"set image", "rbac", "namespace.yaml", "sealed", "postgres.yaml", "redis.yaml"} {
		if strings.Contains(cmds, never) {
			t.Errorf("deploy-dev commands contain %q", never)
		}
	}
}

// TestDevAppManifestsCarryThePlaceholder pins the other side of the render:
// each Deployment deploy-dev applies names its image, once, with the
// set-by-pipeline placeholder the sed replaces. Without it the render would
// be a no-op and the step's own grep would fail every deploy.
func TestDevAppManifestsCarryThePlaceholder(t *testing.T) {
	for file, image := range map[string]string{
		"api.yaml": "image: 192.168.0.10:30500/hello-web-api:set-by-pipeline",
		"ui.yaml":  "image: 192.168.0.10:30500/hello-web-ui:set-by-pipeline",
	} {
		data, err := os.ReadFile("deploy/dev/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(data), image); n != 1 {
			t.Errorf("deploy/dev/%s holds %q %d times, want 1", file, image, n)
		}
	}
}

// TestUIStep pins the UI check that runs on every pull request: install
// from the lockfile, fail if the committed client differs from a fresh
// generation, then test, type check and build. It has no `when:` of its own,
// so it runs whenever the workflow does.
func TestUIStep(t *testing.T) {
	step := pipelineStepNamed(t, "ui")
	if len(step.When) != 0 {
		t.Errorf("ui when = %v, want none (run on pull requests too)", step.When)
	}
	want := []string{
		"cd ui",
		"corepack enable",
		"pnpm install --frozen-lockfile",
		"pnpm run check:client",
		"pnpm test",
		"pnpm check",
		"pnpm build",
	}
	if !reflect.DeepEqual(step.Commands, want) {
		t.Errorf("ui commands = %q, want %q", step.Commands, want)
	}
}

// TestBuildUIStep pins the UI image build the way TestBuildAPIStep pins the
// API's: main only, after every check including ui, and pushed with the
// commit's tag from deploy/ui.Dockerfile.
func TestBuildUIStep(t *testing.T) {
	step := pipelineStepNamed(t, "build-ui")

	want := []map[string]string{{"event": "push", "branch": "main"}}
	if !reflect.DeepEqual(step.When, want) {
		t.Errorf("build-ui when = %v, want exactly %v (push to main only)", step.When, want)
	}
	for _, d := range []string{"test", "lint", "ui"} {
		if !slices.Contains(step.DependsOn, d) {
			t.Errorf("build-ui depends_on = %v, missing %q", step.DependsOn, d)
		}
	}
	if got := step.Environment["REGISTRY"]; got != "192.168.0.10:30500" {
		t.Errorf("build-ui REGISTRY = %q, want 192.168.0.10:30500", got)
	}
	cmds := strings.Join(step.Commands, "\n")
	for _, w := range []string{
		"/hello-web-ui:$${CI_COMMIT_SHA}",
		"push=true",
		"filename=ui.Dockerfile",
	} {
		if !strings.Contains(cmds, w) {
			t.Errorf("build-ui commands are missing %q", w)
		}
	}
}
