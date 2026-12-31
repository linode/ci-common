package fake_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/linode/ci-common/testing/k8s/fake"
)

//nolint:cyclop,gocognit // function is long but mostly setup and assertions, not complex logic
func TestClient(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	utilruntime.Must(corev1.AddToScheme(scheme))

	for _, tc := range []struct {
		name   string
		action func(client.Client, corev1.Pod)
		result func(corev1.Pod)
	}{
		{
			name: "Create",
			action: func(cl client.Client, pod corev1.Pod) {
				require.NoError(t, cl.Create(t.Context(), &pod), "Create failed")
			},
			result: func(pod corev1.Pod) {
				require.Equal(t, pod.Generation, int64(1), "Generation should be set after Create")
				require.NotEmpty(t, pod.UID, "UID should be set after Create")
				require.NotEmpty(t, pod.CreationTimestamp, "CreationTimestamp should be set after Create")
			},
		},
		{
			name: "Update",
			action: func(cl client.Client, pod corev1.Pod) {
				require.NoError(t, cl.Create(t.Context(), &pod), "Create failed")
				pod.Spec.NodeName = "my-node"
				require.NoError(t, cl.Update(t.Context(), &pod), "Update failed")
			},
			result: func(pod corev1.Pod) {
				require.Equal(t, int64(2), pod.Generation, "Generation should be incremented after Update")
				require.Equal(t, "my-node", pod.Spec.NodeName, "NodeName should be updated after Update")
			},
		},
		{
			name: "Update no change",
			action: func(cl client.Client, pod corev1.Pod) {
				require.NoError(t, cl.Create(t.Context(), &pod), "Create failed")
				require.NoError(t, cl.Update(t.Context(), &pod), "Update failed")
			},
			result: func(pod corev1.Pod) {
				require.Equal(t, int64(1), pod.Generation, "Generation should not be incremented if no changes")
			},
		},
		{
			name: "Patch",
			action: func(cl client.Client, pod corev1.Pod) {
				require.NoError(t, cl.Create(t.Context(), &pod), "Create failed")
				patch := client.MergeFrom(pod.DeepCopy())
				pod.Spec.NodeName = "my-node"
				require.NoError(t, cl.Patch(t.Context(), &pod, patch), "Patch failed")
			},
			result: func(pod corev1.Pod) {
				require.Equal(t, int64(2), pod.Generation, "Generation should be incremented after Patch")
				require.Equal(t, "my-node", pod.Spec.NodeName, "NodeName should be updated after Patch")
			},
		},
		{
			name: "Patch no change",
			action: func(cl client.Client, pod corev1.Pod) {
				require.NoError(t, cl.Create(t.Context(), &pod), "Create failed")
				patch := client.MergeFrom(pod.DeepCopy())
				require.NoError(t, cl.Patch(t.Context(), &pod, patch), "Patch failed")
			},
			result: func(pod corev1.Pod) {
				require.Equal(t, int64(1), pod.Generation, "Generation should not be incremented if no changes")
			},
		},
		{
			name: "Subresource Update",
			action: func(cl client.Client, pod corev1.Pod) {
				require.NoError(t, cl.Create(t.Context(), &pod), "Create failed")
				pod.Status.Phase = corev1.PodRunning
				require.NoError(t, cl.Status().Update(t.Context(), &pod), "Update failed")
			},
			result: func(pod corev1.Pod) {
				require.Equal(t, int64(1), pod.Generation, "Generation should not be incremented after Subresource Update")
				require.Equal(t, corev1.PodRunning, pod.Status.Phase, "Status should be updated after Subresource Update")
			},
		},
		{
			name: "Subresource Patch",
			action: func(cl client.Client, pod corev1.Pod) {
				require.NoError(t, cl.Create(t.Context(), &pod), "Create failed")
				patch := client.MergeFrom(pod.DeepCopy())
				pod.Status.Phase = corev1.PodRunning
				require.NoError(t, cl.Status().Patch(t.Context(), &pod, patch), "Patch failed")
			},
			result: func(pod corev1.Pod) {
				require.Equal(t, int64(1), pod.Generation, "Generation should not be incremented after Subresource Patch")
				require.Equal(t, corev1.PodRunning, pod.Status.Phase, "Status should be patched after Subresource Patch")
			},
		},
		{
			name: "Delete with finalizer",
			action: func(cl client.Client, pod corev1.Pod) {
				pod.Finalizers = []string{"test-finalizer"}
				require.NoError(t, cl.Create(t.Context(), &pod), "Create failed")
				require.NoError(t, cl.Delete(t.Context(), &pod), "Delete failed")
				require.NoError(t, cl.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod), "Pod should not be deleted")
			},
			result: func(pod corev1.Pod) {
				require.NotEmpty(t, pod.DeletionTimestamp, "DeletionTimestamp should be set after Delete")
			},
		},
		{
			name: "Delete without finalizer",
			action: func(cl client.Client, pod corev1.Pod) {
				require.NoError(t, cl.Create(t.Context(), &pod), "Create failed")
				require.NoError(t, cl.Delete(t.Context(), &pod), "Delete failed")
				require.True(t, apierrors.IsNotFound(cl.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod)), "Pod should be deleted")
			},
		},
		{
			name: "Cascade delete from controller ref on create",
			action: func(cl client.Client, pod corev1.Pod) {
				var owner corev1.Pod
				owner.SetName("owner")
				owner.SetNamespace(corev1.NamespaceDefault)
				require.NoError(t, cl.Create(t.Context(), &owner), "Create owner failed")
				require.NoError(t, controllerutil.SetControllerReference(&owner, &pod, cl.Scheme()))
				require.NoError(t, cl.Create(t.Context(), &pod), "Create pod failed")
				require.NoError(t, cl.Delete(t.Context(), &owner), "Delete failed")
				require.True(t, apierrors.IsNotFound(cl.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod)), "Pod should be deleted by owner deletion")
			},
		},
		{
			name: "Cascade delete from controller ref on update",
			action: func(cl client.Client, pod corev1.Pod) {
				require.NoError(t, cl.Create(t.Context(), &pod), "Create pod failed")
				var owner corev1.Pod
				owner.SetName("owner")
				owner.SetNamespace(corev1.NamespaceDefault)
				require.NoError(t, cl.Create(t.Context(), &owner), "Create owner failed")
				require.NoError(t, controllerutil.SetControllerReference(&owner, &pod, cl.Scheme()))
				require.NoError(t, cl.Update(t.Context(), &pod), "Update pod failed")
				require.NoError(t, cl.Delete(t.Context(), &owner), "Delete failed")
				require.True(t, apierrors.IsNotFound(cl.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod)), "Pod should be deleted by owner deletion")
			},
		},
		{
			name: "Cascade delete from controller ref on patch",
			action: func(cl client.Client, pod corev1.Pod) {
				require.NoError(t, cl.Create(t.Context(), &pod), "Create pod failed")
				var owner corev1.Pod
				owner.SetName("owner")
				owner.SetNamespace(corev1.NamespaceDefault)
				require.NoError(t, cl.Create(t.Context(), &owner), "Create owner failed")
				patch := client.MergeFrom(pod.DeepCopy())
				require.NoError(t, controllerutil.SetControllerReference(&owner, &pod, cl.Scheme()))
				require.NoError(t, cl.Patch(t.Context(), &pod, patch), "Patch pod failed")
				require.NoError(t, cl.Delete(t.Context(), &owner), "Delete failed")
				require.True(t, apierrors.IsNotFound(cl.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod)), "Pod should be deleted by owner deletion")
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pod := corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "test-pod",
					Namespace: corev1.NamespaceDefault,
					Labels:    map[string]string{},
				},
			}

			cl := fake.NewClient(scheme, fake.ClientOptions{})
			tc.action(cl, pod)
			if tc.result != nil {
				require.NoError(t, cl.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod), "Get failed")
				tc.result(pod)
			}
		})
	}
}

