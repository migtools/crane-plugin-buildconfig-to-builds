package buildconfig

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"
)

// reportEntry is the minimal shape the report needs from an output file:
// apiVersion, kind, name, and the conversion-outcome annotation.
type reportEntry struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
		Name        string            `json:"name"`
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
}

// group returns the API group of the entry's apiVersion: "shipwright.io" for
// "shipwright.io/v1beta1", "" for core "v1".
func (e reportEntry) group() string {
	if i := strings.Index(e.APIVersion, "/"); i >= 0 {
		return e.APIVersion[:i]
	}
	return ""
}

// ConversionSummary holds the per-outcome counts collected from a crane apply
// output directory.
type ConversionSummary struct {
	Converted             int
	ConvertedWithWarnings int
	Skipped               int
	Failed                int
}

// String renders the one-line batch tally this mode exists to print. The
// format is fixed so tests and operators can match it exactly.
func (s ConversionSummary) String() string {
	return fmt.Sprintf("BuildConfig conversion summary: %d converted, %d converted-with-warnings, %d skipped, %d failed",
		s.Converted, s.ConvertedWithWarnings, s.Skipped, s.Failed)
}

// RunReport walks a crane apply output directory, counts the
// conversion-outcome annotations the plugin stamped during transform, and
// writes the summary line to out.
//
// Crane execs this binary once per resource and each process handles exactly
// one BuildConfig, so no single run can print a batch tally: the outcomes are
// instead recorded as annotations on the output resources — on the generated
// Builds for converted and converted-with-warnings, and on the passed-through
// BuildConfigs for skipped and failed (BUILD-2318/BUILD-2319). This mode
// re-reads that record, which is the whole batch in machine-readable form.
//
// dir is the crane apply output directory. When it contains a resources/
// subdirectory only that subtree is walked, so the combined output.yaml (a
// duplicate of resources/) is not double-counted; any other directory is
// walked directly. Files that are unreadable, malformed, or carry an unknown
// outcome never abort the count: they are reported as warnings on stderr and
// skipped.
func RunReport(dir string, out io.Writer) error {
	summary, warnings, err := collectSummary(dir)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		fmt.Fprintf(os.Stderr, "report: %s\n", w)
	}
	_, err = fmt.Fprintln(out, summary.String())
	return err
}

// collectSummary walks dir and returns the outcome counts plus human-readable
// warnings for everything that could not be counted.
func collectSummary(dir string) (ConversionSummary, []string, error) {
	var summary ConversionSummary
	var warnings []string

	if dir == "" {
		return summary, warnings, fmt.Errorf("no directory given")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return summary, warnings, err
	}
	if !info.IsDir() {
		return summary, warnings, fmt.Errorf("%s is not a directory", dir)
	}

	// Prefer the resources/ subtree when present: the apply output also holds
	// output.yaml, which duplicates every resource and would double-count.
	root := dir
	if _, err := os.Stat(filepath.Join(dir, "resources")); err == nil {
		root = filepath.Join(dir, "resources")
	}

	err = filepath.Walk(root, func(path string, fi os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if fi.IsDir() {
			return nil
		}
		if ext := strings.ToLower(filepath.Ext(path)); ext != ".yaml" && ext != ".yml" {
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("cannot read %s: %v", path, err))
			return nil
		}
		var entry reportEntry
		if err := yaml.Unmarshal(data, &entry); err != nil {
			warnings = append(warnings, fmt.Sprintf("cannot parse %s: %v", path, err))
			return nil
		}

		// Only the two shapes this plugin stamps outcomes on are counted.
		switch {
		case entry.Kind == "Build" && entry.group() == "shipwright.io":
		case entry.Kind == "BuildConfig" && entry.group() == "build.openshift.io":
		default:
			return nil
		}

		outcome, ok := entry.Metadata.Annotations[string(ConversionOutcomeAnnotation)]
		if !ok {
			warnings = append(warnings, fmt.Sprintf("%s %s/%s has no %s annotation; was it processed by this plugin?",
				entry.Kind, entry.APIVersion, entry.Metadata.Name, ConversionOutcomeAnnotation))
			return nil
		}

		switch OutcomeState(outcome) {
		case OutcomeConverted:
			summary.Converted++
		case OutcomeConvertedWithWarnings:
			summary.ConvertedWithWarnings++
		case OutcomeSkipped:
			summary.Skipped++
		case OutcomeFailed:
			summary.Failed++
		default:
			warnings = append(warnings, fmt.Sprintf("%s %s/%s carries unknown outcome %q", entry.Kind, entry.APIVersion, entry.Metadata.Name, outcome))
		}
		return nil
	})
	if err != nil {
		return summary, warnings, fmt.Errorf("walking %s: %w", root, err)
	}

	return summary, warnings, nil
}
