package end2end

import (
	"fmt"
	"strings"

	"github.com/kubeflow/pipelines/backend/test/constants"
	"github.com/onsi/ginkgo/v2/types"
)

// shouldSkipOnDisconnected reports whether a spec must be skipped on an
// air-gapped (disconnected) cluster: every spec that does not carry the
// Disconnected label is skipped. The Experiment-creating BeforeEach in
// e2e_suite_test.go applies this to every spec in the suite (before doing
// any per-spec cluster work), so compound label filters that expand the
// selection beyond the air-gap-safe subset (for example "FullRegression,
// smoke", where "," is an OR in Ginkgo) cannot run non-air-gap-safe specs.
// test-run.sh passes compound filters through verbatim and does not wrap
// them, so the filtering itself cannot be fixed at the runner level.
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

// disconnectedSkipMessage is the message the guard skips non-air-gap-safe
// specs with. It carries constants.FilteredTests so the JUnit/JSON filter
// reporter in e2e_suite_test.go drops these skips from the published
// reports, matching the TLS-skip convention.
func disconnectedSkipMessage() string {
	return fmt.Sprintf("%s air-gapped cluster: spec is not labeled 'disconnected'", constants.FilteredTests)
}

// shouldFailOnDisconnectedRun reports whether a run on an air-gapped
// (disconnected) cluster must fail because no spec was executed: if every
// selected spec was skipped (for example by the disconnected guard) or
// pending, the run would otherwise exit 0 without testing anything, because
// ginkgo's --fail-on-empty only covers selections with no runnable specs,
// not specs that skip at runtime. Runs that already failed or were
// interrupted (report.SuiteSucceeded false) stay silent so the real failure
// propagates. Suite-level setup nodes are not specs and are ignored.
func shouldFailOnDisconnectedRun(report types.Report, disconnectedCluster bool) bool {
	if !disconnectedCluster || !report.SuiteSucceeded {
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

// disconnectedGuardFailureSpecReport returns a spec-shaped failed entry the
// JUnit/JSON ReportAfterSuite appends to the published reports when
// shouldFailOnDisconnectedRun fires. It must not be a suite-level node,
// otherwise the filter reporter would drop it and the published reports
// would show zero testcases with no failure reason despite the nonzero
// exit code.
func disconnectedGuardFailureSpecReport() types.SpecReport {
	return types.SpecReport{
		ContainerHierarchyTexts: []string{"AIPipelinesE2ETests"},
		LeafNodeType:            types.NodeTypeIt,
		LeafNodeText:            "disconnected guard: no spec was executed",
		State:                   types.SpecStateFailed,
		Failure: types.Failure{
			Message: "air-gapped cluster: no spec was executed (all selected specs were skipped or pending); " +
				"pass a label filter that matches specs labeled 'disconnected', for example smoke",
		},
	}
}
