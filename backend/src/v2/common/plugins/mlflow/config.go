package mlflow

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/golang/glog"
	commonplugins "github.com/kubeflow/pipelines/backend/src/common/plugins"
	commonmlflow "github.com/kubeflow/pipelines/backend/src/common/plugins/mlflow"
	"github.com/spf13/viper"
)

const (
	mlflowRunID     = "MLFLOW_RUN_ID"
	kfpMLflowConfig = "KFP_MLFLOW_CONFIG"
	// driverCABundlePathDefault is the file the Argo compiler mounts for
	// CABUNDLE_CONFIGMAP_NAME / CABUNDLE_SECRET_NAME. It matches
	// apiserver/common.CustomCaCertPath.
	driverCABundlePathDefault = "/kfp/certs/ca.crt"
)

// driverCABundlePath is the pipeline CA mount used when KFP_MLFLOW_CONFIG
// does not carry a bundle path. Tests replace it.
var driverCABundlePath = driverCABundlePathDefault

func GetStringConfig(configName string) string {
	return viper.GetString(configName)
}

func GetMLflowRunID() string {
	return GetStringConfig(mlflowRunID)
}

// ParseKfpMLflowRuntimeConfig parses the KFP_MLFLOW_CONFIG environment variable into an MLflowRuntimeConfig struct.
// Returns an error if the variable is not set, malformed, or contains an unsupported auth type.
func ParseKfpMLflowRuntimeConfig() (*commonmlflow.MLflowRuntimeConfig, error) {
	var cfg commonmlflow.MLflowRuntimeConfig
	runtimeCfg := GetStringConfig(kfpMLflowConfig)
	if runtimeCfg == "" {
		return nil, fmt.Errorf("KFP_MLFLOW_CONFIG env var not set")
	}
	if err := json.Unmarshal([]byte(runtimeCfg), &cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal KFP_MLFLOW_CONFIG: %v", err)
	}
	if cfg.Workspace != "" {
		cfg.WorkspacesEnabled = true
	}
	var missingFields []string
	if cfg.Endpoint == "" {
		missingFields = append(missingFields, "Endpoint")
	}
	if cfg.ParentRunID == "" {
		missingFields = append(missingFields, "ParentRunID")
	}
	if cfg.ExperimentID == "" {
		missingFields = append(missingFields, "ExperimentID")
	}
	if cfg.AuthType == "" {
		missingFields = append(missingFields, "AuthType")
	}
	if cfg.Timeout == "" {
		missingFields = append(missingFields, "Timeout")
	}
	if len(missingFields) > 0 {
		return nil, fmt.Errorf("missing one or more of the following required fields in KFP_MLFLOW_CONFIG: %s", strings.Join(missingFields, ", "))
	}
	if !commonmlflow.IsSupportedAuthType(cfg.AuthType) {
		return nil, fmt.Errorf("unsupported auth type: %s", cfg.AuthType)
	}
	// The API server omits the CA bundle path: that file is on the API server,
	// not on the task pod. The compiler mounts the same bundle for the driver
	// and launcher at driverCABundlePath. Without it, the task MLflow client
	// rejects the in-cluster certificate and user env vars are skipped.
	caBundlePath := ""
	if cfg.TLS != nil {
		caBundlePath = cfg.TLS.CABundlePath
	}
	if caBundlePath == "" {
		caBundlePath = mountedDriverCABundle()
		if caBundlePath != "" {
			glog.Infof("Using mounted pipeline CA bundle for MLflow TLS: %s", caBundlePath)
		}
	}
	cfg.TLS = &commonplugins.TLSConfig{
		InsecureSkipVerify: cfg.InsecureSkipVerify,
		CABundlePath:       caBundlePath,
	}
	return &cfg, nil
}

// mountedDriverCABundle returns the compiler-mounted CA file when it exists.
func mountedDriverCABundle() string {
	if driverCABundlePath == "" {
		return ""
	}
	info, err := os.Stat(driverCABundlePath)
	if err != nil || info.IsDir() {
		return ""
	}
	return driverCABundlePath
}

// IsEnabled reports whether the env var for the MLflow runtime config is present,
// indicating the driver/launcher has opted in to MLflow integration.
func IsEnabled() bool {
	return viper.IsSet(commonmlflow.EnvMLflowConfig)
}

// BuildMLflowTaskRequestContext constructs a fully initialized RequestContext
// by delegating to the common BuildMLflowRequestContext with task-specific parameters.
func BuildMLflowTaskRequestContext(runtimeCfg commonmlflow.MLflowRuntimeConfig) (*commonmlflow.RequestContext, error) {
	credentials, err := commonmlflow.ResolveRuntimeMLflowCredentials(runtimeCfg.AuthType)
	if err != nil {
		return nil, err
	}
	pluginCfg := commonmlflow.MLflowPluginConfig{
		Endpoint: runtimeCfg.Endpoint,
		Timeout:  runtimeCfg.Timeout,
		TLS:      runtimeCfg.TLS,
	}
	return commonmlflow.BuildMLflowRequestContext(
		pluginCfg,
		credentials,
		runtimeCfg.Workspace,
		runtimeCfg.WorkspacesEnabled,
	)
}

// ExecutionStateToMLflowTerminalStatus converts a string representing an MLMD Execution_State to an MLflow
// terminal status.
func ExecutionStateToMLflowTerminalStatus(state string) string {
	switch state {
	case "COMPLETE", "CACHED":
		return "FINISHED"
	case "CANCELED":
		return "KILLED"
	default:
		return "FAILED"
	}
}
