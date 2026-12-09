# Agent Guide: Kubeflow Pipelines (KFP) Monorepo

## Purpose

- **Who this is for**: AI agents and developers working inside this repo.
- **What you get**: The minimum set of facts, files, and commands to navigate, modify, and run KFP locally.

### Document metadata

- Last updated: 2026-12-09
- Scope: KFP master branch (v2 engine), backend (Go), SDK (Python), frontend (React 19)

### Maintenance (agents and contributors)

- If you change commands, file paths, Make targets, environment variables, or workflows in this repo, update this guide in the relevant sections (Local development, Local testing, Local execution, Regenerate protobufs, Frontend development, CI/CD).
- When you add or change generated files, update the "🚫 NEVER EDIT DIRECTLY (Generated files)" section with sources and regeneration commands.
- When you change CI matrices (Kubernetes versions, pipeline stores, proxy/cache toggles, Argo versions) or add/remove workflows, update the CI/CD section.
- If you come across new common errors or fixes, extend "Common error patterns and quick fixes".
- Always bump the "Last updated" date above when you make substantive changes.

### Code reuse policy (agents and contributors)

- Always reuse existing functions, helpers, and utilities before writing new code. Search the codebase for existing implementations that accomplish the same goal.
- Do not duplicate logic that already exists elsewhere in the repo. If a function, method, or pattern is already implemented, import and call it rather than reimplementing it.
- When adding new functionality, check related packages and modules for shared code that can be leveraged.
- If existing code needs slight modifications to be reusable, prefer refactoring the existing code to be more general over duplicating it with changes.
- Use descriptive variable and function names. Avoid abbreviations or single-letter names — prefer full, meaningful names that clearly convey purpose (e.g., `executionID` over `execID`, `fingerPrint` over `fp`).

### Architectural boundary policy (agents and contributors)

- Keep `ResourceManager` lean. It should coordinate core run/job persistence and lifecycle flow, not accumulate feature-specific orchestration or engine-specific mutation logic.
- Respect compiler and `ExecutionSpec` boundaries. If a change affects how executions are generated or mutated, prefer adding explicit methods to the compiler / execution abstraction rather than reaching through and mutating Argo Workflow details directly.
- Keep shared layers execution-engine neutral. Do not downcast to `*util.Workflow` or encode Argo-specific behavior into common utilities when the behavior belongs behind an engine-neutral interface.
- Put reusable interfaces in neutral packages and keep boundaries natural. Avoid forcing code to translate between partial API types and model types just to satisfy an interface; prefer interfaces that accept the natural domain type for that layer.
- Preserve documented behavior in the abstraction itself. Do not simplify away field-wise override semantics, ownership boundaries, or other architectural contracts just because a local implementation can get by without them.

### Testing policy (agents and contributors)

