package toolcheck

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
)

// The integration tests run the Docker image in the pin file; the unit tests embed the nats-server
// module go.mod requires. When the two name different versions, the integration tests check a
// server the module file does not name, and a bump of one alone (a Dependabot go.mod bump) opens
// that gap without any test noticing.
func TestImagePinMatchesModuleVersion(t *testing.T) {
	requireNoViolations(t, "nats-server version", natsVersionViolations(repoRoot(t)))
}

// Requirement: harness-boundaries/One image pin
func TestImagePinMatchesModuleVersionSensitivity(t *testing.T) {
	pinAt := func(tag string) string {
		return "# comment naming " + natsImage(":9.9.9-alpine") + " is ignored\n" +
			natsImage(":"+tag+"@sha256:"+pinDigest) + "\n"
	}
	modAt := func(version string) string {
		return "module example.com/m\n\ngo 1.26\n\nrequire (\n\tgithub.com/nats-io/nats-go v1.56.0\n\t" +
			natsServerModule + " " + version + "\n)\n"
	}
	for _, tc := range []struct{ name, tag, version string }{
		{"variant suffix", "2.15.3-alpine", "v2.15.3"},
		{"no suffix", "2.15.3", "v2.15.3"},
		{"versioned variant", "2.15.3-alpine3.22", "v2.15.3"},
		{"release candidate", "2.15.3-RC.1", "v2.15.3-RC.1"},
		{"release candidate with variant", "2.15.3-RC.1-alpine", "v2.15.3-RC.1"},
	} {
		t.Run("agree/"+tc.name, func(t *testing.T) {
			root, _ := writeTree(t, map[string]string{pinFile: pinAt(tc.tag), "go.mod": modAt(tc.version)})
			requireNoViolations(t, tc.name, natsVersionViolations(root))
		})
	}

	const noModule = "module example.com/m\n\ngo 1.26\n\nrequire github.com/nats-io/nats-go v1.56.0\n"
	for _, tc := range []struct {
		name      string
		pin, mod  string
		fragments []string
	}{
		{"go.mod raised alone", pinAt("2.15.3-alpine"), modAt("v2.15.4"),
			[]string{"differ", "go.mod requires v2.15.4", pinFile + " runs 2.15.3"}},
		{"image raised alone", pinAt("2.16.0-alpine"), modAt("v2.15.3"),
			[]string{"differ", "go.mod requires v2.15.3", pinFile + " runs 2.16.0"}},
		// A version that only starts with go.mod's is a different version.
		{"longer patch in the tag", pinAt("2.15.30-alpine"), modAt("v2.15.3"),
			[]string{"differ", "go.mod requires v2.15.3", pinFile + " runs 2.15.30"}},
		{"release candidate in go.mod only", pinAt("2.15.3-alpine"), modAt("v2.15.3-RC.1"),
			[]string{"differ", "go.mod requires v2.15.3-RC.1", pinFile + " runs 2.15.3"}},
		{"release candidate in the tag only", pinAt("2.15.3-RC.1-alpine"), modAt("v2.15.3"),
			[]string{"differ", "go.mod requires v2.15.3", pinFile + " runs 2.15.3-RC.1"}},
		{"tag without a version", pinAt("alpine"), modAt("v2.15.3"),
			[]string{"cannot be compared", "go.mod requires v2.15.3", pinFile + ": tag \"alpine\"", "no nats-server version"}},
		{"variant not lowercase", pinAt("2.15.3-Alpine"), modAt("v2.15.3"),
			[]string{"cannot be compared", "go.mod requires v2.15.3", pinFile + ": tag \"2.15.3-Alpine\""}},
		{"go.mod without the module", pinAt("2.15.3-alpine"), noModule,
			[]string{"cannot be compared", "go.mod: does not require " + natsServerModule, pinFile + " runs 2.15.3"}},
		{"go.mod that does not parse", pinAt("2.15.3-alpine"), "module example.com/m\nrequire (\n",
			[]string{"cannot be compared", "go.mod: parse", pinFile + " runs 2.15.3"}},
		{"pin file without an image line", "# only a comment\n", modAt("v2.15.3"),
			[]string{"cannot be compared", "go.mod requires v2.15.3", pinFile + ": holds 0"}},
	} {
		t.Run("refuse/"+tc.name, func(t *testing.T) {
			root, _ := writeTree(t, map[string]string{pinFile: tc.pin, "go.mod": tc.mod})
			requireViolation(t, natsVersionViolations(root), tc.fragments...)
		})
	}

	t.Run("refuse/one file missing", func(t *testing.T) {
		root, _ := writeTree(t, map[string]string{pinFile: pinAt("2.15.3-alpine")})
		requireViolation(t, natsVersionViolations(root), "cannot be compared", "go.mod: open", pinFile+" runs 2.15.3")
		root, _ = writeTree(t, map[string]string{"go.mod": modAt("v2.15.3")})
		requireViolation(t, natsVersionViolations(root), "cannot be compared", "go.mod requires v2.15.3", pinFile+": open")
	})
}

