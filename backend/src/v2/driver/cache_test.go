// Copyright 2025 The Kubeflow Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package driver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kubeflow/pipelines/api/v2alpha1/go/pipelinespec"
	apiv2beta1 "github.com/kubeflow/pipelines/backend/api/v2beta1/go_client"
	"github.com/kubeflow/pipelines/backend/src/v2/driver/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"sigs.k8s.io/yaml"
)

func TestNativeCacheKeyForMigrated218ArtifactConsumer(t *testing.T) {
	fixtureDir := "../../apiserver/migration/mlmd/testdata/release_218"
	raw, err := os.ReadFile(filepath.Join(fixtureDir, "migration_fixture.json"))
	require.NoError(t, err)
	type capturedRun struct {
		UUID                 string
		PipelineSpecManifest string
	}
	var fixture struct {
		Source struct {
			KFP struct {
				Runs []capturedRun `json:"run_details"`
			}
		}
		Expected struct {
			Tasks []struct {
				Source     string
				TargetUUID string `json:"target_uuid"`
				Fields     struct {
					RunUUID, Name   string
					InputParameters []struct {
						ParameterKey string
						Value        any
					}
				}
			}
			ArtifactTasks []struct {
				Fields struct {
					TaskID, ArtifactID, ArtifactKey string
					Type                            apiv2beta1.IOType
				}
			} `json:"artifact_tasks"`
			CacheBackfill []struct {
				Source            string
				NativeFingerprint string `json:"native_fingerprint"`
			} `json:"cache_backfill"`
		}
	}
	require.NoError(t, json.Unmarshal(raw, &fixture))
	const producer = "mlmd.executions[id=4]"
	var runID, taskID, taskName, expectedFingerprint string
	parameters := map[string]any{}
	for _, task := range fixture.Expected.Tasks {
		if task.Source == producer {
			runID = task.Fields.RunUUID
			taskID = task.TargetUUID
			taskName = task.Fields.Name
			for _, input := range task.Fields.InputParameters {
				parameters[input.ParameterKey] = input.Value
			}
			break
		}
	}
	for _, candidate := range fixture.Expected.CacheBackfill {
		if candidate.Source == producer {
			expectedFingerprint = candidate.NativeFingerprint
			break
		}
	}
	require.NotEmpty(t, runID)
	require.NotEmpty(t, expectedFingerprint)
	inputArtifacts := map[string]*pipelinespec.ArtifactList{}
	for _, link := range fixture.Expected.ArtifactTasks {
		fields := link.Fields
		if fields.TaskID == taskID && fields.Type == apiv2beta1.IOType_TASK_OUTPUT_INPUT {
			inputArtifacts[fields.ArtifactKey] = &pipelinespec.ArtifactList{Artifacts: []*pipelinespec.RuntimeArtifact{{ArtifactId: fields.ArtifactID}}}
		}
	}
	require.Contains(t, inputArtifacts, "dataset")
	var run capturedRun
	for _, candidate := range fixture.Source.KFP.Runs {
		if candidate.UUID == runID {
			run = candidate
			break
		}
	}
	require.NotEmpty(t, run.PipelineSpecManifest)
	specJSON, err := yaml.YAMLToJSON([]byte(run.PipelineSpecManifest))
	require.NoError(t, err)
	var spec pipelinespec.PipelineSpec
	require.NoError(t, protojson.Unmarshal(specJSON, &spec))
	deploymentJSON, err := protojson.Marshal(spec.GetDeploymentSpec())
	require.NoError(t, err)
	var deployment pipelinespec.PipelineDeploymentConfig
	require.NoError(t, protojson.Unmarshal(deploymentJSON, &deployment))
	task := spec.GetRoot().GetDag().GetTasks()[taskName]
	require.NotNil(t, task)
	component := spec.GetComponents()[task.GetComponentRef().GetName()]
	container := deployment.GetExecutors()[component.GetExecutorLabel()].GetContainer()
	require.NotNil(t, container)
	resolvedParameters, err := structpb.NewStruct(parameters)
	require.NoError(t, err)
	input := &pipelinespec.ExecutorInput{
		Inputs: &pipelinespec.ExecutorInput_Inputs{ParameterValues: resolvedParameters.GetFields(), Artifacts: inputArtifacts},
		// The captured Workflow enables log publishing.
		Outputs: provisionOutputs("s3://fixture", taskName, component.GetOutputDefinitions(), "cache-parity", "true"),
	}
	opts := common.Options{Task: task, Component: component, Container: container, PipelineName: spec.GetPipelineInfo().GetName()}
	key, err := getFingerPrint(opts, input, nil)
	require.NoError(t, err)
	require.Equal(t, expectedFingerprint, key)
}