- Every new non-trivial function, method, or exported API must have accompanying unit tests before merging. Trivial helpers and glue code may be excluded when testing adds no meaningful value.
- All existing tests must pass locally before pushing changes. Run the relevant test suites listed in the [Local testing](#local-testing) and [Quick reference](#quick-reference) sections (Go backend, Python SDK, `kfp-kubernetes`, and frontend).
- When modifying existing functions, verify that existing tests still pass and add new test cases if the behavior changes.
- Do not submit changes that break existing tests. If a test failure is pre-existing and unrelated to your changes, note it explicitly in the PR description.

### Commit policy (agents and contributors)

- Always sign off on commits with `git commit -s` (adds a `Signed-off-by:` trailer).
- Never include AI agents (e.g. Claude Code, Copilot, or similar tools) as co-authors on commits. The human author is responsible for the work.
- See `CONTRIBUTING.md` at the repo root for DCO sign-off requirements and general PR conventions.

## Baseline architecture

- Start with inspecting the architectural diagram found here `images/kfp-cluster-wide-architecture.drawio.xml` (rendered format can be found here: `images/kfp-cluster-wide-architecture.png`).

## End-to-end flow (SDK → API Server → Driver → Launcher → Executor → completion)

- **SDK**:
  - Compiles Python DSL to the pipeline spec (IR YAML). See `sdk/python/kfp/compiler/pipeline_spec_builder.py`.
  - The pipeline spec schema is defined via Protobufs under `api/`.
  - Can execute pipelines locally via Subprocess or Docker runner modes.
- **API Server**:
  - On run creation, compiles the pipeline spec to Argo Workflows `Workflow` objects.
  - Uploads and runs pipelines remotely on a Kubernetes cluster.
- **Driver**:
  - Resolves input parameters.
  - Computes the pod spec patch based on component resource requests/limits.
  - All other Kubernetes configuration originates from the platform spec implemented by `kubernetes_platform`.
- **Launcher**:
  - Not used by Subprocess/Docker runners.
  - Downloads input artifacts, uploads outputs, invokes the Python executor, handles executor results.
- **Python executor**:
  - Entrypoint: `sdk/python/kfp/dsl/executor_main.py`.
  - Never involved during the pipeline compilation stage.
  - During task runtime, `kfp` is installed with `--no-deps` and `_KFP_RUNTIME=true` disables most SDK imports.
  - API Server mode: the Go launcher (copied via `init` container) executes the executor inside the user container
    defined by the component `base_image` (there is a default).
  - Subprocess/Docker runners: the launcher is skipped; executor runs directly.

## Packages and naming

- All Python packages are installed under the `kfp` namespace.
- KFP Python packages:
  - **kfp**: Primary SDK (DSL, client, local execution).
  - **kfp-pipeline-spec**: Protobuf-defined API contract used by SDK and backend.
  - **kfp-kubernetes**: Kubernetes Python extension layer for `kfp` located at `kubernetes_platform/python` for
    Kubernetes-specific settings and platform spec.
- The `kfp-kubernetes` package imports generated Python code from `kfp-pipeline-spec` and renames imports via
  `kubernetes_platform/python/generate_proto.py` to resolve inconsistencies.

## Local development setup

- Go modules require Go 1.27.0 and select the Go 1.27.1 toolchain.
  CI installs this version through `.github/actions/setup-go`; Go builder images,
  including the backend test image, use matching pinned Go 1.27.1 images.
  Run `make check-go-version` to verify the modules, builders, and setup action.
- The API server accepts `--managedPipelinesDir=<directory>` to load
  `managed-pipelines.json` and its referenced pipeline specs alongside `--sampleconfig`.
  The default empty value skips managed pipelines.
- Additional upstream guides are available under `docs/agents/`.

- Always use a `.venv` virtual environment.

```bash
python3 -m venv .venv
source .venv/bin/activate
python -m pip install -U pip setuptools wheel

make -C api python-dev
make -C kubernetes_platform python-dev

pip install -e api/v2alpha1/python --config-settings editable_mode=strict
pip install -e sdk/python --config-settings editable_mode=strict
pip install -e kubernetes_platform/python --config-settings editable_mode=strict
```

### Required CLI tools

- Ginkgo CLI for running Go-based test suites.

Install locally into `./bin`:

```bash
make ginkgo
export PATH="$PWD/bin:$PATH"  # ensure the ginkgo binary is on PATH
```

Or install directly with `go install` into a project-local `./bin`:

```bash
GOBIN=$PWD/bin go install github.com/onsi/ginkgo/v2/ginkgo@latest
export PATH="$PWD/bin:$PATH"
```

## Local cluster deployment

KFP provides Make targets for setting up local Kind clusters for development and testing:

### Standalone mode deployment

For deploying the latest master branch in standalone mode (single-user, no authentication):

```bash
make -C backend kind-cluster-agnostic
```

This target:

- Creates a Kind cluster named `dev-pipelines-api`
- Deploys KFP in standalone mode using `manifests/kustomize/env/platform-agnostic`
- Sets up MySQL database and metadata services
- Switches kubectl context to the `kubeflow` namespace

### Development mode deployment

For local API server development with additional debugging capabilities:

```bash
make -C backend dev-kind-cluster
# Use PostgreSQL instead of MySQL:
make -C backend DATABASE=postgres dev-kind-cluster
```

This target:

- Creates a Kind cluster with webhook proxy support
- Installs cert-manager for certificate management
- Deploys KFP using `manifests/kustomize/env/dev-kind`
- Includes webhook proxy for advanced debugging scenarios

### Deployment modes

KFP supports two main deployment modes:

**Standalone Mode:**

- Single-user deployment without authentication
- Simpler setup, ideal for development and testing
- Uses manifests from `manifests/kustomize/env/platform-agnostic` or
  `manifests/kustomize/env/cert-manager/platform-agnostic-k8s-native`
- All users have full access to all pipelines and experiments

**Multi-user Mode:**

- Multi-tenant deployment with authentication and authorization
- Requires integration with identity providers (e.g., Dex, OIDC)
- Uses manifests from `manifests/kustomize/env/cert-manager/platform-agnostic-multi-user` or
  `manifests/kustomize/env/cert-manager/platform-agnostic-multi-user-k8s-native`
- Includes user isolation, namespace-based access control, and Istio integration
- Suitable for production environments with multiple users/teams

See `manifests/kustomize/README.md` for full installation options and environment-specific instructions.

## Local testing

- Python (SDK):

```bash
pip install -r sdk/python/requirements-dev.txt
pytest -v sdk/python/kfp
```

- Python (`kfp-kubernetes`):

```bash
pytest -v kubernetes_platform/python/test
```

- Go (backend) unit tests only, excluding integration/API/Compiler/E2E tests:

```bash
go test -v $(go list ./backend/... | \
  grep -v backend/test/v2/api | \
  grep -v backend/test/integration | \
  grep -v backend/test/v2/integration | \
  grep -v backend/test/initialization | \
  grep -v backend/test/v2/initialization | \
  grep -v backend/test/compiler | \
  grep -v backend/test/end2end)
```

Notes:

- API Server tests under `backend/test/v2/api` are integration tests run with Ginkgo; they require a running cluster and are not part of unit tests.
- Compiler tests live under `backend/test/compiler` and E2E tests under `backend/test/end2end`; both are Ginkgo-based and excluded from unit presubmits.
- See `test/README.md` for integration/E2E test infrastructure details (Kind clusters, GitHub Actions setup).

### Backend Ginkgo test suites

- Compiler tests:

```bash
# Run compiler tests
ginkgo -v ./backend/test/compiler

# Update compiled workflow goldens when intended
ginkgo -v ./backend/test/compiler -- -updateCompiledFiles=true

# Create missing goldens (default false):
ginkgo -v ./backend/test/compiler -- -createGoldenFiles=true
```

- v2 API integration tests (label-filterable):

```bash
# All API tests
ginkgo -v ./backend/test/v2/api

# Example: run only Smoke-labeled tests with ginkgo
ginkgo -v --label-filter="smoke" ./backend/test/v2/api

# Standard Tier1 API gate (excludes two-phase upgrade orchestration)
ginkgo -v --label-filter="Tier1 && !UpgradePreparation && !UpgradeVerification" ./backend/test/v2/api

ginkgo -v --label-filter="Tier2" ./backend/test/v2/api
ginkgo -v --label-filter="Tier3" ./backend/test/v2/api
```

- End-to-end tests:

```bash
ginkgo -v ./backend/test/end2end -- -namespace=kubeflow -isDebugMode=true
```

Without `--label-filter`, `gpu`-labeled E2E tests run as well (they request accelerators) and may pend or fail on CPU-only clusters; pass `--label-filter` to limit what runs (for example `smoke`, `Tier1`, or `gpu` on GPU-capable clusters).

**E2E label filters (product vs Kind):**

- Smoke: Kind CI uses `--label-filter='smoke && !disconnected'`; product Smoke lanes use `smoke` (air-gap duplicates use `disconnected`).
- Tier1: Product E2E uses bare `--label-filter=Tier1` (essential sweep + explicit Tier1 IRs + integration/Ray on OpenShift). Kind Tier1 uses `--label-filter='Tier1 && !integration'` (no Ray CRD on Kind). IRs that multi-user **`E2ECritical`** jobs still need carry **`E2ECritical`** plus **`smoke`** or **`Tier1`** on the same spec.

**API label filters (product):**

- Normal Tier1 API jobs must use `--label-filter='Tier1 && !UpgradePreparation && !UpgradeVerification'`. Dedicated upgrade jobs keep `UpgradePreparation` / `UpgradeVerification` only.

**Other E2E filters:**

- CPU-only or Kind Tier2 runs should use `--label-filter='Tier2 && !gpu && !dra-check'` so accelerator and DRA fixtures stay out of that gate; GPU-capable product lanes can keep `--label-filter=Tier2`, and the dedicated `dra-check` lane covers DRA. NVIDIA vs AMD fixtures: pass `-gpuVendor` flag to `nvidia` (default), `amd`, or `both` so only matching IRs run (`pytorch_nvidia_gpu_availability.yaml` / `pytorch_amd_gpu_availability.yaml`). Any value other than `amd`/`both`/`all` falls back to `nvidia`.

Test data is centralized under:

- `test_data/pipeline_files/valid/` (inputs) with a `valid/critical/` subset for smoke lanes
- `test_data/compiled-workflows/` (expected compiled Argo Workflows)
- `test_data/sdk_compiled_pipelines/valid/gpu/` (GPU pipeline IR + `.py` sources vendored from [ods-ci PyTorch GPU samples](https://github.com/red-hat-data-services/ods-ci/tree/master/ods_ci/tests/Resources/Files/pipeline-samples/v2/cache-disabled/gpu/pytorch); checked-in `pytorch_*.yaml` matches upstream `*_compiled.yaml` names expected by this repo’s compiler goldens)

## Local execution

- **Subprocess Runner** (no Docker required):

```python
from kfp import local
local.init(runner=local.SubprocessRunner())

# Run components directly
task = my_component(param="value")
print(task.output)
```

- **Docker Runner** (requires Docker):

```python
from kfp import local
local.init(runner=local.DockerRunner())

# Runs components in containers
task = my_component(param="value")
```

- **Pipeline execution**:

```python
# Pipelines can be executed like regular functions
run = my_pipeline(input_param="test")

# If the pipeline has a single output:
print(run.output)

# Or, for named outputs:
print(run.outputs['<output_name>'])
```

Note: Local execution outputs are stored in `./local_outputs` by default.

Notes:

- SubprocessRunner supports only Lightweight Python Components (executes the KFP Python executor directly).
- Use DockerRunner for Container Components or when task images require containerized execution.

## Regenerate protobufs after schema changes

- Pipeline spec Protobufs live under `api/` (see `api/README.md` for proto code generation details).
- Backend API generation tools and prerequisites are documented in `backend/api/README.md`.
- Run both Python and Go generations:

```bash
make -C api python && make -C api golang
```

- Note for Linux with SELinux: protoc-related steps may fail under enforcing mode.

  - Temporarily disable before generation: `sudo setenforce 0`
  - Re-enable after: `sudo setenforce 1`

- `api/v2alpha1/python/kfp/pipeline_spec/pipeline_spec_pb2.py` is NOT committed. Any workflow or script installing
  `kfp/api` from source must generate this file beforehand.

### 🚫 NEVER EDIT DIRECTLY (Generated files)

- Pinned MLMD upgrade capture and contract under `backend/src/apiserver/migration/mlmd/testdata/release_218/`
  - Sources: the paired KFP 2.18.0 and MLMD databases, run API responses, and Workflow snapshots from the fixture pipelines under `backend/src/apiserver/migration/mlmd/fixturetools/`
  - Capture and regenerate: follow `testdata/release_218/README.md` to run `capture_api.py`, `capture_fixture.sh`, and `build_migration_fixture.py`

- Compiled workflow goldens under `test_data/compiled-workflows/`
  - Sources: pipeline IR fixtures under `test_data/pipeline_files/valid/` and `test_data/sdk_compiled_pipelines/valid/`
  - Generate: `ginkgo -v ./backend/test/compiler -- -updateCompiledFiles=true`
  - The compiler suite maps each fixture's basename to a golden of the same basename; commit newly generated goldens alongside their source fixtures.

The following files are generated; edit their sources and regenerate:

- Backend API clients under `backend/api/{v1beta1,v2beta1}/go_client`, `go_http_client`, and `python_http_client`
  - Sources: `backend/api/{v1beta1,v2beta1}/*.proto`, Swagger specs, Python client templates, and root `VERSION`
  - The v2beta1 artifact service is defined by `backend/api/v2beta1/artifact.proto`; the obsolete `artifacts.proto` and its generated outputs were removed.
  - Generate Go/Swagger: `make -C backend/api generate API_VERSION=v2beta1` (or `v1beta1`)
  - Generate Python clients: `make -C backend/api generate-kfp-server-api-package API_VERSION=v2beta1` (or `v1beta1`)
  - Use `USE_PREBUILT_IMAGE=false` to match generated-file CI. After schema changes, include all regenerated tracked outputs, including Python model documentation and tests.
- Pipeline-spec Go protobufs under `api/v2alpha1/go/`
  - Sources: `api/v2alpha1/*.proto`
  - Generate: `make -C api golang`

- `api/v2alpha1/python/kfp/pipeline_spec/pipeline_spec_pb2.py`
  - Source: `api/v2alpha1/pipeline_spec.proto`
  - Generate: `make -C api python` (or `make -C api python-dev` for editable local dev)
- `kubernetes_platform/python/kfp/kubernetes/kubernetes_executor_config_pb2.py`
  - Source: `kubernetes_platform/proto/kubernetes_executor_config.proto`
  - Generate: `make -C kubernetes_platform python` (or `make -C kubernetes_platform python-dev`)
- `kubernetes_platform/go/kubernetesplatform/kubernetes_executor_config.pb.go`
  - Source: `kubernetes_platform/proto/kubernetes_executor_config.proto`
  - Generate: `make -C kubernetes_platform golang`
- Frontend OpenAPI clients under `frontend/src/apis`, `frontend/src/apisv2beta1`, `frontend/server/src/generated/apis`, and `frontend/server/src/generated/apisv2beta1`, with shared runtime/model support under `frontend/src/generated/openapi` and `frontend/server/src/generated/openapi`
  - Sources: Swagger specs under `backend/api/**/swagger/*.json`
  - Generate: `cd frontend && npm run apis` / `npm run apis:v2beta1` / `npm run apis:all` (uses pinned Docker image `openapitools/openapi-generator-cli:v7.19.0`)
- Frontend MLMD proto outputs under `frontend/src/third_party/mlmd/generated`
  - Sources: `third_party/ml-metadata/*.proto`
  - Generate: `cd frontend && npm run build:protos`

## Key paths and files

- Architecture diagram: `images/kfp-cluster-wide-architecture.png`
- SDK compiler: `sdk/python/kfp/compiler/pipeline_spec_builder.py`
- DSL core: `sdk/python/kfp/dsl/` (e.g., `component_factory.py`, `pipeline_task.py`, `pipeline_context.py`)
- Executor entrypoint: `sdk/python/kfp/dsl/executor_main.py`
- Platform integration (Python): `kubernetes_platform/python/kfp/`
- Platform spec proto: `kubernetes_platform/proto/` (see `kubernetes_platform/README.md` for proto generation and library setup)
- API definitions (Protobufs): `api/`
- Backend (API server, driver, launcher, etc.): `backend/` (see `backend/README.md` for build, test, and local development setup)
- Backend test suites: `backend/test/compiler`, `backend/test/v2/api`, `backend/test/end2end`
- Frontend: `frontend/` (React TypeScript, see `frontend/README.md` for quick start and `frontend/CONTRIBUTING.md` for detailed guidelines)
- Manifests (Kustomize bases/overlays for deployments): `manifests/`
- CI manifests and overlays used by workflows: `.github/resources/manifests/{kubernetes-native,multiuser,standalone}`
- Test data (inputs/goldens): `test_data/pipeline_files/valid/`, `test_data/compiled-workflows/`

## Documentation

- SDK reference docs are auto-generated with Sphinx using autodoc from Python docstrings. Keep SDK docstrings
  user-facing and accurate, as they appear in published documentation.

## Frontend development

The KFP frontend is a React TypeScript application that provides the web UI for Kubeflow Pipelines.

### Prerequisites

- Node.js version specified in `frontend/.nvmrc`
- Docker (required for frontend API client generation via OpenAPI Generator container)
- Use [nvm](https://github.com/nvm-sh/nvm) or [fnm](https://github.com/Schniz/fnm) for Node version management:

  ```bash
  # With fnm (faster)
  fnm install "$(cat frontend/.nvmrc)" && fnm use "$(cat frontend/.nvmrc)"
  # With nvm
  nvm install "$(cat frontend/.nvmrc)" && nvm use "$(cat frontend/.nvmrc)"
  ```

### Setup and installation

```bash
cd frontend
npm ci  # Install exact dependencies from package-lock.json
```

### Development workflows

#### Local development with mock API

Quick start for UI development without backend dependencies:

```bash
npm run mock:api    # Start mock backend server on port 3001
npm start           # Start Vite dev server on port 3000 (hot reload)
```

#### Local development with real cluster

For full integration testing against a real KFP deployment:

1. **Single-user mode**:

   ```bash
   # Deploy KFP standalone (see Local cluster deployment section)
   make -C backend kind-cluster-agnostic

   # Scale down cluster UI
   kubectl -n kubeflow scale --replicas=0 deployment/ml-pipeline-ui

   # Start local development
   npm run start:proxy-and-server  # Proxy to cluster + hot reload
   ```

2. **Multi-user mode**:

   ```bash
   export VITE_NAMESPACE=kubeflow-user-example-com
   npm run build
   # Install mod-header Chrome extension for auth headers
   npm run start:proxy-and-server
   ```

### Key technologies and architecture

- **React 19** with TypeScript
- **MUI v5** with Emotion for components and theming
- **React Router v5** for navigation
- **TanStack Query v5** for data fetching and caching
- **Dagre** for graph layout visualization
- **D3** for data visualization
- **Vitest + Testing Library v16** for UI testing
- **Vitest** for frontend server tests
- **Prettier + ESLint** for code formatting/linting
- **Storybook 10** for component development
- **Tailwind CSS** for utility-first styling

Development (`npm start`) and Vitest UI renders run under React Strict Mode.
Production builds keep Strict Mode disabled.

### React effect discipline

When writing or reviewing React code in `frontend/src`:

- Treat every `useEffect` as an escape hatch for external synchronization.
  Valid cases include browser APIs, timers, subscriptions, storage, imperative DOM APIs,
  or coordinating with async systems that exist outside React render.
- Do not use `useEffect` for derived UI state.
  If state can be computed from props, query results, or existing state, derive it during render
  or with a memoized pure helper.
- Do not put user-action behavior in an effect.
  Navigation, snackbars, dialog open/close behavior, and mutation success/failure handling should
  live in event handlers or mutation callbacks.
- Avoid effect chains where one effect sets state that triggers another.
  If a page needs several coupled state transitions, prefer a reducer or a single explicit update path.
- Preserve user-controlled state across refreshes and refetches.
  Query refreshes must not silently reset selected runs, selected artifacts, typed names, or toggles
  unless that reset is an explicit product requirement.
- Treat `eslint-disable react-hooks/exhaustive-deps` as a code smell.
  Only keep it when the invariant is documented in code and covered by a targeted test.
- During reviews, classify each new or changed effect as one of:
  `external sync`, `derived state`, `event-driven`, `state reset`, or `effect chain`.
  Anything except `external sync` requires explicit justification in the diff or review notes.

### Essential commands (frontend)

- `npm start` - Start Vite dev server with hot reload (port 3000)
- `npm run start:proxy-and-server` - Full development with cluster proxy
- `npm run mock:api` - Start mock backend API server (port 3001)
- `npm run build` - Production build
- `npm run test` - Run Vitest UI tests (same as `test:ui`, with `LC_ALL` set)
- `npm run test:ui` - Run Vitest UI tests
- `npm run test:ui:coverage` - Run Vitest UI tests with coverage
- `npm run test:ui:coverage:loop` - Run Vitest UI coverage with a capped worker count (stability loop)
- `npm run test -u` - Update Vitest snapshots
- `npm run lint` - Run ESLint
- `npm run typecheck` - Run TypeScript typecheck (`tsc --noEmit`)
- `npm run typecheck:mock-backend` - Typecheck mock-backend against generated API types
- `npm run check:react-peers` - Enforce lockfile React peer compatibility for current target (React 19)
- `npm run check:react-peers:18` - Preview lockfile React peer compatibility against React 18
- `npm run format` - Format code with Prettier
- `npm run format:check` - Fast pre-push check for frontend formatting; for a small TS/TSX diff, `npx prettier --check <changed files>` is the quickest equivalent
- `npm run storybook` - Start Storybook on port 6006

### Code generation

The frontend includes several generated code components:

- **API clients**: Generated from backend Swagger specs

  ```bash
  npm run apis:all    # Generate all frontend + server API clients
  npm run apis        # Generate v1 API clients
  npm run apis:v2beta1 # Generate v2beta1 API clients
  ```

  Note: These commands use Docker image `openapitools/openapi-generator-cli:v7.19.0`.
  Generated API-surface clients are emitted under `src/apis*` and `server/src/generated/apis*`, while shared OpenAPI runtime/model files are deduplicated into `src/generated/openapi` and `server/src/generated/openapi`.
  Ensure Docker is running.

- **Protocol Buffers**: Generated from proto definitions

  ```bash
  npm run build:protos              # MLMD protos
  npm run build:pipeline-spec       # Pipeline spec protos
  npm run build:platform-spec:kubernetes-platform # K8s platform spec
  ```

### Testing

- **UI tests**: `npm run test:ui` or `npm test` (Vitest + Testing Library)
- **Server tests**: `npm run test:server:coverage` (Vitest)
- **Coverage**: `npm run test:ui:coverage` (Vitest) + `npm run test:coverage` (Vitest UI + Vitest server)
- **Stability loop**: `npm run test:ui:coverage:loop` (Vitest coverage with capped workers)
- **CI pipeline**: `npm run test:ci` (format check + lint + typecheck + lockfile React peer check + Vitest UI coverage + Vitest server coverage)
- **Snapshot tests**: Auto-update with `npm test -u` or `npm run test:ui -- -u` (Vitest)
- **Frontend integration tests**: See `test/frontend-integration-test/README.md` for the containerized local flow. Supported debug env vars include `DEBUG=1`, `HEADLESS=false`, and `WDIO_SPECS=./tensorboard-example.spec.js`; headful runs expose Selenium's noVNC desktop on port `7900`.

### Effect-focused frontend verification

When changing an effect-heavy frontend component, add or run the smallest relevant regression test:

- mutation success runs exactly once even if related async work resolves later
- refresh/refetch does not overwrite user selection or form edits unless intended
- error banners and dialogs clear after a successful retry or recovery path
- mount-time logic does not emit parent callbacks unless the component contract explicitly requires it

## CI/CD (GitHub Actions)

- Workflows: `.github/workflows/` (build, test, lint, release)
- Composite actions: `.github/actions/` (e.g., `kfp-k8s`, `create-cluster`, `deploy`, `test-and-report`)
- Ubuntu CI jobs use `ubuntu-24.04` explicitly to keep Python 3.9 support and stabilize the Docker/kernel environment across build and Kind test lanes.
- Typical checks: Go unit tests (backend), Python SDK tests, frontend tests/lint, image builds.
- Frontend workflow (`frontend.yml`) verifies generated API clients are up to date by running `npm run apis:all` and failing on diff.

### Test matrices and variants (Kubernetes, stores, proxy, cache)

- Kubernetes versions: CI runs a matrix across a low and high supported version, commonly `v1.33.12` and `v1.36.1`.
  - Examples: `e2e-test.yml`, `sdk-execution.yml`, `upgrade-test.yml`, `kfp-kubernetes-execution-tests.yml`, `kfp-webhooks.yml`, `api-server-tests.yml`, `compiler-tests.yml`, `legacy-v2-api-integration-tests.yml`, `integration-tests-v1.yml`, and frontend integration in `e2e-test-frontend.yml`.
- Pipeline store variants (v2 engine): tests run with `database` and `kubernetes` stores, and a dedicated job compiles pipelines to Kubernetes-native manifests.
  - Example: `e2e-test.yml` job "API integration tests v2 - K8s with ${pipeline_store}" and "compile pipelines with Kubernetes".
- Argo Workflows version matrix for compatibility (where relevant): `e2e-test.yml` exercises `v3.7.18` and `v4.1.2` across the standard cache/test-label matrix, while `api-server-tests.yml` covers standalone and Kubernetes-native Argo compatibility across the standard matrices (with standalone low-Kubernetes spot lanes per supported Argo version).
- Proxy / cache toggles: dedicated jobs run with HTTP proxy enabled and with execution cache disabled to validate those modes.
- Dynamic Resource Allocation (DRA): `e2e-test.yml` has a `dra-check` Kind lane on Kubernetes `v1.34.3`. It installs the DRA example driver and validates static, JSON, and passthrough pod resource claims.
- The MLflow E2E job remains disabled while its CI setup is repaired.
- PostgreSQL CI uses `db_type: pgx` and direct manifest deployment. The ODH deploy wrapper forwards this setting and exports `postgres` as the database service name. PostgreSQL lanes currently exclude unsupported cache-disabled, proxy, and TLS combinations.
- Automatic E2E runs split critical tests into `E2ECriticalShardA` and `E2ECriticalShardB`; manual dispatch retains the unsharded labels. A separate `gpu-scheduling-check` lane uses the Fake GPU Operator.
- ODH image-output consumers retain their `needs: build` dependency, operator deployment metadata, and TLS coverage.
- Artifacts: failing logs and test outputs are uploaded as workflow artifacts for debugging.

### CI cluster setup and helpers

- Kind-based clusters are provisioned via the `kfp-cluster` composite action, parameterized by `k8s_version`, `pipeline_store`, `proxy`, `cache_enabled`, and optional `argo_version`.
- The `create-cluster` and `deploy` actions are used by newer suites; `kfp-k8s` installs SDK components from source inside jobs that execute Python-based tests.
- Direct multi-user deployment waits for the `profiles-deployment` rollout before applying KFP manifests, with a 180-second timeout.
- `upgrade-test.yml` deploys the initial stable release in legacy mode and asserts that `default-aipipelines` is absent. It then enables the opt-in `enable_modular_architecture` deploy input only for the target deployment. That target handoff applies DSPO's modular AIPipelines fixture, enables `DSPO_ENABLEAIPIPELINESMODULECONTROLLER`, and waits for `default-aipipelines` to report `Ready` and `ProvisioningSucceeded`. The deploy action exports the fixture's platform version, and `UpgradeVerification` compares it to the module status.
- The `deploy` action deploys optional Squid support, downloads and loads CI-built images, and preloads runtime base images used by test pods and init containers. Squid has a TCP readiness probe on port `3128` and a 120-second deployment availability wait; deployment failures print proxy pod diagnostics with a 10-second timeout per kubectl request.
- Kind operator deployments always install cert-manager before provisioning the API server and metadata Envoy proxy certificates, including database-backed lanes with `podToPodTLS=false`: DSPO declares their Secret volumes regardless of that flag. Skipping cert-manager produces `no matches for kind "ClusterIssuer"`; missing `ds-pipelines-proxy-tls-*` or `ds-pipelines-envoy-proxy-tls-*` Secrets cause `FailedMount` and deployment timeouts. Database and internal gRPC certificates and database TLS configuration remain conditional on pod-to-pod TLS.
- The deploy action provisions a Python 3.12 virtual environment for direct deployment pod readiness. The pinned MLMD upgrade lanes ensure GCC is available after cluster setup and before the API-server rehearsal build.
- The pinned MLMD upgrade jobs in `upgrade-test.yml` exercise both CLI-first and startup-only cutover from the KFP 2.18.0 release. Manual dispatch runs the fixture lanes and can compare a clean run with interruption and resume. The jobs use the regular API image and migration CLI build.
- Clean, unscaled pinned upgrade lanes exercise the Istio maintenance response across the shutdown and restart. Manual runs can set `mlmd_foreground_write_budget` to qualify write latency during lock contention. The API server image includes the release CLI at `/bin/mlmd-migrate`. Backend presubmit runs MariaDB 10.11 migration tests on default and small-page layouts. It also tests released-schema migration, interrupted task swap recovery, writer fencing, and API startup on MariaDB 10.5.29 using `KFP_MLMD_MARIADB_105_TEST_DSN`.
- Deployment-helper unit tests: `.venv/bin/python -m unittest discover -s .github/actions/deploy -p 'test_*.py'`. Require `kubectl` on `PATH` for local Kustomize rendering tests; no cluster is needed.
- The test-image runner requires `util-linux` for a separate suite process group. Parent-only TERM/INT during the suite or normal cleanup publishes the interruption report before bounded process-group shutdown and asynchronous namespace deletion; allow at least 15 seconds of container termination grace. See `backend/test/images/README.md` for shutdown bounds.
- Operator deployment failures print DSPA conditions, issuer/certificate/request status, Secret names and types, namespace events, and the last 100 cert-manager/controller webhook log lines. Diagnostic commands have bounded timeouts and do not replace the original deployment error or print Secret data.
- Test-failure log collection includes namespace-wide events (including events for workflow pods deleted by test cleanup) and Service/EndpointSlice addresses to help diagnose pending tasks and DNS failures.
- API tests default to four parallel Ginkgo processes to reduce contention with the Kind control plane and pipeline pods on hosted runners. The standalone workflow-dispatch input can override this count. The E2E proxy lane sets `base_image: python:3.11` to reuse the image preloaded by deploy and avoid an ECR pull during the test.
- CI Docker-sensitive paths use shell retry wrappers with sleeps for image builds, Buildx bootstrap, and runtime base-image pulls; Kind node image bootstrap also falls back to `gcr.io/k8s-staging-kind/node` when Docker Hub flakes.
- Runtime base images are pulled directly inside the Kind node with `ctr --namespace=k8s.io images pull` to avoid incomplete multi-platform Docker exports. Use fully qualified references such as `docker.io/library/python:3.11`; `ctr` does not expand Docker short names and fails on `python:3.11` with `invalid port ":3.11" after host`.
- The `test-and-report` action port-forwards MLMD on port `8080` only when `ARGO_COMPATIBILITY_TESTS=true`, allowing the canonical Argo compatibility API job to validate execution/artifact metadata without adding another test lane.
- Proxy test failures collect both the KFP namespace and `squid` namespace logs/events to diagnose proxy-service readiness separately from pipeline failures.
- API test failures also collect `kube-system` pod logs/events to diagnose cluster DNS and networking failures such as MariaDB service-name lookup timeouts.
- The CI proxy runs Squid in the `squid` namespace on port `3128`. Its pod uses `fsGroup: 23` so Fedora's Squid worker can write to the mounted log/cache directories. Root-owned `emptyDir` logs cause Squid to briefly listen, then exit with permission-denied and broken-pipe errors; deployment availability requires five seconds of readiness to catch this startup failure.
- Squid's config caps `max_filedescriptors` at `1024`. Inheriting a large runtime `nofile` limit can exhaust memory during startup, producing `OOMKilled`/exit `137` immediately after `Current Directory is /`.
- The `protobuf` composite action prepares `protoc` and related dependencies when compiling Python protobufs.
- The `create-cluster` action caches Kind node images by Kubernetes version to reduce Docker Hub pulls.
- Python workflows use `actions/cache@v5` for pip cache to reduce repeated dependency installs.

### Code style and formatting

- **Prettier** config in `.prettierrc.yaml`:
  - Single quotes, trailing commas, 100 char line width
  - Format: `npm run format`
  - Check: `npm run format:check`
- **ESLint** extends `react-app` with custom rules in `.eslintrc.yaml`
- **Auto-format on save**: Configure your IDE with the Prettier extension

Notes:

- Legacy `kfp-samples.yml`, `periodic.yml`, `gcpc-modules-tests.yml`, `sdk-component-yaml.yml`, and `trivy.yml` workflows were removed. The downstream `docs-freshness.yml` deletion is retained.

### Workflow path verification

To verify all GitHub workflow path references are valid:

1. **Iterate through all workflow files** in `.github/workflows/` (both `.yml` and `.yaml` files)
2. **Parse each YAML file** and extract path references from:
   - `working-directory` fields
   - `dockerfile` and `context` fields in Docker build steps
   - `script` or command paths (look for `./` prefixes)
   - Any string values that appear to be file/directory paths
   - Action references (e.g., `./.github/actions/...`)
3. **Clean extracted paths** by removing `./` prefixes and variable expansions
4. **Verify each extracted path exists** in the project filesystem
5. **Report missing paths** and which workflows reference them

This verification ensures workflow integrity and prevents CI failures due to missing files or incorrect path references.

### Feature flags

KFP frontend supports feature flags for development:

- Configure in `src/features.ts`
- Access via `http://localhost:3000/#/frontend_features`
- Manage locally: `localStorage.setItem('flags', "")`

### Common development tasks

- **Add new API**: Update swagger specs, run `npm run apis:all`
- **Update proto definitions**: Modify protos, run respective build commands
- **Add new component**: Create in `atoms/` or `components/`, add tests and stories
- **Debug server**: Use `npm run start:proxy-and-server-inspect`
- **Bundle analysis**: `npm run analyze-bundle`

### Troubleshooting

- **Port conflicts**: Frontend uses 3000 (React), 3001 (Node server), 3002 (API proxy)
- **Node version issues**: Ensure you're using the version in `.nvmrc`
- **API generation failures**: Ensure Docker is running and `docker` CLI is available in PATH
- **Proto generation**: Requires `protoc` and `protoc-gen-grpc-web` in PATH
- **Mock backend**: Limited API support; use real cluster for full testing

## Lint and formatting checks

- Go lint (CI uses `golangci-lint`):

```bash
golangci-lint run
```

- Python SDK import/order and unused import cleanups:

```bash
pip install -r sdk/python/requirements-dev.txt
pycln --check sdk/python
isort --check --profile google sdk/python
```

- Python SDK formatting (YAPF + string fixer):

```bash
pip install yapf pre_commit_hooks
python3 -m pre_commit_hooks.string_fixer $(find sdk/python/kfp/**/*.py -type f)
yapf --recursive --diff sdk/python/
```

- Python SDK docstring formatting:

```bash
pip install docformatter
docformatter --check --recursive sdk/python/ --exclude "compiler_test.py"
```

## Common agent workflows

- **Modify pipeline spec schema**:
  1. Edit Protobufs under `api/`
  2. Regenerate: `make -C api python && make -C api golang`
  3. Update SDK/backend usages as needed
- **Adjust Kubernetes behavior for tasks**:
  - Resource requests/limits: set on component specs; the Driver converts these into pod spec patches.
  - All other Kubernetes config: handled via `kubernetes_platform` platform spec.

## Quick reference

### Essential commands

- Compile pipeline: `kfp dsl compile --py pipeline.py --output pipeline.yaml`
- Generate protos: `make -C api python && make -C api golang`
- Deploy local cluster (standalone): `make -C backend kind-cluster-agnostic`
- Deploy local cluster (development) and run the API server in the IDE: `make -C backend dev-kind-cluster`
- Run SDK tests: `pytest -v sdk/python/kfp`
- Run backend unit tests: `go test -v $(go list ./backend/... | grep -v backend/test/)`
- Run compiler tests: `ginkgo -v ./backend/test/compiler`
- Run API tests: `ginkgo -v --label-filter="smoke" ./backend/test/v2/api`
- Run E2E tests: `ginkgo -v ./backend/test/end2end -- -namespace=kubeflow` (CPU-only: add `--label-filter`, e.g. `smoke` or `Tier1`, to avoid `gpu` tests)
- Check formatting:
  `yapf --recursive --diff sdk/python/ && pycln --check sdk/python && isort --check --profile google sdk/python`
- Frontend dev server: `cd frontend && npm start`
- Frontend with cluster: `cd frontend && npm run start:proxy-and-server`
- Frontend tests: `cd frontend && npm run test:ui` (Vitest) or `npm test` (same as `test:ui`)
- Frontend React peer gate: `cd frontend && npm run check:react-peers` (or `check:react-peers:18`)
- Frontend formatting: `cd frontend && npm run format`
- Generate frontend APIs: `cd frontend && npm run apis:all`

### Key environment variables

- `_KFP_RUNTIME=true`: Disables SDK imports during task execution
- `VITE_NAMESPACE=...`: Sets the target namespace for the frontend in multi-user mode
- `LOCAL_API_SERVER=true`: Enables local API server testing mode when running integration tests on a Kind cluster

## Troubleshooting and pitfalls

- `_KFP_RUNTIME=true` during executor runtime disables much of the SDK; avoid importing SDK-only modules from task code.
- `kfp` is installed into task containers with `--no-deps`; ensure runtime dependencies are present in `base_image`.
- SELinux enforcing can break proto generation; toggle with `setenforce` as noted above.
- Do not assume `pipeline_spec_pb2.py` exists in the repo; it must be generated.
- Frontend API generation requires Docker (`openapitools/openapi-generator-cli:v7.19.0`).
- Frontend proto generation requires `protoc` and `protoc-gen-grpc-web` binaries.
- Node version must match `.nvmrc`; use nvm/fnm to manage versions.
- Frontend port conflicts: 3000 (Vite), 3001 (Node server), 3002 (API proxy), 6006 (Storybook).

### Common error patterns and quick fixes

- Direct multi-user setup fails with `no matching resources found` immediately after creating `profiles-deployment`: wait for the Deployment rollout, since a pod-label wait can run before the controller creates its pods.
- Protobuf generation fails with "protoc: command not found": use the Make targets that run this in a container.
- Protobuf generation fails under SELinux enforcing: temporarily disable with `sudo setenforce 0`; re-enable after.
- API client generation fails with Docker errors (for example permission denied to Docker socket): ensure Docker is running and your user can access the Docker daemon.
- Frontend fails to start due to Node version mismatch: `nvm use $(cat frontend/.nvmrc)` or `fnm use`.
- Frontend lockfile checks fail after a dependency update: from `frontend/`, install the pinned
  npm with `npm install --global "$(node -p 'require("./package.json").packageManager')"`,
  regenerate `package-lock.json`, and commit the result.
- CI image-build jobs fail while pulling `moby/buildkit`, `kindest/node`, `python:3.11`, or `alpine:3.23`: treat these as registry flakes first; current CI retries those pulls/builds automatically, and Kind node bootstrap falls back to `gcr.io/k8s-staging-kind/node`.
- Runtime component imports SDK-only modules: `_KFP_RUNTIME=true` disables many SDK imports; avoid importing SDK-only modules in task code.