func TestClientWithCache(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	utilruntime.Must(corev1.AddToScheme(scheme))

	cache := fake.NewCache(scheme)
	cl := fake.NewClient(scheme, fake.ClientOptions{
		Cache: cache,
	})

	pod := corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-pod",
			Namespace: corev1.NamespaceDefault,
		},
	}

	require.NoError(t, cl.Create(t.Context(), &pod), "Create failed")
	require.NoError(t, cache.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod), "Get from cache failed")
	require.NotEmpty(t, pod.UID, "Cached pod UID should not be empty")

	pod.Spec.NodeName = "test-node1"
	require.NoError(t, cl.Update(t.Context(), &pod), "Update failed")
	require.NoError(t, cache.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod), "Get from cache failed after update")
	require.Equal(t, "test-node1", pod.Spec.NodeName, "Cached pod should have updated NodeName")

	patch := client.MergeFrom(pod.DeepCopy())
	pod.Spec.NodeName = "test-node2"
	require.NoError(t, cl.Patch(t.Context(), &pod, patch), "Patch failed")
	require.NoError(t, cache.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod), "Get from cache failed after patch")
	require.Equal(t, "test-node2", pod.Spec.NodeName, "Cached pod should have updated NodeName")

	pod.Status.Phase = corev1.PodRunning
	require.NoError(t, cl.Status().Update(t.Context(), &pod), "Status update failed")
	require.NoError(t, cache.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod), "Get from cache failed after status update")
	require.Equal(t, corev1.PodRunning, pod.Status.Phase, "Cached pod should have updated status")

	patch = client.MergeFrom(pod.DeepCopy())
	pod.Status.Phase = corev1.PodFailed
	require.NoError(t, cl.Status().Patch(t.Context(), &pod, patch), "Status patch failed")
	require.NoError(t, cache.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod), "Get from cache failed after status patch")
	require.Equal(t, corev1.PodFailed, pod.Status.Phase, "Cached pod should have updated status")

	require.NoError(t, cl.Delete(t.Context(), &pod), "Delete failed")
	require.True(t, apierrors.IsNotFound(cache.Get(t.Context(), client.ObjectKeyFromObject(&pod), &pod)), "Pod should be deleted from cache")
}

func TestGetStatusTypes(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	scheme.AddKnownTypeWithName(
		schema.GroupVersionKind{
			Group:   "fakegroup",
			Version: "v1",
			Kind:    "FakeKind",
		},
		&corev1.ConfigMap{},
	)

	statusTypes := fake.GetStatusTypes(scheme)
	require.Len(t, statusTypes, 0, "Expected no status types for kind without status")
}
