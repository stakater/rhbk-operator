package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	const tags = "v0.0.1\nv0.0.10\nv0.0.9\n"

	tests := []struct {
		name    string
		entries string
		tags    string
		channel string
		wantErr string
	}{
		{name: "released head, all in skipRange", entries: `[{name: op.v0.0.10, skipRange: ">=0.0.1 <0.0.10"}]`},
		{name: "next patch", entries: `[{name: op.v0.0.11, skipRange: ">=0.0.1 <0.0.11"}]`},
		{name: "next minor", entries: `[{name: op.v0.1.0, skipRange: ">=0.0.1 <0.1.0"}]`},
		{
			name: "replaces chain",
			entries: `[{name: op.v0.0.11, replaces: op.v0.0.10}, {name: op.v0.0.10, replaces: op.v0.0.9},
				{name: op.v0.0.9, skips: [op.v0.0.1]}]`,
		},
		{
			name:    "stale skipRange strands the last release",
			entries: `[{name: op.v0.0.11, skipRange: ">=0.0.1 <0.0.10"}]`,
			wantErr: "from v0.0.10:",
		},
		{
			name:    "typo in replaces",
			entries: `[{name: op.v0.0.11, replaces: op.v0.0.100, skipRange: ">=0.0.1 <0.0.10"}]`,
			wantErr: "from v0.0.10:",
		},
		{
			name:    "version that the workflow never publishes",
			entries: `[{name: op.v0.0.12, skipRange: ">=0.0.1 <0.0.12"}]`,
			wantErr: "does not follow",
		},
		{
			name:    "two heads",
			entries: `[{name: op.v0.0.11, skipRange: ">=0.0.1 <0.0.11"}, {name: op.v0.0.10}]`,
			wantErr: "one head, found 2",
		},
		{
			name:    "duplicate entry",
			entries: `[{name: op.v0.0.11}, {name: op.v0.0.11}]`,
			wantErr: "more than once",
		},
		{
			name:    "replaces loop",
			entries: `[{name: op.v0.0.11, replaces: op.v0.0.10}, {name: op.v0.0.10, replaces: op.v0.0.11}]`,
			wantErr: "found 0",
		},
		{name: "bad skipRange", entries: `[{name: op.v0.0.11, skipRange: "all"}]`, wantErr: "skipRange"},
		{name: "wrong package name", entries: `[{name: other.v0.0.11}]`, wantErr: "is not op.v<version>"},
		{name: "wrong default channel", entries: `[]`, channel: "stable", wantErr: "defaultChannel"},
		{name: "tags not fetched", entries: `[{name: op.v0.0.11}]`, tags: "\n", wantErr: "fetch the git tags"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.tags == "" {
				tt.tags = tags
			}
			if tt.channel == "" {
				tt.channel = "preview"
			}
			dir := t.TempDir()
			for file, content := range map[string]string{
				"package.yaml":  "---\nname: op\ndefaultChannel: preview\n",
				"channels.yaml": "name: " + tt.channel + "\nentries: " + tt.entries + "\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			err := run([]string{dir}, strings.NewReader(tt.tags))
			if tt.wantErr == "" && err != nil {
				t.Fatal(err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("want an error with %q, got %v", tt.wantErr, err)
			}
		})
	}
}
