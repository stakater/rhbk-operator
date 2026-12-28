package controller

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"
)

// Pins the generated ClusterRole to the audited minimum (SEC.5 / issue #8).
// A widening must change this table and justify itself in the diff.
func TestClusterRoleIsMinimal(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "config", "rbac", "role.yaml"))
	if err != nil {
		t.Fatalf("reading role.yaml: %v", err)
	}
	// Unmarshal reads one document only; a second one would not be checked.
	if n := strings.Count("\n"+string(data), "\n---"); n > 1 {
		t.Fatalf("role.yaml has %d documents, want 1", n)
	}
	role := &rbacv1.ClusterRole{}
	if err := yaml.Unmarshal(data, role); err != nil {
		t.Fatalf("parsing role.yaml: %v", err)
	}

	got := map[string][]string{}
	for _, rule := range role.Rules {
		if len(rule.NonResourceURLs) > 0 {
			t.Errorf("unaudited nonResourceURLs in role.yaml: %v", rule.NonResourceURLs)
		}
		for _, g := range rule.APIGroups {
			for _, res := range rule.Resources {
				if g == "*" || res == "*" {
					t.Fatalf("wildcard rule found: groups=%v resources=%v", rule.APIGroups, rule.Resources)
				}
				for _, v := range rule.Verbs {
					if v == "*" {
						t.Fatalf("wildcard verb on %s/%s", g, res)
					}
				}
				key := fmt.Sprintf("%s/%s", g, res)
				got[key] = append(got[key], rule.Verbs...)
			}
		}
	}

	want := map[string]string{
		"sso.stakater.com/keycloaks":              "get;list;watch",
		"sso.stakater.com/keycloaks/status":       "get;update",
		"sso.stakater.com/keycloaks/finalizers":   "update",
		"sso.stakater.com/keycloakimports":        "get;list;watch;update",
		"sso.stakater.com/keycloakimports/status": "get;update",
		"apps/statefulsets":                       "create;get;list;update;watch",
		"/services":                               "create;get;list;update;watch",
		"/secrets":                                "create;delete;get;list;update;watch",
		"batch/jobs":                              "create;delete;get;list;watch",
		"route.openshift.io/routes":               "create;get;list;update;watch",
		"route.openshift.io/routes/custom-host":   "create;get;update",
		"monitoring.coreos.com/servicemonitors":   "create;get;list;update;watch",
		"networking.k8s.io/networkpolicies":       "create;get;list;update;watch",
	}

	for key, wantVerbs := range want {
		verbs := got[key]
		sort.Strings(verbs)
		if gotVerbs := strings.Join(verbs, ";"); gotVerbs != sortedVerbs(wantVerbs) {
			t.Errorf("%s: verbs = %q, want %q", key, gotVerbs, sortedVerbs(wantVerbs))
		}
		delete(got, key)
	}
	for key, verbs := range got {
		t.Errorf("unaudited rule in role.yaml: %s -> %v (add it to the audit in docs/planning/sec-5-narrow-clusterrole.md)", key, verbs)
	}
}

func sortedVerbs(s string) string {
	parts := strings.Split(s, ";")
	sort.Strings(parts)
	return strings.Join(parts, ";")
}
