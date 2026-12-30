package testenv

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/manager"
)

func TestWithEnvTest(t *testing.T) {
	t.Parallel()

	require.NoError(t, os.Setenv(EnvTestCRDInstallPathsEnv, "testing/k8s/testenv/testdata/crds"))
	require.NoError(t, os.Setenv(EnvTestWebhookInstallPathsEnv, "testing/k8s/testenv/testdata/webhooks"))

	te, exitCh := setupSut(t, nil,
		[]RequireForManager[manager.Manager, *corev1.Namespace]{
			// Configure a RequireForManager that verifies the extension is added,
			// registers a Namespace informer with the manager's cache,
			// and waits for the manager's cache to be synced with the API server.
			func(mgr manager.Manager, namespaces []*corev1.Namespace) bool {
				// Expect one object to be sourced from extensions.
				// This just lets us verify WithExtension worked.
				if len(namespaces) != 1 {
					return false
				}

				// Get the cache from the manager
				cache := mgr.GetCache()

				// Get/create an informer for the object added via WithExtension.
				// This is generally what occurs when a controller creates a watch.
				_, err := cache.GetInformer(t.Context(), namespaces[0])
				if err != nil {
					return false
				}

				// Check if cache has synced - this returns true once the cache
				// has completed its initial sync with the API server
				return cache.WaitForCacheSync(t.Context())
			},
		},
		// Add a Namespace so that RequireForManager can create a cached informer for Namespaces.
		WithExtension[manager.Manager](&corev1.Namespace{}),
		// Verify that the manager can list Namespaces from the cache, not the API server.
		ForSuite[manager.Manager, *corev1.Namespace](func(mgr manager.Manager) error {
			cache := mgr.GetCache()
			namespaceList := corev1.NamespaceList{}
			require.NoError(t, cache.List(t.Context(), &namespaceList))
			require.Len(t, namespaceList.Items, 4, "expected 4 namespaces in the envtest API server")
			require.NoError(t, cache.Get(t.Context(), client.ObjectKey{Name: corev1.NamespaceDefault}, &corev1.Namespace{}))
			require.NoError(t, cache.Get(t.Context(), client.ObjectKey{Name: corev1.NamespaceNodeLease}, &corev1.Namespace{}))
			require.NoError(t, cache.Get(t.Context(), client.ObjectKey{Name: "kube-public"}, &corev1.Namespace{}))
			require.NoError(t, cache.Get(t.Context(), client.ObjectKey{Name: "kube-system"}, &corev1.Namespace{}))
			if t.Failed() {
				return errors.New("failed")
			}
			return nil
		}),
		// Finally, enable envtest. The webhook is a no-op, but verifies the option works.
		WithEnvTest[manager.Manager, *corev1.Namespace](true),
		WithWebhook[manager.Manager, *corev1.Namespace](fakeCtrlOrWebhook{}),
	)

	// Increase the timeout for RequireForManager checks since kube-apiserver startup occurs asynchronously.
	te.requiresTimeout = time.Second * 5
	te.Run(testM{})
	require.NoError(t, <-exitCh)

	require.EventuallyWithT(t, func(ct *assert.CollectT) {
		mgr, err := te.Manager()
		require.NoError(ct, err)
		require.NotNil(ct, mgr)
	}, time.Second*10, time.Second)
}

func TestManager(t *testing.T) {
	t.Parallel()

	te, exitCh := setupSut[any](t, nil, nil)
	te.Run(testM{})
	err := <-exitCh
	require.NoError(t, err)

	mgr, err := te.Manager()
	require.NoError(t, err)
	require.NotNil(t, mgr)
}