func TestGetFingerPrintIsDeterministicForEquivalentPVCSets(t *testing.T) {
	opts := common.Options{
		Component: &pipelinespec.ComponentSpec{
			OutputDefinitions: &pipelinespec.ComponentOutputsSpec{
				Parameters: map[string]*pipelinespec.ComponentOutputsSpec_ParameterSpec{
					"output1": {ParameterType: pipelinespec.ParameterType_STRING},
				},
			},
		},
		Container: &pipelinespec.PipelineDeploymentConfig_PipelineContainerSpec{
			Image:   "test-image:latest",
			Command: []string{"python", "main.py"},
			Args:    []string{"--flag"},
		},
	}
	executorInput := &pipelinespec.ExecutorInput{
		Inputs: &pipelinespec.ExecutorInput_Inputs{
			ParameterValues: map[string]*structpb.Value{
				"input1": structpb.NewStringValue("value1"),
			},
		},
	}

	fingerprintA, err := getFingerPrint(opts, executorInput, []string{"pvc-b", "pvc-a", "pvc-b"})
	require.NoError(t, err)
	require.NotEmpty(t, fingerprintA)

	fingerprintB, err := getFingerPrint(opts, executorInput, []string{"pvc-a", "pvc-b"})
	require.NoError(t, err)
	require.NotEmpty(t, fingerprintB)

	assert.Equal(t, fingerprintA, fingerprintB)
}

func TestGetFingerPrintIncludesPipelineName(t *testing.T) {
	baseOpts := common.Options{
		Component: &pipelinespec.ComponentSpec{
			OutputDefinitions: &pipelinespec.ComponentOutputsSpec{
				Parameters: map[string]*pipelinespec.ComponentOutputsSpec_ParameterSpec{
					"output1": {ParameterType: pipelinespec.ParameterType_STRING},
				},
			},
		},
		Container: &pipelinespec.PipelineDeploymentConfig_PipelineContainerSpec{
			Image:   "test-image:latest",
			Command: []string{"python", "main.py"},
		},
	}
	executorInput := &pipelinespec.ExecutorInput{
		Inputs: &pipelinespec.ExecutorInput_Inputs{
			ParameterValues: map[string]*structpb.Value{
				"input1": structpb.NewStringValue("value1"),
			},
		},
	}

	optsA := baseOpts
	optsA.PipelineName = "pipeline-a"
	fingerprintA, err := getFingerPrint(optsA, executorInput, nil)
	require.NoError(t, err)

	optsB := baseOpts
	optsB.PipelineName = "pipeline-b"
	fingerprintB, err := getFingerPrint(optsB, executorInput, nil)
	require.NoError(t, err)

	assert.NotEqual(t, fingerprintA, fingerprintB)
}

func TestGetFingerPrintsAndIDReturnsEarlyWhenCachingDisabled(t *testing.T) {
	execution := &Execution{
		ExecutorInput: &pipelinespec.ExecutorInput{},
	}
	opts := &common.Options{
		CacheDisabled: true,
		Task: &pipelinespec.PipelineTaskSpec{
			CachingOptions: &pipelinespec.PipelineTaskSpec_CachingOptions{
				EnableCache: true,
			},
		},
	}

	fingerprint, task, err := getFingerPrintsAndID(context.Background(), execution, nil, opts, nil)
	require.NoError(t, err)
	assert.Empty(t, fingerprint)
	assert.Nil(t, task)
}

