# TestEnv

A configurable test environment for testing Kubernetes controllers built with [controller-runtime](https://github.com/kubernetes-sigs/controller-runtime).

## Overview

The `testenv` package provides a flexible framework for running integration tests for Kubernetes controllers. It supports two modes of operation:

1. **FakeManager** (default): Fast in-memory testing with controller-runtime's fake client (1,386x faster than envtest)
2. **EnvTest**: Base Kubernetes environment with real kube-apiserver and etcd for comprehensive testing

## Features

- 🚀 **Generic Type Safety**: Type-safe manager wrapper support via Go generics
- 🔄 **Two Testing Modes**: Choose between fast fake client or full envtest
- 🎯 **Flexible Manager Lifecycle**: Shared or scoped managers per test
- 🔌 **Extension System**: Pass custom dependencies to manager setup
- ⚙️ **Configurable Options**: Controllers, webhooks, schemes, and CRD paths
- 🧹 **Automatic Cleanup**: Handles setup/teardown with signal handling
- 📊 **Performance Optimized**: ~2.3ms per test with FakeManager

## Requirements

- Go 1.21+ (for generics)
- controller-runtime v0.14+

## Getting Started

Package `k8s/testenv/standard` is provided as an entrypoint for use in test suites. It 

```go
package mycontroller

import . "github.com/linode/ci-common/testing/k8s/testenv/standard"

var te = NewTestEnv(
	WithController((&MyController{})),
	// Other options...
)

func TestMain(m *testing.M) {
	// TestEnv.Run should be called last in TestMain
	// since it handles cleanup around running tests.
	te.Run(m)
}

func TestMyController(t *testing.T) {
	mgr, err := te.Manager()
	if err != nil {
		t.Fatal(err)
	}

	client := mgr.GetClient()
	// Create objects your controller reconciles and
	// make eventually consistent assertions on your objects.
}
```

## API Reference

### Core Types

#### `TestEnv[M manager.Runnable]`

The main interface for the test environment.

**Methods:**
- `Run(testingM)` - Sets up, runs tests, and tears down the environment
- `Manager() (M, error)` - Returns the shared manager (disabled with scoped managers)
- `NewManagerWith(*testing.T, ...ctrlOrWebhook[M]) (M, error)` - Creates a new scoped manager

#### `New[M manager.Runnable, E any](SetupManager[M, E], ...RequireForManager[M, E]) func(...RunOption[M, E]) TestEnv[M]`

Creates a test environment factory.

**Type Parameters:**
- `M`: Manager type that implements `manager.Runnable`
- `E`: Extension type for passing custom dependencies

**Parameters:**
- `SetupManager: func(manager.Manager, []E) (M, error)`: Optional function to wrap/configure the base manager
- `RequireForManager: func(M, []E) bool`: Optional function to verify manager readiness before tests

**Returns:** A factory function that accepts `RunOption`s and returns a configured `TestEnv`

### Configuration Options

#### `WithEnvTest[M, E](enabled bool)`
Enables or disables Envtest. Default: `false` (use FakeManager).

When using EnvTest, binary assets can be discovered using the standard [Kubebuilder environment variables](https://book.kubebuilder.io/reference/envtest.html#environment-variables). Otherwise, you can set `TESTENV_BINARY_ASSETS_PATH` to a relative path from git root to a directory containing `kube-apiserver`, `etcd`, and `kubectl` binaries. If the binaries do not exist, they will be downloaded.

Additional configuration options are available via environment variables:
* `ENVTEST_CRD_INSTALL_PATHS` expects comma-separated relative paths to CRD manifests to apply for installing CRDs
* `ENVTEST_WEBHOOK_INSTALL_PATHS` expects comma-separated relative paths to webhook manifests to apply for installing webhooks

#### `WithScopedManagers[M, E](enabled bool)`
Enables scoped managers where each test gets its own manager via `NewManagerWith`.

#### `WithScheme[M, E](func(*runtime.Scheme) error)`
Adds custom types to the runtime scheme.

```go
testenv.WithScheme[manager.Manager, any](myapiv1.AddToScheme)
```

#### `WithController[M, E](setup ctrlOrWebhook[M])`
Registers a controller with the manager.

#### `WithWebhook[M, E](setup ctrlOrWebhook[M])`
Registers a webhook with the manager (requires EnvTest).

You must set `TESTENV_WEBHOOK_INSTALL_PATHS` to comma-separated relative paths from git root to webhook manifests to apply.

#### `ForSuite[M, E](func(M) error)`
Runs once after the manager starts to set up shared test resources.

```go
ForSuite[manager.Manager, any](func(mgr manager.Manager) error {
	// Create shared test resources
	return mgr.GetClient().Create(ctx, &myNamespace)
})
```

#### `WithExtension[M, E](extension E)`
Adds custom dependencies accessible in `SetupManager` and `RequireForManager`.

#### `WithLogs[M, E](enabled bool)`
Enables or disables logging output. Default: `true`.

### Advanced Usage

#### Custom Manager Wrapper

```go
type MyManager struct {
	manager.Manager
	CustomField string
}

func setupMyManager(baseMgr manager.Manager, exts []string) (*MyManager, error) {
	return &MyManager{
		Manager:     baseMgr,
		CustomField: exts[0],
	}, nil
}

func TestMain(m *testing.M) {
	testEnv = testenv.New(setupMyManager)(
		testenv.WithExtension[*MyManager]("custom-value"),
	)
	testEnv.Run(m)
}
```

#### Manager Readiness Requirements

```go
func requireCacheSynced(mgr manager.Manager, _ []any) bool {
	return mgr.GetCache().WaitForCacheSync(context.Background())
}

func TestMain(m *testing.M) {
	testEnv = testenv.New[manager.Manager, any](nil, requireCacheSynced)()
	testEnv.Run(m)
}
```

## Performance

Performance benchmarks comparing FakeManager vs EnvTest:

| Metric | FakeManager | EnvTest | Ratio |
|--------|-------------|---------|-------|
| **Time per test** | 2.3 ms | 3.1 s | **1,386x faster** |
| **CPU usage** | 3.3 ms | 58.7 ms | - |
| **Context switches** | 9 | 1,873 | - |
| **Variance** | ±1% | ±14% | - |

**Key Takeaways:**
- Use **FakeManager** for fast unit/integration tests (default)
- Use **EnvTest** when you need full API semantics or webhooks
- See [benchmark.md](benchmark.md) for detailed performance analysis

## Best Practices

1. **Start with FakeManager**: Use the default fake client for most tests. Only enable envtest when needed.

2. **Use Scoped Managers for Isolation**: When tests have conflicting state, enable scoped managers:
   ```go
   WithScopedManagers[manager.Manager, any](true)
   ```

3. **Share Setup with ForSuite**: For expensive setup operations, use `ForSuite` instead of repeating in each test.

4. **Handle Webhooks Carefully**: Webhooks require envtest and add significant overhead.

5. **Leverage Extensions**: Pass dependencies like database connections or mock services via extensions:
   ```go
   testenv.WithExtension[manager.Manager](mockDB)
   ```

## Examples

See the test files for complete examples:
- [testenv_test.go](testenv_test.go) - Comprehensive test examples
- [benchmark_test.go](benchmark_test.go) - Performance benchmarks