func TestNewManagerWith(t *testing.T) {
	t.Parallel()

	t.Run("Errors when SetupWithManager errors", func(t *testing.T) {
		t.Parallel()

		te, exitCh := setupSut(t, nil, nil, WithScopedManagers[manager.Manager, any](true))
		te.Run(testM{})
		err := <-exitCh
		require.NoError(t, err)

		_, err = te.NewManagerWith(t, fakeCtrlOrWebhook{err: errors.New("test error")})
		require.Error(t, err)
	})

	t.Run("Succeeds when SetupWithManager succeeds", func(t *testing.T) {
		t.Parallel()

		te, exitCh := setupSut(t, nil, nil, WithScopedManagers[manager.Manager, any](true))
		te.Run(testM{})
		err := <-exitCh
		require.NoError(t, err)

		mgr, err := te.NewManagerWith(t, fakeCtrlOrWebhook{})
		require.NoError(t, err)
		require.NotNil(t, mgr)
	})

	t.Run("Uses isolated schemes for scoped managers", func(t *testing.T) {
		t.Parallel()

		te, exitCh := setupSut(t, nil, nil, WithScopedManagers[manager.Manager, any](true))
		te.Run(testM{})
		err := <-exitCh
		require.NoError(t, err)

		mgr1, err := te.NewManagerWith(t)
		require.NoError(t, err)
		mgr2, err := te.NewManagerWith(t)
		require.NoError(t, err)

		require.NotSame(t, mgr1.GetScheme(), mgr2.GetScheme())
		require.NotSame(t, te.scheme, mgr1.GetScheme())
		require.NotSame(t, te.scheme, mgr2.GetScheme())
	})
}

func TestErrOnInit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		opts []RunOption[manager.Manager, any]
	}{
		{
			name: "Errors when WithScopedManagers is enabled with ForSuite",
			opts: []RunOption[manager.Manager, any]{
				WithScopedManagers[manager.Manager, any](true),
				ForSuite[manager.Manager, any](func(_ manager.Manager) error {
					return nil
				}),
			},
		},
		{
			name: "Errors when WithWebhook is used with WithEnvTest",
			opts: []RunOption[manager.Manager, any]{
				WithWebhook[manager.Manager, any](fakeCtrlOrWebhook{}),
				WithEnvTest[manager.Manager, any](false),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Errors on init
			te, exitCh := setupSut(t, nil, nil, tc.opts...)
			require.Error(t, te.errOnInit)

			// Errors when calling Manager before Run
			_, err := te.Manager()
			require.Error(t, err)

			// Errors on Run
			te.Run(testM{})
			require.Error(t, te.errOnRun)
			require.Error(t, <-exitCh)

			// Errors when calling Manager after Run
			_, err = te.Manager()
			require.Error(t, err)

			// Errors when calling NewManagerWith after Run
			_, err = te.NewManagerWith(t)
			require.Error(t, err)
		})
	}
}

func TestErrOnRun(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name          string
		opts          []RunOption[manager.Manager, any]
		setup         SetupManager[manager.Manager, any]
		requires      []RequireForManager[manager.Manager, any]
		scopedMgrSkip bool
	}{
		{
			name: "Errors when WithScheme is given a function that errors",
			opts: []RunOption[manager.Manager, any]{
				WithScheme[manager.Manager, any](func(_ *runtime.Scheme) error {
					return errors.New("test error")
				}),
			},
		},
		{
			name: "Errors when SetupManager is given a function that errors",
			setup: func(_ manager.Manager, _ []any) (manager.Manager, error) {
				return nil, errors.New("test error")
			},
		},
		{
			name: "Errors when WithController is given a reconciler with SetupWithManager that errors",
			opts: []RunOption[manager.Manager, any]{
				WithController[manager.Manager, any](fakeCtrlOrWebhook{err: errors.New("test error")}),
			},
		},
		{
			name: "Errors when WithWebhook is given a webhook with SetupWithManager that errors",
			opts: []RunOption[manager.Manager, any]{
				WithWebhook[manager.Manager, any](fakeCtrlOrWebhook{err: errors.New("test error")}),
			},
			scopedMgrSkip: true,
		},
		{
			name: "Errors when RequireForManager is given a function that never returns true",
			requires: []RequireForManager[manager.Manager, any]{
				func(_ manager.Manager, _ []any) bool {
					return false
				},
			},
		},
		{
			name: "Errors when ForSuite is given a function that errors",
			opts: []RunOption[manager.Manager, any]{
				ForSuite[manager.Manager, any](func(_ manager.Manager) error {
					return errors.New("test error")
				}),
			},
			scopedMgrSkip: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			te, exitCh := setupSut(t, tc.setup, tc.requires, tc.opts...)

			// Errors when calling Manager before Run
			_, err := te.Manager()
			require.Error(t, err)

			// Errors on Run
			te.Run(testM{})
			require.Error(t, te.errOnRun)
			require.Error(t, <-exitCh)

			// Errors when calling Manager after Run
			_, err = te.Manager()
			require.Error(t, err)
		})

		if tc.scopedMgrSkip {
			continue
		}

		t.Run(fmt.Sprintf("WithScopedManagers: %s", tc.name), func(t *testing.T) {
			t.Parallel()

			te, exitCh := setupSut(t, tc.setup, tc.requires,
				append(tc.opts, WithScopedManagers[manager.Manager, any](true))...,
			)

			// Errors when calling NewManagerWith before Run
			_, err := te.NewManagerWith(t)
			require.Error(t, err)

			// Errors on Run
			te.Run(testM{})
			require.Error(t, te.errOnRun)
			require.Error(t, <-exitCh)

			// Errors when calling NewManagerWith after Run
			_, err = te.NewManagerWith(t)
			require.Error(t, err)
		})
	}
}

