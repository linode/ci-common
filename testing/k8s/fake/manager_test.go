package fake_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/linode/ci-common/testing/k8s/fake"
)

// exampleReconciler is a simple reconciler for testing.
type exampleReconciler struct {
	reconciled chan string
}

func (r *exampleReconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	// Signal that we reconciled
	select {
	case r.reconciled <- req.Name:
	default:
	}
	return reconcile.Result{}, nil
}

func TestManager(t *testing.T) {
	t.Parallel()

	// Create a scheme and register types
	scheme := runtime.NewScheme()
	utilruntime.Must(corev1.AddToScheme(scheme))

	// Create a fake manager
	mgr := fake.NewManager(scheme)

	// Create a reconciler with a channel to track reconciliations
	reconciled := make(chan string, 10)
	reconciler := &exampleReconciler{
		reconciled: reconciled,
	}

	// Build a controller using the standard builder pattern
	require.NoError(t, ctrl.NewControllerManagedBy(mgr).
		For(&corev1.ConfigMap{}).
		Complete(reconciler))

	// Start the manager
	go func() {
		require.NoError(t, mgr.Start(t.Context()))
	}()

	require.Eventually(t, func() bool {
		fakeMgr, ok := mgr.(*fake.Manager)
		if !ok {
			return false
		}
		return fakeMgr.Started()
	}, time.Second*5, time.Millisecond*100, "manager did not start in time")

	// Create a ConfigMap - this should trigger reconciliation
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-config",
			Namespace: "default",
		},
		Data: map[string]string{
			"key": "value",
		},
	}
	require.NoError(t, mgr.GetClient().Create(t.Context(), cm))

	// Wait for reconciliation
	require.Eventually(t, func() bool {
		select {
		case name := <-reconciled:
			return name == "test-config"
		default:
			return false
		}
	}, time.Second*5, time.Millisecond*100, "expected reconciliation")

	// Update the ConfigMap - should trigger another reconciliation
	cm.Data["key"] = "new-value"
	require.NoError(t, mgr.GetClient().Update(t.Context(), cm))

	// Wait for the update reconciliation
	require.Eventually(t, func() bool {
		select {
		case name := <-reconciled:
			return name == "test-config"
		default:
			return false
		}
	}, time.Second*5, time.Millisecond*100, "expected reconciliation")
}

func TestManagerClusterScopedOwnership(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	utilruntime.Must(corev1.AddToScheme(scheme))

	mgr := fake.NewManager(scheme)
	fm, ok := mgr.(*fake.Manager)
	require.True(t, ok, "fake.Manager cannot be cast to *fake.Manager")
	require.NoError(t, fm.RegisterClusterScopedResource(&corev1.Namespace{}))

	var ns corev1.Namespace
	ns.SetName("test-namespace")
	require.NoError(t, mgr.GetClient().Create(t.Context(), &ns))

	reconciled := make(chan string, 10)
	reconciler := &exampleReconciler{
		reconciled: reconciled,
	}

	require.NoError(t, ctrl.NewControllerManagedBy(mgr).
		For(&corev1.Namespace{}).
		Owns(&corev1.ConfigMap{}).
		Complete(reconciler))

	go func() {
		require.NoError(t, mgr.Start(t.Context()))
	}()

	require.Eventually(t, func() bool {
		fakeMgr, ok := mgr.(*fake.Manager)
		if !ok {
			return false
		}
		return fakeMgr.Started()
	}, time.Second*5, time.Millisecond*100, "manager did not start in time")

	// Create a Configmap owned by the Namespace - this should trigger reconciliation
	var cm corev1.ConfigMap
	cm.SetName("test-config")
	cm.SetNamespace("test-namespace")
	require.NoError(t, controllerutil.SetControllerReference(&ns, &cm, scheme))
	require.NoError(t, mgr.GetClient().Create(t.Context(), &cm))
	require.Eventually(t, func() bool {
		select {
		case name := <-reconciled:
			return name == "test-namespace"
		default:
			return false
		}
	}, time.Second*5, time.Millisecond*100, "expected reconciliation")
}