func TestGetFingerPrintsAndIDReturnsEarlyWhenExecutionWillNotTrigger(t *testing.T) {
	execution := &Execution{
		ExecutorInput: &pipelinespec.ExecutorInput{},
		Condition:     proto.Bool(false),
	}
	opts := &common.Options{
		Task: &pipelinespec.PipelineTaskSpec{
			CachingOptions: &pipelinespec.PipelineTaskSpec_CachingOptions{
				EnableCache: true,
			},
		},
	}

	fingerprint, task, err := getFingerPrintsAndID(context.Background(), execution, nil, opts, nil)
	require.NoError(t, err)
	assert.Empty(t, fingerprint)
	assert.Nil(t, task)
}

func TestGetFingerPrintsAndIDReturnsEarlyWhenTaskCachingDisabled(t *testing.T) {
	execution := &Execution{
		ExecutorInput: &pipelinespec.ExecutorInput{},
	}
	opts := &common.Options{
		Task: &pipelinespec.PipelineTaskSpec{
			CachingOptions: &pipelinespec.PipelineTaskSpec_CachingOptions{
				EnableCache: false,
			},
		},
	}

	fingerprint, task, err := getFingerPrintsAndID(context.Background(), execution, nil, opts, nil)
	require.NoError(t, err)
	assert.Empty(t, fingerprint)
	assert.Nil(t, task)
}

func TestGetFingerPrintsAndIDReturnsEarlyWhenTaskCachingOptionsMissing(t *testing.T) {
	execution := &Execution{
		ExecutorInput: &pipelinespec.ExecutorInput{},
	}
	opts := &common.Options{
		Task: &pipelinespec.PipelineTaskSpec{},
	}

	fingerprint, task, err := getFingerPrintsAndID(context.Background(), execution, nil, opts, nil)
	require.NoError(t, err)
	assert.Empty(t, fingerprint)
	assert.Nil(t, task)
}

func TestGetFingerPrintsAndIDReturnsNilTaskForCacheMissWithoutAPIError(t *testing.T) {
	execution := &Execution{
		ExecutorInput: &pipelinespec.ExecutorInput{},
	}
	opts := &common.Options{
		Component: &pipelinespec.ComponentSpec{},
		Container: &pipelinespec.PipelineDeploymentConfig_PipelineContainerSpec{
			Image: "test-image",
		},
		Task: &pipelinespec.PipelineTaskSpec{
			TaskInfo: &pipelinespec.PipelineTaskInfo{Name: "my-task"},
			CachingOptions: &pipelinespec.PipelineTaskSpec_CachingOptions{
				EnableCache: true,
			},
		},
		Namespace: "default",
	}
	api := &fakeCacheLookupAPI{}

	fingerprint, task, err := getFingerPrintsAndID(context.Background(), execution, api, opts, nil)
	require.NoError(t, err)
	require.NotEmpty(t, fingerprint)
	assert.Nil(t, task)
}

func TestGetFingerPrintsAndIDUsesFindCachedTask(t *testing.T) {
	execution := &Execution{
		ExecutorInput: &pipelinespec.ExecutorInput{},
	}
	cachedTask := &apiv2beta1.PipelineTask{
		TaskId:           "cached-task-id",
		RunId:            "cached-run-id",
		CacheFingerprint: "existing-cache-fingerprint",
		State:            apiv2beta1.PipelineTask_SUCCEEDED,
	}
	opts := &common.Options{
		Component: &pipelinespec.ComponentSpec{},
		Container: &pipelinespec.PipelineDeploymentConfig_PipelineContainerSpec{
			Image: "test-image",
		},
		Task: &pipelinespec.PipelineTaskSpec{
			TaskInfo: &pipelinespec.PipelineTaskInfo{Name: "my-task"},
			CachingOptions: &pipelinespec.PipelineTaskSpec_CachingOptions{
				EnableCache: true,
			},
		},
		Namespace: "default",
	}
	api := &fakeCacheLookupAPI{
		findCachedTaskResponse: &apiv2beta1.FindCachedTaskResponse{
			Task: cachedTask,
		},
	}

	fingerprint, task, err := getFingerPrintsAndID(context.Background(), execution, api, opts, nil)
	require.NoError(t, err)
	require.NotEmpty(t, fingerprint)
	require.NotNil(t, task)
	assert.Equal(t, cachedTask.GetTaskId(), task.GetTaskId())
	require.NotNil(t, api.findCachedTaskRequest)
	assert.Equal(t, opts.Namespace, api.findCachedTaskRequest.GetNamespace())
	assert.Equal(t, fingerprint, api.findCachedTaskRequest.GetCacheFingerprint())
}