const (
	natsServerModule = "github.com/nats-io/nats-server/v2"
	// pinFile is the one file that spells the NATS image the integration tests run.
	pinFile   = "internal/harness/natsfixture/nats-image"
	pinDigest = "4063edae0717ba5f7501bfde75f97fd9b57f5b93597b92c70b6a6fbbf6a74e06"
)

// natsImage builds an image reference at run time, so this file holds none of the image literals
// the one-image-pin guard refuses outside the pin file.
func natsImage(rest string) string { return "nats" + rest }

// tagVersion reads an image tag: a nats-server version (major.minor.patch, with nats-server's
// release-candidate form -RC.<n> when present), then the end of the tag or a variant that starts
// with a lowercase letter, such as -alpine or -alpine3.22.
var tagVersion = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+(?:-RC\.[0-9]+)?)(?:-[a-z][a-z0-9.]*)?$`)

// natsVersionViolations compares the nats-server version in the image pin's tag with the version
// go.mod requires for the nats-server module, under root. A failure names both files, each with its
// version or the reason it could not be read.
// shortcut: reads the tag, not the image, and the require line, not a replace; read the image's
// own version label, or apply replace directives, if either ever disagrees with what is declared.
func natsVersionViolations(root string) []string {
	pinVersion, pinErr := pinTagVersion(root)
	modVersion, modErr := moduleNATSVersion(root)
	if pinErr == nil && modErr == nil && pinVersion == modVersion {
		return nil
	}
	mod := "go.mod requires v" + modVersion
	if modErr != nil {
		mod = "go.mod: " + modErr.Error()
	}
	pin := pinFile + " runs " + pinVersion
	if pinErr != nil {
		pin = pinFile + ": " + pinErr.Error()
	}
	what := "differ"
	if pinErr != nil || modErr != nil {
		what = "cannot be compared"
	}
	return []string{fmt.Sprintf("nats-server versions %s: %s; %s; the two must name one version, raised in the same change",
		what, mod, pin)}
}

func pinTagVersion(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pinFile)))
	if err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	var images []string
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			images = append(images, line)
		}
	}
	if len(images) != 1 {
		return "", fmt.Errorf("holds %d image line(s), want exactly one", len(images))
	}
	ref, _, _ := strings.Cut(images[0], "@")
	_, tag, _ := strings.Cut(ref, ":")
	m := tagVersion.FindStringSubmatch(tag)
	if m == nil {
		return "", fmt.Errorf("tag %q carries no nats-server version (want <major>.<minor>.<patch>[-RC.<n>][-<variant>])", tag)
	}
	return m[1], nil
}

func moduleNATSVersion(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	f, err := modfile.ParseLax("go.mod", data, nil)
	if err != nil {
		return "", fmt.Errorf("parse: %w", err)
	}
	for _, r := range f.Require {
		if r.Mod.Path == natsServerModule {
			return strings.TrimPrefix(r.Mod.Version, "v"), nil
		}
	}
	return "", fmt.Errorf("does not require %s", natsServerModule)
}
