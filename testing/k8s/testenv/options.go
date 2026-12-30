package testenv

import (
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"
)

// RunOption is an option for configuring a test environment.
type RunOption[M manager.Runnable, E any] func(*RunOptions[M, E])

// RunOptions are stored options for configuring a test environment.
type RunOptions[M manager.Runnable, E any] struct {
	useEnvTest             bool
	scopedManagers         bool
	scheme                 []func(*runtime.Scheme) error
	controllers            []CtrlOrWebhook[M]
	webhooks               []CtrlOrWebhook[M]
	clusterScopedResources []client.Object
	suite                  []func(M) error
	extensions             []E
	silenceLogs            bool
}

// WithLogs enables or disables logging output from the test environment.
// By default, logging is enabled.
func WithLogs[M manager.Runnable, E any](enabled bool) RunOption[M, E] {
	return func(r *RunOptions[M, E]) {
		r.silenceLogs = !enabled
	}
}

// WithEnvTest enables or disables envtest for the test environment.
// By default, envtest is disabled in favor of the fake manager.
func WithEnvTest[M manager.Runnable, E any](enabled bool) RunOption[M, E] {
	return func(r *RunOptions[M, E]) {
		r.useEnvTest = enabled
	}
}

// WithScopedManagers enables or disables scoped managers.
// When enabled, each test will get its own manager instance via NewManager.
// When disabled, a single manager instance is shared across all tests and is accessible via Manager.
func WithScopedManagers[M manager.Runnable, E any](enabled bool) RunOption[M, E] {
	return func(r *RunOptions[M, E]) {
		r.scopedManagers = enabled
	}
}

// WithScheme adds clientset kinds to the runtime scheme.
func WithScheme[M manager.Runnable, E any](f func(*runtime.Scheme) error) RunOption[M, E] {
	return func(r *RunOptions[M, E]) {
		r.scheme = append(r.scheme, f)
	}
}

func (r *RunOptions[M, E]) withScheme(s *runtime.Scheme) error {
	for _, f := range r.scheme {
		if err := f(s); err != nil {
			return err
		}
	}
	return nil
}

// WithController runs after the Manager is instantianted but not yet started.
// It allows a test suite to register controllers.
func WithController[M manager.Runnable, E any](setup CtrlOrWebhook[M]) RunOption[M, E] {
	return func(r *RunOptions[M, E]) {
		r.controllers = append(r.controllers, setup)
	}
}

func (r *RunOptions[M, E]) withControllers(mgr M) error {
	for _, controller := range r.controllers {
		if err := controller.SetupWithManager(mgr); err != nil {
			return err
		}
	}
	return nil
}

// WithWebhook runs after the Manager is instantianted but not yet started.
// It allows a test suite to register webhooks.
func WithWebhook[M manager.Runnable, E any](setup CtrlOrWebhook[M]) RunOption[M, E] {
	return func(r *RunOptions[M, E]) {
		r.webhooks = append(r.webhooks, setup)
	}
}

func (r *RunOptions[M, E]) withWebhooks(mgr M) error {
	for _, webhook := range r.webhooks {
		if err := webhook.SetupWithManager(mgr); err != nil {
			return err
		}
	}
	return nil
}

// WithClusterScopedResources specifies that a resource is cluster-scoped.
// This is needed to configure the fake manager's REST mapper to handle events for cluster-scoped resources.
// This option is ignored when using envtest.
func WithClusterScopedResources[M manager.Runnable, E any](resources ...client.Object) RunOption[M, E] {
	return func(r *RunOptions[M, E]) {
		r.clusterScopedResources = append(r.clusterScopedResources, resources...)
	}
}

// ForSuite runs once after the Manager has been started.
// It allows a test suite to create shared resources to be used across tests.
func ForSuite[M manager.Runnable, E any](f func(M) error) RunOption[M, E] {
	return func(r *RunOptions[M, E]) {
		r.suite = append(r.suite, f)
	}
}

func (r *RunOptions[M, E]) forSuite(mgr M) error {
	for _, f := range r.suite {
		if err := f(mgr); err != nil {
			return err
		}
	}

	// Clear suite functions after running once
	// so they are not run again for scoped managers
	r.suite = nil

	return nil
}

// WithExtension adds an extension to the test environment.
// This can be used to pass additional dependencies used by SetupManager or RequireForManager.
func WithExtension[M manager.Runnable, E any](extension E) RunOption[M, E] {
	return func(r *RunOptions[M, E]) {
		r.extensions = append(r.extensions, extension)
	}
}