func TestCloneCachedOutputsForTaskRestampsProducers(t *testing.T) {
	iterationIndex := 3
	outputs := &apiv2beta1.PipelineTask_InputOutputs{
		Parameters: []*apiv2beta1.PipelineTask_InputOutputs_IOParameter{
			{
				ParameterKey: "result",
				Producer: &apiv2beta1.IOProducer{
					TaskName:  "cached-task",
					Iteration: proto.Int64(0),
				},
			},
		},
		Artifacts: []*apiv2beta1.PipelineTask_InputOutputs_IOArtifact{
			{
				ArtifactKey: "model",
				Producer: &apiv2beta1.IOProducer{
					TaskName:  "cached-task",
					Iteration: proto.Int64(0),
				},
			},
		},
	}

	clonedOutputs, err := cloneCachedOutputsForTask(outputs, "current-task", &iterationIndex)
	require.NoError(t, err)
	require.NotNil(t, clonedOutputs)

	assert.Equal(t, "current-task", clonedOutputs.GetParameters()[0].GetProducer().GetTaskName())
	assert.Equal(t, int64(iterationIndex), *clonedOutputs.GetParameters()[0].GetProducer().Iteration)
	assert.Equal(t, "current-task", clonedOutputs.GetArtifacts()[0].GetProducer().GetTaskName())
	assert.Equal(t, int64(iterationIndex), *clonedOutputs.GetArtifacts()[0].GetProducer().Iteration)

	assert.Equal(t, "cached-task", outputs.GetParameters()[0].GetProducer().GetTaskName())
	assert.Equal(t, "cached-task", outputs.GetArtifacts()[0].GetProducer().GetTaskName())
}

func TestCloneCachedOutputsForTaskNormalizesOutputTypesToCurrentContext(t *testing.T) {
	loopOutputs := &apiv2beta1.PipelineTask_InputOutputs{
		Parameters: []*apiv2beta1.PipelineTask_InputOutputs_IOParameter{{
			ParameterKey: "result",
			Type:         apiv2beta1.IOType_ITERATOR_OUTPUT,
			Producer:     &apiv2beta1.IOProducer{TaskName: "cached-task", Iteration: proto.Int64(0)},
		}},
		Artifacts: []*apiv2beta1.PipelineTask_InputOutputs_IOArtifact{{
			ArtifactKey: "model",
			Type:        apiv2beta1.IOType_ITERATOR_OUTPUT,
			Producer:    &apiv2beta1.IOProducer{TaskName: "cached-task", Iteration: proto.Int64(0)},
		}},
	}

	nonLoopOutputs, err := cloneCachedOutputsForTask(loopOutputs, "current-task", nil)
	require.NoError(t, err)
	assert.Equal(t, apiv2beta1.IOType_OUTPUT, nonLoopOutputs.GetParameters()[0].GetType())
	assert.Equal(t, apiv2beta1.IOType_OUTPUT, nonLoopOutputs.GetArtifacts()[0].GetType())

	iterationIndex := 2
	loopOutputsRestamped, err := cloneCachedOutputsForTask(loopOutputs, "current-task", &iterationIndex)
	require.NoError(t, err)
	assert.Equal(t, apiv2beta1.IOType_ITERATOR_OUTPUT, loopOutputsRestamped.GetParameters()[0].GetType())
	assert.Equal(t, apiv2beta1.IOType_ITERATOR_OUTPUT, loopOutputsRestamped.GetArtifacts()[0].GetType())
	assert.Equal(t, int64(iterationIndex), *loopOutputsRestamped.GetParameters()[0].GetProducer().Iteration)
}

