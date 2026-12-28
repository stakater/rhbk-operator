// Command catalogcheck checks the upgrade graph in catalog/ against the
// released versions, which it reads from stdin, one git tag per line:
//
//	git tag -l 'v*' | go run ./hack/catalogcheck catalog
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/blang/semver/v4"
	"sigs.k8s.io/yaml"
)

type channel struct {
	Name    string  `json:"name"`
	Entries []entry `json:"entries"`
}

type entry struct {
	Name      string   `json:"name"`
	Replaces  string   `json:"replaces"`
	Skips     []string `json:"skips"`
	SkipRange string   `json:"skipRange"`
}

type olmPackage struct {
	Name           string `json:"name"`
	DefaultChannel string `json:"defaultChannel"`
}

func main() {
	if err := run(os.Args[1:], os.Stdin); err != nil {
		fmt.Fprintln(os.Stderr, "✗ catalog:", err)
		os.Exit(1)
	}
	fmt.Println("✓ catalog: every released version can upgrade to the channel head")
}

func run(args []string, tags io.Reader) error {
	if len(args) != 1 {
		return errors.New("usage: catalogcheck <catalog-dir>")
	}

	var pkg olmPackage
	if err := readYAML(filepath.Join(args[0], "package.yaml"), &pkg); err != nil {
		return err
	}
	var ch channel
	if err := readYAML(filepath.Join(args[0], "channels.yaml"), &ch); err != nil {
		return err
	}
	if pkg.DefaultChannel != ch.Name {
		return fmt.Errorf("defaultChannel is %q, but channels.yaml defines %q", pkg.DefaultChannel, ch.Name)
	}

	raw, err := io.ReadAll(tags)
	if err != nil {
		return err
	}
	releases, err := parseTags(string(raw))
	if err != nil {
		return err
	}

	return checkChannel(pkg.Name, ch, releases)
}

func readYAML(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// sigs.k8s.io/yaml reads one document and ignores the rest.
	if strings.Contains(strings.TrimPrefix(string(data), "---\n"), "\n---") {
		return fmt.Errorf("%s: more than one YAML document is not supported", path)
	}
	if err := yaml.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}

	return nil
}

// parseTags returns the released versions in ascending order.
func parseTags(tags string) ([]semver.Version, error) {
	var releases []semver.Version
	for _, tag := range strings.Fields(tags) {
		v, err := semver.Parse(strings.TrimPrefix(tag, "v"))
		if err != nil {
			return nil, fmt.Errorf("git tag %q: %w", tag, err)
		}
		releases = append(releases, v)
	}
	if len(releases) == 0 {
		return nil, errors.New("no released versions on stdin: fetch the git tags first")
	}
	semver.Sort(releases)

	return releases, nil
}

func checkChannel(pkg string, ch channel, releases []semver.Version) error {
	entries := map[string]entry{}
	replaced := map[string]bool{}
	for _, e := range ch.Entries {
		if _, ok := entries[e.Name]; ok {
			return fmt.Errorf("%s is in channel %s more than once", e.Name, ch.Name)
		}
		entries[e.Name] = e
		replaced[e.Replaces] = true
		for _, name := range e.Skips {
			replaced[name] = true
		}
	}

	var heads []string
	for _, e := range ch.Entries {
		if !replaced[e.Name] {
			heads = append(heads, e.Name)
		}
	}
	if len(heads) != 1 {
		return fmt.Errorf("channel %s must have one head, found %d %v", ch.Name, len(heads), heads)
	}

	head := entries[heads[0]]
	version, err := semver.Parse(strings.TrimPrefix(head.Name, pkg+".v"))
	if err != nil {
		return fmt.Errorf("channel head %q is not %s.v<version>: %w", head.Name, pkg, err)
	}

	latest := releases[len(releases)-1]
	if !version.EQ(latest) && !isNext(latest, version) {
		return fmt.Errorf("channel head v%s does not follow the latest release v%s: "+
			"the push workflow would not publish it", version, latest)
	}

	inRange := func(semver.Version) bool { return false }
	if head.SkipRange != "" {
		if inRange, err = semver.ParseRange(head.SkipRange); err != nil {
			return fmt.Errorf("skipRange %q of %s: %w", head.SkipRange, head.Name, err)
		}
	}

	upgradable := upgradableTo(head, entries)
	var stranded []string
	for _, r := range releases {
		if r.LT(version) && !inRange(r) && !slices.Contains(upgradable, pkg+".v"+r.String()) {
			stranded = append(stranded, "v"+r.String())
		}
	}
	if len(stranded) > 0 {
		return fmt.Errorf("no upgrade path to v%s from %s: extend skipRange, replaces or skips",
			version, strings.Join(stranded, ", "))
	}

	return nil
}

// isNext reports whether v is one patch, minor or major bump after latest.
// The push workflow computes the next version the same way.
func isNext(latest, v semver.Version) bool {
	for _, bump := range []func(*semver.Version) error{
		(*semver.Version).IncrementPatch,
		(*semver.Version).IncrementMinor,
		(*semver.Version).IncrementMajor,
	} {
		next := latest
		if bump(&next) == nil && next.EQ(v) {
			return true
		}
	}

	return false
}

// upgradableTo returns the names that head replaces or skips, directly or
// through the entries that it replaces.
func upgradableTo(head entry, entries map[string]entry) []string {
	var names []string
	for e, ok := head, true; ok; e, ok = entries[e.Replaces] {
		if slices.Contains(names, e.Name) {
			break
		}
		names = append(names, e.Name)
		names = append(names, e.Skips...)
		if _, inChannel := entries[e.Replaces]; !inChannel {
			names = append(names, e.Replaces)
		}
	}

	return names
}
