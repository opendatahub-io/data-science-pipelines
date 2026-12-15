package end2end

import (
	"strings"

	"github.com/kubeflow/pipelines/backend/test/constants"
	"github.com/onsi/ginkgo/v2/types"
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

// shouldFailOnDisconnectedRun reports whether a run on an air-gapped
// (disconnected) cluster must fail because no spec was executed: if every
// selected spec was skipped (for example by the disconnected guard) or
// pending, the run would otherwise exit 0 without testing anything, because
// ginkgo's --fail-on-empty only covers filters that select zero specs, not
// specs that skip later. Suite-level setup nodes are not specs and are
// ignored.
func shouldFailOnDisconnectedRun(report types.Report, disconnectedCluster bool) bool {
	if !disconnectedCluster {
		return false
	}
	for _, spec := range report.SpecReports {
		if spec.LeafNodeType.Is(types.NodeTypesForSuiteLevelNodes) {
			continue
		}
		switch spec.State {
		case types.SpecStateSkipped, types.SpecStatePending, types.SpecStateInvalid:
			// Not executed.
		default:
			return false
		}
	}
	return true
}