type fakeCacheLookupAPI struct {
	findCachedTaskRequest  *apiv2beta1.FindCachedTaskRequest
	findCachedTaskResponse *apiv2beta1.FindCachedTaskResponse
}

func (f *fakeCacheLookupAPI) GetRun(context.Context, *apiv2beta1.GetRunRequest) (*apiv2beta1.Run, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) ListRuns(context.Context, *apiv2beta1.ListRunsRequest) (*apiv2beta1.ListRunsResponse, error) {
	return &apiv2beta1.ListRunsResponse{}, nil
}

func (f *fakeCacheLookupAPI) CreateTask(context.Context, *apiv2beta1.CreateTaskRequest) (*apiv2beta1.PipelineTask, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) UpdateTask(context.Context, *apiv2beta1.UpdateTaskRequest) (*apiv2beta1.PipelineTask, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) UpdateTasksBulk(context.Context, *apiv2beta1.UpdateTasksBulkRequest) (*apiv2beta1.UpdateTasksBulkResponse, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) GetTask(context.Context, *apiv2beta1.GetTaskRequest) (*apiv2beta1.PipelineTask, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) ListTasks(context.Context, *apiv2beta1.ListTasksRequest) (*apiv2beta1.ListTasksResponse, error) {
	return &apiv2beta1.ListTasksResponse{}, nil
}

func (f *fakeCacheLookupAPI) FindCachedTask(_ context.Context, req *apiv2beta1.FindCachedTaskRequest) (*apiv2beta1.FindCachedTaskResponse, error) {
	f.findCachedTaskRequest = proto.Clone(req).(*apiv2beta1.FindCachedTaskRequest)
	if f.findCachedTaskResponse == nil {
		return &apiv2beta1.FindCachedTaskResponse{}, nil
	}
	return proto.Clone(f.findCachedTaskResponse).(*apiv2beta1.FindCachedTaskResponse), nil
}

func (f *fakeCacheLookupAPI) CreateArtifact(context.Context, *apiv2beta1.CreateArtifactRequest) (*apiv2beta1.Artifact, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) CreateArtifactsBulk(context.Context, *apiv2beta1.CreateArtifactsBulkRequest) (*apiv2beta1.CreateArtifactsBulkResponse, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) ListArtifactsByURI(context.Context, string, string) ([]*apiv2beta1.Artifact, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) ListArtifactTasks(context.Context, *apiv2beta1.ListArtifactTasksRequest) (*apiv2beta1.ListArtifactTasksResponse, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) CreateArtifactTask(context.Context, *apiv2beta1.CreateArtifactTaskRequest) (*apiv2beta1.ArtifactTask, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) CreateArtifactTasks(context.Context, *apiv2beta1.CreateArtifactTasksBulkRequest) (*apiv2beta1.CreateArtifactTasksBulkResponse, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) GetPipelineVersion(context.Context, *apiv2beta1.GetPipelineVersionRequest) (*apiv2beta1.PipelineVersion, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) FetchPipelineSpecFromRun(context.Context, *apiv2beta1.Run) (*structpb.Struct, error) {
	return nil, nil
}

func (f *fakeCacheLookupAPI) UpdateStatuses(context.Context, *apiv2beta1.Run, *structpb.Struct, *apiv2beta1.PipelineTask) error {
	return nil
}

func TestGetFingerPrintUsesCustomCacheKey(t *testing.T) {
	opts := common.Options{
		Task: &pipelinespec.PipelineTaskSpec{
			ComponentRef: &pipelinespec.ComponentRef{Name: "my-component"},
			CachingOptions: &pipelinespec.PipelineTaskSpec_CachingOptions{
				EnableCache: true,
				CacheKey:    "my-custom-cache-key",
			},
		},
	}

	fingerprint, err := getFingerPrint(opts, &pipelinespec.ExecutorInput{}, []string{"ignored-pvc"})
	require.NoError(t, err)
	assert.Equal(t, "ad05e747b67b95e4fc4ce080cdb5850f89744360a85753b90a1a434d46dedd2e", fingerprint)
}