func TestErrScopedManagers(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name           string
		opts           []RunOption[manager.Manager, any]
		mgrFuncWrapper func(t *testing.T, te *testEnv[manager.Manager, any]) error
	}{
		{
			name: "Manager errors when WithScopedManagers is true",
			opts: []RunOption[manager.Manager, any]{
				WithScopedManagers[manager.Manager, any](true),
			},
			mgrFuncWrapper: func(t *testing.T, te *testEnv[manager.Manager, any]) error {
				t.Helper()

				_, err := te.Manager()
				return err
			},
		},
		{
			name: "NewManagerWith errors when WithScopedManagers is false",
			opts: []RunOption[manager.Manager, any]{
				WithScopedManagers[manager.Manager, any](false),
			},
			mgrFuncWrapper: func(t *testing.T, te *testEnv[manager.Manager, any]) error {
				t.Helper()

				_, err := te.NewManagerWith(t)
				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			te, exitCh := setupSut(t, nil, nil, tc.opts...)
			te.Run(testM{})
			err := <-exitCh
			require.NoError(t, err)
			require.Error(t, tc.mgrFuncWrapper(t, te))
		})
	}
}

//nolint:paralleltest // Run separately since it temporarily overwrites os.Stderr.
func TestRunCtxCleanup(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action func(*testEnv[manager.Manager, any])
		output string
	}{
		{
			name: "runCtxCleanup with error",
			action: func(te *testEnv[manager.Manager, any]) {
				te.runCtxCleanup(errors.New("test error"))
			},
			output: "fatal: test error",
		},
		{
			name: "signal notification",
			action: func(te *testEnv[manager.Manager, any]) {
				te.sigChan <- syscall.SIGTERM
				require.NoError(t, te.g.Wait())
			},
			output: "syscall: received signal: terminated",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			//nolint:paralleltest // Run separately since it temporarily overwrites os.Stderr.
			// Create a pipe to capture stderr output
			rf, wf, err := os.Pipe()
			require.NoError(t, err)
			defer func() {
				require.NoError(t, rf.Close())
			}()

			// Redirect os.Stderr to the pipe
			actualStderr := os.Stderr
			os.Stderr = wf
			defer func() {
				os.Stderr = actualStderr
			}()

			te, _ := setupSut[any](t, nil, nil)
			tc.action(te)

			// Close the write end of the pipe and read the output
			require.NoError(t, wf.Close())
			var buf bytes.Buffer
			_, err = io.Copy(&buf, rf)
			require.NoError(t, err)

			// Verify the captured output
			require.Contains(t, buf.String(), tc.output)
		})
	}
}

type testM struct{}

func (tm testM) Run() int {
	return 0
}

type fakeCtrlOrWebhook struct {
	err error
}

func (f fakeCtrlOrWebhook) SetupWithManager(manager.Manager) error {
	return f.err
}

func setupSut[E any](
	t *testing.T,
	setup SetupManager[manager.Manager, E],
	requires []RequireForManager[manager.Manager, E],
	opts ...RunOption[manager.Manager, E]) (*testEnv[manager.Manager, E], <-chan error) {
	t.Helper()

	te, ok := New(setup, requires...)(opts...).(*testEnv[manager.Manager, E])
	if !ok {
		panic("expected *testEnv type")
	}

	t.Cleanup(func() {
		te.runCtxCancel()
		require.NoError(t, te.g.Wait(), "error while stopping test environment")
	})

	te.requiresTimeout = time.Millisecond * 100

	exitCh := make(chan error, 1)
	te.exit = func(code int, err error) {
		exitCh <- err
	}

	return te, exitCh
}
