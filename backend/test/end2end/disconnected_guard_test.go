package end2end

import (
	"testing"

	"github.com/kubeflow/pipelines/backend/test/constants"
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