func TestGetFingerPrintCustomCacheKeyIgnoresResolvedInputsAndContainerShape(t *testing.T) {
	baseOpts := common.Options{
		Task: &pipelinespec.PipelineTaskSpec{
			ComponentRef: &pipelinespec.ComponentRef{Name: "my-component"},
			CachingOptions: &pipelinespec.PipelineTaskSpec_CachingOptions{
				EnableCache: true,
				CacheKey:    "my-custom-cache-key",
			},
		},
	}
	optsA := baseOpts
	optsA.Component = &pipelinespec.ComponentSpec{
		OutputDefinitions: &pipelinespec.ComponentOutputsSpec{
			Parameters: map[string]*pipelinespec.ComponentOutputsSpec_ParameterSpec{
				"output1": {ParameterType: pipelinespec.ParameterType_STRING},
			},
		},
	}
	optsA.Container = &pipelinespec.PipelineDeploymentConfig_PipelineContainerSpec{
		Image:   "image-a:latest",
		Command: []string{"python", "main.py"},
		Args:    []string{"--flag-a"},
	}
	inputA := &pipelinespec.ExecutorInput{
		Inputs: &pipelinespec.ExecutorInput_Inputs{
			ParameterValues: map[string]*structpb.Value{
				"input1": structpb.NewStringValue("value-a"),
			},
		},
	}

	optsB := baseOpts
	optsB.Component = &pipelinespec.ComponentSpec{}
	optsB.Container = &pipelinespec.PipelineDeploymentConfig_PipelineContainerSpec{
		Image:   "image-b:latest",
		Command: []string{"python", "other.py"},
		Args:    []string{"--flag-b"},
	}
	inputB := &pipelinespec.ExecutorInput{
		Inputs: &pipelinespec.ExecutorInput_Inputs{
			ParameterValues: map[string]*structpb.Value{
				"input1": structpb.NewStringValue("value-b"),
			},
		},
	}

	fingerprintA, err := getFingerPrint(optsA, inputA, []string{"pvc-a"})
	require.NoError(t, err)
	fingerprintB, err := getFingerPrint(optsB, inputB, []string{"pvc-b", "pvc-c"})
	require.NoError(t, err)

	assert.Equal(t, fingerprintA, fingerprintB)
	assert.Equal(t, "ad05e747b67b95e4fc4ce080cdb5850f89744360a85753b90a1a434d46dedd2e", fingerprintA)
}

func TestGetFingerPrintCustomCacheKeyStillScopesByComponent(t *testing.T) {
	optsA := common.Options{
		Task: &pipelinespec.PipelineTaskSpec{
			ComponentRef: &pipelinespec.ComponentRef{Name: "my-component"},
			CachingOptions: &pipelinespec.PipelineTaskSpec_CachingOptions{
				EnableCache: true,
				CacheKey:    "my-custom-cache-key",
			},
		},
	}
	optsB := common.Options{
		Task: &pipelinespec.PipelineTaskSpec{
			ComponentRef: &pipelinespec.ComponentRef{Name: "other-component"},
			CachingOptions: &pipelinespec.PipelineTaskSpec_CachingOptions{
				EnableCache: true,
				CacheKey:    "my-custom-cache-key",
			},
		},
	}

	fingerprintA, err := getFingerPrint(optsA, &pipelinespec.ExecutorInput{}, nil)
	require.NoError(t, err)
	fingerprintB, err := getFingerPrint(optsB, &pipelinespec.ExecutorInput{}, nil)
	require.NoError(t, err)

	assert.Equal(t, "ad05e747b67b95e4fc4ce080cdb5850f89744360a85753b90a1a434d46dedd2e", fingerprintA)
	assert.Equal(t, "3b3a067cac2d9161742542c6afa8a1291699e27c637dd0d5d66cd8b2bdc5ab76", fingerprintB)
	assert.NotEqual(t, fingerprintA, fingerprintB)
}
