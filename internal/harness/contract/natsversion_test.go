package contract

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
		return "# comment naming " + img(":9.9.9-alpine") + " is ignored\n" + img(":"+tag+"@sha256:"+sixtyFourHex) + "\n"
	}
	modAt := func(version string) string {
		return "module example.com/m\n\ngo 1.26\n\nrequire (\n\tgithub.com/nats-io/nats-go v1.56.0\n\t" +
			natsServerModule + " " + version + "\n)\n"
	}
	root, _ := writeTree(t, map[string]string{pinFile: pinAt("2.15.3-alpine"), "go.mod": modAt("v2.15.3")})
	requireNoViolations(t, "equal versions", natsVersionViolations(root))
	root, _ = writeTree(t, map[string]string{pinFile: pinAt("2.15.3"), "go.mod": modAt("v2.15.3")})
	requireNoViolations(t, "tag without a suffix", natsVersionViolations(root))

	for _, tc := range []struct {
		name      string
		pin, mod  string
		fragments []string
	}{
		{"go.mod raised alone", pinAt("2.15.3-alpine"), modAt("v2.15.4"),
			[]string{"go.mod", "2.15.4", pinFile, "2.15.3"}},
		{"image raised alone", pinAt("2.16.0-alpine"), modAt("v2.15.3"),
			[]string{"go.mod", "2.15.3", pinFile, "2.16.0"}},
		// A version that only starts with go.mod's is a different version.
		{"longer patch in the tag", pinAt("2.15.30-alpine"), modAt("v2.15.3"),
			[]string{"go.mod", "2.15.3", pinFile, "2.15.30"}},
		{"go.mod pre-release", pinAt("2.15.3-alpine"), modAt("v2.15.3-RC.1"),
			[]string{"go.mod", "2.15.3-RC.1", pinFile, "2.15.3"}},
		{"tag without a version", pinAt("alpine"), modAt("v2.15.3"),
			[]string{pinFile, "alpine", "no nats-server version"}},
		{"go.mod without the module", pinAt("2.15.3-alpine"),
			"module example.com/m\n\ngo 1.26\n\nrequire github.com/nats-io/nats-go v1.56.0\n",
			[]string{"go.mod", "does not require " + natsServerModule}},
		{"go.mod that does not parse", pinAt("2.15.3-alpine"), "module example.com/m\nrequire (\n",
			[]string{"go.mod", "parse"}},
		{"pin file without an image line", "# only a comment\n", modAt("v2.15.3"),
			[]string{pinFile, "holds 0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := writeTree(t, map[string]string{pinFile: tc.pin, "go.mod": tc.mod})
			requireViolation(t, natsVersionViolations(root), tc.fragments...)
		})
	}

	t.Run("missing files", func(t *testing.T) {
		v := natsVersionViolations(t.TempDir())
		requireViolation(t, v, "go.mod")
		requireViolation(t, v, pinFile)
	})
}

const natsServerModule = "github.com/nats-io/nats-server/v2"

// tagVersion is the nats-server release at the start of an image tag: the whole major.minor.patch,
// then the end of the tag or a `-` suffix such as `-alpine`.
var tagVersion = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+)(-|$)`)

// natsVersionViolations compares the nats-server version in the image pin's tag with the version
// go.mod requires for the nats-server module, under root.
// shortcut: reads the tag, not the image, and the require line, not a replace; read the image's
// own version label, or apply replace directives, if either ever disagrees with what is declared.
func natsVersionViolations(root string) []string {
	var violations []string
	pinVersion, err := pinTagVersion(root)
	if err != nil {
		violations = append(violations, err.Error())
	}
	modVersion, err := moduleNATSVersion(root)
	if err != nil {
		violations = append(violations, err.Error())
	}
	if len(violations) == 0 && pinVersion != modVersion {
		violations = append(violations, fmt.Sprintf(
			"go.mod requires %s v%s but %s runs nats-server %s; raise both in the same change",
			natsServerModule, modVersion, pinFile, pinVersion))
	}
	return violations
}

func pinTagVersion(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pinFile)))
	if err != nil {
		return "", fmt.Errorf("%s: %w", pinFile, err)
	}
	var images []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			images = append(images, line)
		}
	}
	if len(images) != 1 {
		return "", fmt.Errorf("%s: holds %d image line(s), want exactly one", pinFile, len(images))
	}
	ref, _, _ := strings.Cut(images[0], "@")
	_, tag, _ := strings.Cut(ref, ":")
	m := tagVersion.FindStringSubmatch(tag)
	if m == nil {
		return "", fmt.Errorf("%s: tag %q carries no nats-server version (want <major>.<minor>.<patch>[-suffix])", pinFile, tag)
	}
	return m[1], nil
}

func moduleNATSVersion(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", fmt.Errorf("go.mod: %w", err)
	}
	f, err := modfile.ParseLax("go.mod", data, nil)
	if err != nil {
		return "", fmt.Errorf("go.mod: parse: %w", err)
	}
	for _, r := range f.Require {
		if r.Mod.Path == natsServerModule {
			return strings.TrimPrefix(r.Mod.Version, "v"), nil
		}
	}
	return "", fmt.Errorf("go.mod does not require %s", natsServerModule)
}
