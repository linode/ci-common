package standard

import (
	"sigs.k8s.io/controller-runtime/pkg/manager"

	"github.com/linode/ci-common/testing/k8s/fake"
	"github.com/linode/ci-common/testing/k8s/testenv"
)

var (
	// NewTestEnv creates a configurable test environment for a single test suite.
	NewTestEnv = testenv.New(nil, requireForManager)
	// WithEnvTest injects a RunOption. See testenv.WithEnvTest for usage.
	WithEnvTest = testenv.WithEnvTest[manager.Manager, any]
	// WithScopedManagers injects a RunOption. See testenv.WithScopedManagers for usage.
	WithScopedManagers = testenv.WithScopedManagers[manager.Manager, any]
	// WithScheme injects a RunOption. See testenv.WithScheme for usage.
	WithScheme = testenv.WithScheme[manager.Manager, any]
	// WithController injects a RunOption. See testenv.WithController for usage.
	WithController = testenv.WithController[manager.Manager, any]
	// WithWebhook injects a RunOption. See testenv.WithWebhook for usage.
	WithWebhook = testenv.WithWebhook[manager.Manager, any]
	// WithClusterScopedResources injects a RunOption. See testenv.WithClusterScopedResources for usage.
	WithClusterScopedResources = testenv.WithClusterScopedResources[manager.Manager, any]
	// ForSuite injects a RunOption. See testenv.ForSuite for usage.
	ForSuite = testenv.ForSuite[manager.Manager, any]
)

// If a fake.Manager is used, ensure it is started before proceeding with tests.
func requireForManager(mgr manager.Manager, _ []any) bool {
	fm, ok := mgr.(*fake.Manager)
	if !ok {
		return true
	}

	return fm.Started()
}
