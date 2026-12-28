package utils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeOC puts an oc on PATH that logs its arguments and runs the given shell
// body. It returns a reader for the logged calls.
func fakeOC(t *testing.T, body string) func() string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$*\" >> " + calls + "\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "oc"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return func() string {
		out, err := os.ReadFile(calls)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(out)
	}
}

func TestWaitForControllerReportsAFailedRollout(t *testing.T) {
	fakeOC(t, `echo "error: timed out waiting for the condition"; exit 1`)

	err := NewE2ETestEnv("rhbk").waitForController()
	if err == nil || !strings.Contains(err.Error(), "timed out waiting") {
		t.Fatalf("want the rollout error, got %v", err)
	}
}

func TestRegistryRoute(t *testing.T) {
	const registry = `case "$*" in
  "get configs.imageregistry"*) echo "$EXPOSED" ;;
  "get route"*) echo registry.example.com ;;
esac`

	tests := []struct {
		name      string
		exposed   string
		optIn     string
		wantHost  string
		wantErr   string
		wantPatch []string
	}{
		{name: "already exposed: used and never patched", exposed: "true", wantHost: "registry.example.com"},
		{name: "not exposed, no opt-in: refused without a change", wantErr: exposeRegistryEnv},
		{
			name: "not exposed, opt-in: exposed, then restored", exposed: "false", optIn: "true",
			wantHost:  "registry.example.com",
			wantPatch: []string{`{"spec":{"defaultRoute":true}}`, `{"spec":{"defaultRoute":false}}`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := fakeOC(t, registry)
			t.Setenv("EXPOSED", tt.exposed)
			t.Setenv(exposeRegistryEnv, tt.optIn)

			env := NewE2ETestEnv("rhbk")
			host, err := env.registryRoute()
			if tt.wantErr == "" && err != nil {
				t.Fatal(err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("want an error that names %s, got %v", tt.wantErr, err)
			}
			if host != tt.wantHost {
				t.Errorf("host = %q, want %q", host, tt.wantHost)
			}
			if err := env.restoreRegistry(); err != nil {
				t.Fatal(err)
			}

			var patches []string
			for _, call := range GetNonEmptyLines(calls()) {
				if strings.HasPrefix(call, "patch ") {
					patches = append(patches, call[strings.Index(call, "{"):])
				}
			}
			if strings.Join(patches, " ") != strings.Join(tt.wantPatch, " ") {
				t.Errorf("patches = %v, want %v", patches, tt.wantPatch)
			}
		})
	}
}

func TestRefuseExistingInstances(t *testing.T) {
	const cluster = `case "$*" in
  "get crd"*) echo "$CRD" ;;
  "get keycloaks"*) echo "$INSTANCES" ;;
esac`
	const crd = "customresourcedefinition.apiextensions.k8s.io/keycloaks.sso.stakater.com"

	tests := []struct {
		name, crd, instances, allow, wantErr string
	}{
		{name: "operator never installed"},
		{name: "CRD without instances", crd: crd},
		{name: "team instance", crd: crd, instances: "team-a/sso", wantErr: "team-a/sso"},
		{name: "team instance, allowed", crd: crd, instances: "team-a/sso", allow: "true"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeOC(t, cluster)
			t.Setenv("CRD", tt.crd)
			t.Setenv("INSTANCES", tt.instances)
			t.Setenv(allowExistingEnv, tt.allow)

			err := refuseExistingInstances()
			if tt.wantErr == "" && err != nil {
				t.Fatal(err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("want an error that names %s, got %v", tt.wantErr, err)
			}
		})
	}
}
