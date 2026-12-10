package collector

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// metricNamePattern finds everything that looks like a metric of this
// exporter in a document.
var metricNamePattern = regexp.MustCompile(`technitium_[a-z0-9_]+`)

// binaryName matches metricNamePattern and is not a metric: it is the name of
// the binary and of the image.
const binaryName = "technitium_exporter"

// metricsFromMain are the metrics that main.go registers. This package does
// not export them, so they are not in its golden files.
var metricsFromMain = []string{
	"technitium_exporter_build_info", // the version collector
}

// documents are the files that name metrics, relative to this package.
// The optional ones are checked when they exist in the working tree.
var documents = []struct {
	path     string
	optional bool
}{
	{path: "../../README.md"},
	{path: "../../dashboards/technitium.json", optional: true},
	{path: "../../examples/alerts.yml", optional: true},
}

// TestDocumentedMetricsMatchTheGoldenOutput keeps the documentation, the
// dashboard and the alert rules in step with the metrics: a metric that is
// added, renamed or removed fails here until every document follows.
func TestDocumentedMetricsMatchTheGoldenOutput(t *testing.T) {
	exported := goldenMetricNames(t)
	for _, name := range metricsFromMain {
		exported[name] = true
	}

	for _, document := range documents {
		t.Run(filepath.Base(document.path), func(t *testing.T) {
			content, err := os.ReadFile(document.path)
			if errors.Is(err, fs.ErrNotExist) && document.optional {
				t.Skipf("%s is not in the working tree", document.path)
			}
			if err != nil {
				t.Fatal(err)
			}

			named := map[string]bool{}
			for _, match := range metricNamePattern.FindAllString(string(content), -1) {
				named[strings.TrimRight(match, "_")] = true
			}
			for name := range named {
				if !exported[name] && name != binaryName {
					t.Errorf("%s names %s, which the exporter does not export", document.path, name)
				}
			}

			if document.optional {
				return
			}
			for name := range exported {
				if !named[name] {
					t.Errorf("%s does not document the metric %s", document.path, name)
				}
			}
		})
	}
}

// goldenMetricNames returns the metric names of all golden files.
func goldenMetricNames(t *testing.T) map[string]bool {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", "*.prom"))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(content)) {
			// "# TYPE <name> <type>"
			fields := strings.Fields(line)
			if len(fields) == 4 && fields[0] == "#" && fields[1] == "TYPE" {
				names[fields[2]] = true
			}
		}
	}
	if len(names) == 0 {
		t.Fatal("the golden files contain no metrics")
	}
	return names
}
