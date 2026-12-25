package restorer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareNewImageStack(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dump := writeTestFile(t, filepath.Join(root, "dump.xml"), "<mediawiki/>", 0o600)
	o := Options{DumpPath: dump, StateDir: filepath.Join(root, "state"), Target: TargetNew}
	if err := o.Normalize(); err != nil {
		t.Fatal(err)
	}
	layout, err := Prepare(o)
	if err != nil {
		t.Fatal(err)
	}
	settings := readTestFile(t, layout.SettingsPath)
	compose := readTestFile(t, layout.ComposePath)
	assertContains(t, settings, "$wgMainCacheType = CACHE_NONE;")
	assertNotContains(t, settings, "wfLoadExtension( 'OAuth' )")
	assertNotContains(t, settings, "wfLoadExtension( 'EventBus' )")
	assertContains(t, compose, "  mariadb:")
	assertContains(t, compose, "  mediawiki:")
	assertNotContains(t, compose, "  nats:")
	assertNotContains(t, compose, "nats-data")
	assertContains(t, compose, "mariadb-root-password:")
	validateCompose(t, layout)
	validatePHP(t, layout.SettingsPath)
}

func TestPrepareImageWithIntegrations(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dump := writeTestFile(t, filepath.Join(root, "dump.xml.gz"), "dump", 0o600)
	o := Options{
		DumpPath:         dump,
		StateDir:         filepath.Join(root, "state"),
		Target:           TargetNew,
		Elasticsearch:    true,
		EventBusURL:      "http://host.docker.internal:5001",
		OAuth:            true,
		OAuthCallbackURL: "http://localhost:3000/callback",
		BindAddress:      "192.0.2.25",
	}
	if err := o.Normalize(); err != nil {
		t.Fatal(err)
	}
	layout, err := Prepare(o)
	if err != nil {
		t.Fatal(err)
	}
	settings := readTestFile(t, layout.SettingsPath)
	compose := readTestFile(t, layout.ComposePath)
	for _, expected := range []string{
		"CACHE_NONE", "CirrusSearch", "wfLoadExtension( 'OAuth' )",
		"wfLoadExtension( 'EventBus' )", "http://host.docker.internal:5001",
	} {
		assertContains(t, settings, expected)
	}
	for _, expected := range []string{
		"  mediawiki:", "  maintenance:", "  nats:", "nats:2.15.1-alpine",
		`"-js", "-sd", "/data"`, "nats-data:/data", "/healthz?js-enabled-only=true",
		`"192.0.2.25:8227:80"`, `"192.0.2.25:4222:4222"`,
	} {
		assertContains(t, compose, expected)
	}
	assertContains(t, settings, "$wgServer = 'http://192.0.2.25:8227';")
	validateCompose(t, layout)
	validatePHP(t, layout.SettingsPath)
}

func TestPrepareImageWithIPv6BindAddress(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dump := writeTestFile(t, filepath.Join(root, "dump.xml"), "dump", 0o600)
	o := Options{
		DumpPath:    dump,
		StateDir:    filepath.Join(root, "state"),
		Target:      TargetNew,
		BindAddress: "2001:db8::52",
	}
	if err := o.Normalize(); err != nil {
		t.Fatal(err)
	}
	layout, err := Prepare(o)
	if err != nil {
		t.Fatal(err)
	}
	compose := readTestFile(t, layout.ComposePath)
	settings := readTestFile(t, layout.SettingsPath)
	assertContains(t, compose, `"[2001:db8::52]:8227:80"`)
	assertContains(t, settings, "$wgServer = 'http://[2001:db8::52]:8227';")
	validateCompose(t, layout)
	validatePHP(t, layout.SettingsPath)
}

func TestPrepareImageWithElasticsearch(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dump := writeTestFile(t, filepath.Join(root, "dump.xml"), "dump", 0o600)
	o := Options{
		DumpPath:      dump,
		StateDir:      filepath.Join(root, "state"),
		Target:        TargetNew,
		Elasticsearch: true,
	}
	if err := o.Normalize(); err != nil {
		t.Fatal(err)
	}
	layout, err := Prepare(o)
	if err != nil {
		t.Fatal(err)
	}
	settings := readTestFile(t, layout.SettingsPath)
	compose := readTestFile(t, layout.ComposePath)
	assertContains(t, settings, "wfLoadExtension( 'CirrusSearch' )")
	assertContains(t, compose, "  elasticsearch:")
	assertContains(t, compose, "  elasticsearch-data:")
	validateCompose(t, layout)
	validatePHP(t, layout.SettingsPath)
}

func TestPrepareExistingDatabase(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dump := writeTestFile(t, filepath.Join(root, "dump.xml"), "dump", 0o600)
	password := writeTestFile(t, filepath.Join(root, "db-password"), "existing-secret\n", 0o600)
	o := Options{
		DumpPath:       dump,
		StateDir:       filepath.Join(root, "state"),
		Target:         TargetExisting,
		DBHost:         "host.docker.internal",
		DBPasswordFile: password,
	}
	if err := o.Normalize(); err != nil {
		t.Fatal(err)
	}
	layout, err := Prepare(o)
	if err != nil {
		t.Fatal(err)
	}
	compose := readTestFile(t, layout.ComposePath)
	assertNotContains(t, compose, "  mariadb:")
	assertNotContains(t, compose, "mariadb-root-password:")
	if got := readTestFile(t, filepath.Join(o.StateDir, "mariadb-password")); got != "existing-secret\n" {
		t.Fatalf("copied database password = %q", got)
	}
	validateCompose(t, layout)
	validatePHP(t, layout.SettingsPath)
}

func writeTestFile(t *testing.T, path, contents string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func assertContains(t *testing.T, value, expected string) {
	t.Helper()
	if !strings.Contains(value, expected) {
		t.Fatalf("expected output to contain %q\n%s", expected, value)
	}
}

func assertNotContains(t *testing.T, value, unexpected string) {
	t.Helper()
	if strings.Contains(value, unexpected) {
		t.Fatalf("expected output not to contain %q\n%s", unexpected, value)
	}
}

func validateCompose(t *testing.T, layout Layout) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is unavailable")
	}
	output, err := exec.Command("docker", "compose", "--file", layout.ComposePath, "config", "--quiet").CombinedOutput()
	if err != nil {
		t.Fatalf("invalid Compose configuration: %v\n%s", err, output)
	}
}

func validatePHP(t *testing.T, path string) {
	t.Helper()
	if _, err := exec.LookPath("php"); err != nil {
		t.Skip("php is unavailable")
	}
	output, err := exec.Command("php", "-l", path).CombinedOutput()
	if err != nil {
		t.Fatalf("invalid LocalSettings.php: %v\n%s", err, output)
	}
}
