package end2end

import (
	"strings"

	"github.com/kubeflow/pipelines/backend/test/constants"
)

// shouldSkipOnDisconnected reports whether a spec must be skipped on an
// air-gapped (disconnected) cluster: every spec that does not carry the
// Disconnected label is skipped. The Experiment-creating BeforeEach in
// e2e_suite_test.go applies this to every spec in the suite (before doing
// any per-spec cluster work), so compound label filters that
// expand the selection beyond the air-gap-safe subset (for example
// "FullRegression, smoke", where "," is an OR in Ginkgo) cannot run
// non-air-gap-safe specs; Ginkgo's LabelFilter grammar cannot express
// parentheses, so test-run.sh cannot intersect an arbitrary filter with
// the disconnected label itself.
func shouldSkipOnDisconnected(specLabels []string, disconnectedCluster bool) bool {
	if !disconnectedCluster {
		return false
	}
	for _, label := range specLabels {
		if strings.EqualFold(label, constants.Disconnected) {
			return false
		}
	}
	return true
}
