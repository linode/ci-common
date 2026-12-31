package teststate_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/linode/ci-common/testing/k8s/fake"

	. "github.com/linode/ci-common/testing/k8s/teststate"
)

func TestWatcher(t *testing.T) {
	ts := NewTestState(t, TestStateOptions{
		EventuallyTimeout: time.Second,
		AlwaysTimeout:     time.Second,
	})

	watch := ts.Watch(setup(t))

	var deploy appsv1.Deployment
	deploy.SetName("deployment")
	deploy.SetNamespace(corev1.NamespaceDefault)
	deploy.Spec.Template.Labels = map[string]string{"app": "deployment"}

	watch.
		When("scale deployment", &deploy, func(_ T, obj *appsv1.Deployment) {
			obj.Spec.Replicas = ptr.To[int32](2)
		}).
		Eventually("replicaset replicas match deployment replicas",
			&appsv1.ReplicaSet{
				Name:      "deployment-1",
				Namespace: corev1.NamespaceDefault,
			},
			func(t T, obj *appsv1.ReplicaSet) {
				require.Equal(t, obj.Spec.Replicas, deploy.Spec.Replicas)
				require.Equal(t, obj.Spec.Template.Labels, deploy.Spec.Template.Labels)
			}).
		Always("replicaset app label matches deployment app label",
			&appsv1.ReplicaSet{
				Name:      "deployment-1",
				Namespace: corev1.NamespaceDefault,
			},
			func(obj *appsv1.ReplicaSet) bool {
				return obj.Spec.Template.Labels["app"] == deploy.Spec.Template.Labels["app"]
			},
		).
		Eventually("pods match replicaset replicas",
			NewList(&corev1.PodList{}, client.MatchingLabels(deploy.Spec.Template.Labels)),
			func(t T, list List[*corev1.PodList]) {
				require.Len(t, list.Get().Items, 2)
				podList := list.Get()
				for idx := range 2 {
					pod := podList.Items[idx]
					require.Equal(t, pod.Name, "deployment-1-pod-"+strconv.Itoa(idx))
					require.Equal(t, pod.Namespace, corev1.NamespaceDefault)
					require.Equal(t, pod.Status.Phase, corev1.PodRunning)
				}
			},
		).
		WhenDelete("delete deployment", &deploy)
}

func TestWatcher_Legacy(t *testing.T) {
	ts := NewTestState(t, TestStateOptions{
		EventuallyTimeout: time.Second,
		AlwaysTimeout:     time.Second,
	})

	watch := ts.Watch(setup(t))

	var deploy appsv1.Deployment
	deploy.SetName("deployment")
	deploy.SetNamespace(corev1.NamespaceDefault)
	deploy.Spec.Template.Labels = map[string]string{"app": "deployment"}

	When(watch, "scale deployment", &deploy,
		func(_ T, obj *appsv1.Deployment) {
			obj.Spec.Replicas = ptr.To[int32](2)
		})

	Eventually(watch, "replicaset replicas match deployment replicas",
		&appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "deployment-1",
				Namespace: corev1.NamespaceDefault,
			},
		},
		func(t T, obj *appsv1.ReplicaSet) {
			require.Equal(t, obj.Spec.Replicas, deploy.Spec.Replicas)
			require.Equal(t, obj.Spec.Template.Labels, deploy.Spec.Template.Labels)
		})

	Always(watch, "replicaset app label matches deployment app label",
		&appsv1.ReplicaSet{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "deployment-1",
				Namespace: corev1.NamespaceDefault,
			},
		},
		func(obj *appsv1.ReplicaSet) bool {
			return obj.Spec.Template.Labels["app"] == deploy.Spec.Template.Labels["app"]
		},
	)

	Eventually(watch, "pods match replicaset replicas",
		NewList(&corev1.PodList{}, client.MatchingLabels(deploy.Spec.Template.Labels)),
		func(t T, list List[*corev1.PodList]) {
			require.Len(t, list.Get().Items, 2)
			podList := list.Get()
			for idx := range 2 {
				pod := podList.Items[idx]
				require.Equal(t, pod.Name, "deployment-1-pod-"+strconv.Itoa(idx))
				require.Equal(t, pod.Namespace, corev1.NamespaceDefault)
				require.Equal(t, pod.Status.Phase, corev1.PodRunning)
			}
		},
	)

	WhenDelete(watch, "delete deployment", &deploy)
}

func setup(t *testing.T) cluster.Cluster {
	t.Helper()

	scheme := runtime.NewScheme()
	utilruntime.Must(corev1.AddToScheme(scheme))
	utilruntime.Must(appsv1.AddToScheme(scheme))

	mgr := fake.NewManager(scheme)

	require.NoError(t, builder.ControllerManagedBy(mgr).
		For(&appsv1.Deployment{}).
		Owns(&appsv1.ReplicaSet{}).
		Complete(&deployRec{c: mgr.GetClient()}))

	require.NoError(t, builder.ControllerManagedBy(mgr).
		For(&appsv1.ReplicaSet{}).
		Owns(&corev1.Pod{}).
		Complete(&replicaSetRec{c: mgr.GetClient()}))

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

	return mgr
}

type deployRec struct {
	c client.Client
}

func (r *deployRec) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	var deploy appsv1.Deployment

	err := r.c.Get(ctx, req.NamespacedName, &deploy)
	if err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}

	var rs appsv1.ReplicaSet
	rs.SetName(req.Name + "-1")
	rs.SetNamespace(req.Namespace)

	_, err = controllerutil.CreateOrUpdate(ctx, r.c, &rs, func() error {
		rs.Spec.Template.Labels = deploy.Spec.Template.Labels
		rs.Spec.Replicas = deploy.Spec.Replicas
		return nil
	})
	if err != nil {
		return reconcile.Result{}, err
	}

	return reconcile.Result{}, nil
}

type replicaSetRec struct {
	c client.Client
}

func (r *replicaSetRec) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	var rs appsv1.ReplicaSet

	err := r.c.Get(ctx, req.NamespacedName, &rs)
	if err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}

	for idx := range ptr.Deref(rs.Spec.Replicas, 0) {
		var pod corev1.Pod
		pod.SetName(req.Name + "-pod-" + strconv.Itoa(int(idx)))
		pod.SetNamespace(req.Namespace)

		_, err = controllerutil.CreateOrUpdate(ctx, r.c, &pod, func() error {
			pod.Labels = rs.Spec.Template.Labels
			pod.Status.Phase = corev1.PodRunning
			return nil
		})
		if err != nil {
			return reconcile.Result{}, err
		}
	}

	return reconcile.Result{}, nil
}
