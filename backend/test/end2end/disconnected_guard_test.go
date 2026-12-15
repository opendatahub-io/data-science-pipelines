package end2end

import (
	"testing"

	"github.com/kubeflow/pipelines/backend/test/constants"
	"github.com/onsi/ginkgo/v2/types"
)

func TestShouldSkipOnDisconnected(t *testing.T) {
	testCases := []struct {
		name                string
		specLabels          []string
		disconnectedCluster bool
		want                bool
	}{
		{
			name:                "connected cluster never skips",
			specLabels:          []string{},
			disconnectedCluster: false,
			want:                false,
		},
		{
			name:                "connected cluster never skips even without the disconnected label",
			specLabels:          []string{constants.Smoke, constants.FullRegression},
			disconnectedCluster: false,
			want:                false,
		},
		{
			name:                "disconnected cluster runs specs labeled disconnected",
			specLabels:          []string{constants.Disconnected, constants.Smoke},
			disconnectedCluster: true,
			want:                false,
		},
		{
			name:                "disconnected cluster skips smoke-only specs",
			specLabels:          []string{constants.Smoke, constants.E2eCritical},
			disconnectedCluster: true,
			want:                true,
		},
		{
			name:                "disconnected cluster skips unlabeled specs",
			specLabels:          nil,
			disconnectedCluster: true,
			want:                true,
		},
		{
			name:                "label match is case-insensitive like Ginkgo",
			specLabels:          []string{"DISCONNECTED"},
			disconnectedCluster: true,
			want:                false,
		},
		{
			name:                "label match is exact, not substring",
			specLabels:          []string{"not-disconnected"},
			disconnectedCluster: true,
			want:                true,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := shouldSkipOnDisconnected(testCase.specLabels, testCase.disconnectedCluster)
			if got != testCase.want {
				t.Errorf("shouldSkipOnDisconnected(%v, %v) = %v, want %v",
					testCase.specLabels, testCase.disconnectedCluster, got, testCase.want)
			}
		})
	}
}

func TestShouldFailOnDisconnectedRun(t *testing.T) {
	specWithState := func(state types.SpecState) types.SpecReport {
		return types.SpecReport{State: state}
	}
	suiteLevelNode := types.SpecReport{
		LeafNodeType: types.NodeTypeBeforeSuite,
		State:        types.SpecStatePassed,
	}
	testCases := []struct {
		name                string
		report              types.Report
		disconnectedCluster bool
		want                bool
	}{
		{
			name: "connected cluster never fails",
			report: types.Report{SpecReports: []types.SpecReport{
				specWithState(types.SpecStateSkipped),
			}},
			disconnectedCluster: false,
			want:                false,
		},
		{
			name: "disconnected cluster with all specs skipped fails",
			report: types.Report{SpecReports: []types.SpecReport{
				specWithState(types.SpecStateSkipped),
				specWithState(types.SpecStateSkipped),
			}},
			disconnectedCluster: true,
			want:                true,
		},
		{
			name: "disconnected cluster with one executed spec passes",
			report: types.Report{SpecReports: []types.SpecReport{
				specWithState(types.SpecStateSkipped),
				specWithState(types.SpecStatePassed),
			}},
			disconnectedCluster: true,
			want:                false,
		},
		{
			name: "disconnected cluster with a failed spec counts as executed",
			report: types.Report{SpecReports: []types.SpecReport{
				specWithState(types.SpecStateFailed),
			}},
			disconnectedCluster: true,
			want:                false,
		},
		{
			name: "disconnected cluster with an interrupted spec counts as executed",
			report: types.Report{SpecReports: []types.SpecReport{
				specWithState(types.SpecStateInterrupted),
			}},
			disconnectedCluster: true,
			want:                false,
		},
		{
			name: "disconnected cluster with an invalid-state spec is not executed",
			report: types.Report{SpecReports: []types.SpecReport{
				specWithState(types.SpecStateInvalid),
			}},
			disconnectedCluster: true,
			want:                true,
		},
		{
			name: "disconnected cluster with only suite-level nodes fails",
			report: types.Report{SpecReports: []types.SpecReport{
				suiteLevelNode,
			}},
			disconnectedCluster: true,
			want:                true,
		},
		{
			name: "disconnected cluster with pending-only specs fails",
			report: types.Report{SpecReports: []types.SpecReport{
				specWithState(types.SpecStatePending),
			}},
			disconnectedCluster: true,
			want:                true,
		},
		{
			name:                "disconnected cluster with no specs fails",
			report:              types.Report{},
			disconnectedCluster: true,
			want:                true,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := shouldFailOnDisconnectedRun(testCase.report, testCase.disconnectedCluster)
			if got != testCase.want {
				t.Errorf("shouldFailOnDisconnectedRun(report with %d specs, %v) = %v, want %v",
					len(testCase.report.SpecReports), testCase.disconnectedCluster, got, testCase.want)
			}
		})
	}
}
