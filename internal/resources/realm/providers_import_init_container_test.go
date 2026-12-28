package realm

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/stakater/rhbk-operator/api/v1alpha1"
)

const testJarSHA256 = "b5bb9d8014a0f9b1d61e21e796d78dccdf1352f23cd32812f4850b878ae4944c" // sha256 of "foo\n"

func keycloakWithProviders(providers ...v1alpha1.Provider) *v1alpha1.Keycloak {
	return &v1alpha1.Keycloak{
		ObjectMeta: metav1.ObjectMeta{Name: "kc", Namespace: "team-a"},
		Spec:       v1alpha1.KeycloakSpec{Providers: providers},
	}
}

func TestGetInitContainerScriptFailsClosed(t *testing.T) {
	tests := []struct {
		name     string
		provider v1alpha1.Provider
		wantEnv  string
	}{
		{
			name: "value URL",
			provider: v1alpha1.Provider{
				Name:   "metrics-spi.jar",
				URL:    v1alpha1.SecretOption{Value: "https://example.com/metrics-spi.jar"},
				SHA256: testJarSHA256,
			},
			wantEnv: "METRICS_SPI_JAR",
		},
		{
			name: "uppercase digest is normalized",
			provider: v1alpha1.Provider{
				Name:   "other-spi.jar",
				URL:    v1alpha1.SecretOption{Value: "https://example.com/other-spi.jar"},
				SHA256: strings.ToUpper(testJarSHA256),
			},
			wantEnv: "OTHER_SPI_JAR",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			containers := GetInitContainer(keycloakWithProviders(tc.provider))
			if len(containers) != 1 {
				t.Fatalf("expected 1 init container, got %d", len(containers))
			}
			script := containers[0].Args[len(containers[0].Args)-1]

			if !strings.Contains(script, "set -euo pipefail") {
				t.Error("script must fail closed with set -euo pipefail")
			}
			if !strings.Contains(script, "--fail") && !strings.Contains(script, "curl -Lf") {
				t.Error("curl must use --fail so HTTP errors do not produce a fake JAR")
			}
			if !strings.Contains(script, fmt.Sprintf(`"${%s}"`, tc.wantEnv)) {
				t.Errorf("URL env var %s must be expanded as a quoted variable, script:\n%s", tc.wantEnv, script)
			}
			if strings.Contains(script, fmt.Sprintf("$(%s)", tc.wantEnv)) {
				t.Error("script must not use $(ENV) command substitution")
			}
			wantGuard := fmt.Sprintf("%s  ", strings.ToLower(tc.provider.SHA256))
			if !strings.Contains(script, wantGuard) || !strings.Contains(script, "sha256sum -c") {
				t.Errorf("script must verify the provider against its sha256, script:\n%s", script)
			}
		})
	}
}

// Executes the generated script with a stubbed curl: proves verification
// passes on matching bytes and fails closed on a mismatch (issue #5).
func TestGetInitContainerScriptVerifiesDownload(t *testing.T) {
	for _, bin := range []string{"bash", "sha256sum"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skipf("%s not available on this machine; runs on Linux CI", bin)
		}
	}

	run := func(t *testing.T, sha string) error {
		t.Helper()
		containers := GetInitContainer(keycloakWithProviders(v1alpha1.Provider{
			Name:   "spi.jar",
			URL:    v1alpha1.SecretOption{Value: "https://example.com/spi.jar"},
			SHA256: sha,
		}))
		script := containers[0].Args[len(containers[0].Args)-1]

		dir := t.TempDir()
		binDir := filepath.Join(dir, "bin")
		providersDir := filepath.Join(dir, "providers")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		// curl stub: writes "foo\n" to the file after -o, ignores the rest.
		stub := "#!/bin/sh\nwhile [ $# -gt 0 ]; do if [ \"$1\" = \"-o\" ]; then out=\"$2\"; shift; fi; shift; done\nprintf 'foo\\n' > \"$out\"\n"
		if err := os.WriteFile(filepath.Join(binDir, "curl"), []byte(stub), 0o755); err != nil {
			t.Fatal(err)
		}

		cmd := exec.Command("bash", "-c", script)
		cmd.Env = append(os.Environ(),
			"PATH="+binDir+":"+os.Getenv("PATH"),
			"PROVIDERS_DIR="+providersDir,
			"SPI_JAR=https://example.com/spi.jar",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %s", err, out)
		}
		if _, statErr := os.Stat(filepath.Join(providersDir, "spi.jar")); statErr != nil {
			t.Fatalf("expected downloaded provider on success: %v", statErr)
		}
		return nil
	}

	t.Run("matching checksum succeeds", func(t *testing.T) {
		if err := run(t, testJarSHA256); err != nil {
			t.Fatalf("expected success, got: %v", err)
		}
	})

	t.Run("mismatch fails closed", func(t *testing.T) {
		wrong := strings.Repeat("0", 64)
		if err := run(t, wrong); err == nil {
			t.Fatal("expected the init script to fail on checksum mismatch")
		}
	})
}
