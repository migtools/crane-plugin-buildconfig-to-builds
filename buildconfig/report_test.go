package buildconfig

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeReportFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func buildYAML(name, namespace, outcome string) string {
	return `apiVersion: shipwright.io/v1beta1
kind: Build
metadata:
  name: ` + name + `
  namespace: ` + namespace + `
  annotations:
    buildconfig-to-shipwright/conversion-outcome: "` + outcome + `"
spec: {}
`
}

func buildConfigYAML(name, namespace, outcome string) string {
	return `apiVersion: build.openshift.io/v1
kind: BuildConfig
metadata:
  name: ` + name + `
  namespace: ` + namespace + `
  annotations:
    buildconfig-to-shipwright/conversion-outcome: "` + outcome + `"
spec: {}
`
}

func TestRunReportCountsAllOutcomes(t *testing.T) {
	dir := t.TempDir()
	ns := filepath.Join(dir, "resources", "demo")

	writeReportFile(t, filepath.Join(ns, "Build_shipwright.io_v1beta1_demo_webapp.yaml"),
		buildYAML("webapp", "demo", string(OutcomeConverted)))
	writeReportFile(t, filepath.Join(ns, "Build_shipwright.io_v1beta1_demo_api.yaml"),
		buildYAML("api", "demo", string(OutcomeConverted)))
	writeReportFile(t, filepath.Join(ns, "Build_shipwright.io_v1beta1_demo_webapp-warn.yaml"),
		buildYAML("webapp-warn", "demo", string(OutcomeConvertedWithWarnings)))
	writeReportFile(t, filepath.Join(ns, "BuildConfig_build.openshift.io_v1_demo_custom.yaml"),
		buildConfigYAML("custom", "demo", string(OutcomeSkipped)))
	writeReportFile(t, filepath.Join(ns, "BuildConfig_build.openshift.io_v1_demo_jenkins.yaml"),
		buildConfigYAML("jenkins", "demo", string(OutcomeSkipped)))
	writeReportFile(t, filepath.Join(ns, "BuildConfig_build.openshift.io_v1_demo_broken.yaml"),
		buildConfigYAML("broken", "demo", string(OutcomeFailed)))

	// Decoys: neither shape the plugin stamps outcomes on.
	writeReportFile(t, filepath.Join(ns, "Pod__v1_demo_web.yaml"), `apiVersion: v1
kind: Pod
metadata:
  name: web
  namespace: demo
`)
	writeReportFile(t, filepath.Join(dir, "README.txt"), "not yaml")

	var out bytes.Buffer
	if err := RunReport(dir, &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "BuildConfig conversion summary: 2 converted, 1 converted-with-warnings, 2 skipped, 1 failed\n"
	if got := out.String(); got != want {
		t.Errorf("expected output %q, got %q", want, got)
	}
}

func TestRunReportWalksResourcesSubtreeOnly(t *testing.T) {
	dir := t.TempDir()
	// The apply output layout: output.yaml duplicates resources/. Pointing the
	// report at the apply output dir must not double-count.
	writeReportFile(t, filepath.Join(dir, "output.yaml"),
		buildYAML("webapp", "demo", string(OutcomeConverted)))
	writeReportFile(t, filepath.Join(dir, "resources", "demo", "Build_shipwright.io_v1beta1_demo_webapp.yaml"),
		buildYAML("webapp", "demo", string(OutcomeConverted)))

	var out bytes.Buffer
	if err := RunReport(dir, &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "BuildConfig conversion summary: 1 converted, 0 converted-with-warnings, 0 skipped, 0 failed\n"
	if got := out.String(); got != want {
		t.Errorf("expected output %q, got %q", want, got)
	}
}

func TestRunReportAcceptsResourcesRootDirectly(t *testing.T) {
	dir := t.TempDir()
	writeReportFile(t, filepath.Join(dir, "demo", "Build_shipwright.io_v1beta1_demo_webapp.yaml"),
		buildYAML("webapp", "demo", string(OutcomeConverted)))

	var out bytes.Buffer
	if err := RunReport(dir, &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "BuildConfig conversion summary: 1 converted, 0 converted-with-warnings, 0 skipped, 0 failed\n"
	if got := out.String(); got != want {
		t.Errorf("expected output %q, got %q", want, got)
	}
}

func TestRunReportEmptyDirectory(t *testing.T) {
	var out bytes.Buffer
	if err := RunReport(t.TempDir(), &out); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	want := "BuildConfig conversion summary: 0 converted, 0 converted-with-warnings, 0 skipped, 0 failed\n"
	if got := out.String(); got != want {
		t.Errorf("expected output %q, got %q", want, got)
	}
}

func TestRunReportResilientToBadFiles(t *testing.T) {
	dir := t.TempDir()
	ns := filepath.Join(dir, "resources", "demo")

	writeReportFile(t, filepath.Join(ns, "Build_shipwright.io_v1beta1_demo_webapp.yaml"),
		buildYAML("webapp", "demo", string(OutcomeConverted)))
	// Malformed YAML: warned about, but the rest of the batch still counts.
	writeReportFile(t, filepath.Join(ns, "broken.yaml"), "\t not: valid: yaml: [")
	// Unknown outcome value: warned about, not counted.
	writeReportFile(t, filepath.Join(ns, "Build_shipwright.io_v1beta1_demo_odd.yaml"),
		buildYAML("odd", "demo", "partially-converted"))
	// A Build this plugin never stamped: warned about, not counted.
	writeReportFile(t, filepath.Join(ns, "Build_shipwright.io_v1beta1_demo_foreign.yaml"),
		`apiVersion: shipwright.io/v1beta1
kind: Build
metadata:
  name: foreign
  namespace: demo
`)

	summary, warnings, err := collectSummary(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if summary.Converted != 1 {
		t.Errorf("expected 1 converted, got %d", summary.Converted)
	}

	joined := strings.Join(warnings, "\n")
	for _, want := range []string{"broken.yaml", `unknown outcome "partially-converted"`, "no buildconfig-to-shipwright/conversion-outcome annotation"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected warning mentioning %q, warnings: %s", want, joined)
		}
	}
}

func TestRunReportErrors(t *testing.T) {
	tests := []struct {
		name string
		dir  string
	}{
		{name: "empty path", dir: ""},
		{name: "missing directory", dir: filepath.Join(t.TempDir(), "nope")},
	}

	fileDir := t.TempDir()
	file := filepath.Join(fileDir, "a-file.yaml")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	tests = append(tests, struct {
		name string
		dir  string
	}{name: "file instead of directory", dir: file})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := RunReport(tt.dir, &out); err == nil {
				t.Error("expected an error, got none")
			}
		})
	}
}
