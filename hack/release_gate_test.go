package hack

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseGate(t *testing.T) {
	const next = "v0.0.2"

	tests := []struct {
		name    string
		version string
		// row is added to docs/e2e-runs.md; COMMIT is the tested commit.
		row string
		// codeChange lands after the tested commit.
		codeChange bool
		want       string
		wantFail   bool
	}{
		{name: "no new version", version: "v0.0.1", codeChange: true, want: "no new version"},
		{name: "no run recorded", version: next, want: "no row", wantFail: true},
		{name: "failed run", version: next, row: "| v0.0.2 | COMMIT | d | c | fail | e |", want: "no row", wantFail: true},
		{name: "run of another version", version: next, row: "| v0.0.20 | COMMIT | d | c | pass | e |",
			want: "no row", wantFail: true},
		{name: "unknown commit", version: next, row: "| v0.0.2 | deadbeef | d | c | pass | e |",
			want: "not part of this history", wantFail: true},
		{name: "code changed after the run", version: next, row: "| v0.0.2 | COMMIT | d | c | pass | e |",
			codeChange: true, want: "main.go", wantFail: true},
		{name: "green run of this code", version: next, row: "| v0.0.2 | `COMMIT` | d | c | pass | e |",
			want: "green e2e run"},
	}

	script, err := filepath.Abs("check-release-gate.sh")
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				cmd := exec.Command("git", append([]string{
					"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false",
				}, args...)...)
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
				return strings.TrimSpace(string(out))
			}
			write := func(path, content string) {
				t.Helper()
				full := filepath.Join(dir, path)
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			channels := func(version string) string {
				return "entries:\n  - name: rhbk-operator." + version + "\n    skipRange: \">=0.0.1 <0.0.9\"\n"
			}

			git("init", "-q")
			write("catalog/channels.yaml", channels("v0.0.1"))
			write("docs/e2e-runs.md", "| Version | Commit | Date | Cluster | Result | Evidence |\n")
			write("main.go", "package main\n")
			git("add", ".")
			git("commit", "-qm", "base")
			tested := git("rev-parse", "HEAD")

			write("catalog/channels.yaml", channels(tt.version))
			write("docs/e2e-runs.md", strings.ReplaceAll(tt.row, "COMMIT", tested)+"\n")
			if tt.codeChange {
				write("main.go", "package main // changed\n")
			}
			git("add", ".")
			git("commit", "-qm", "release")

			cmd := exec.Command(script, tested)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if (err != nil) != tt.wantFail || !strings.Contains(string(out), tt.want) {
				t.Errorf("err = %v, want failure %v with %q, got:\n%s", err, tt.wantFail, tt.want, out)
			}
		})
	}
}
