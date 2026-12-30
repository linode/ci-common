package fake_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"

	"github.com/linode/ci-common/testing/k8s/fake"
)

//nolint:cyclop // function is long but mostly setup and assertions, not complex logic
func TestCache(t *testing.T) {
	t.Parallel()

	scheme := runtime.NewScheme()
	utilruntime.Must(corev1.AddToScheme(scheme))

	ch := fake.NewCache(scheme)

	inf, err := ch.GetInformer(t.Context(), &corev1.ConfigMap{})
	require.NoError(t, err, "GetInformer failed")

	gvk, err := apiutil.GVKForObject(&corev1.ConfigMap{}, scheme)
	require.NoError(t, err, "GVKForObject failed")

	inf2, err := ch.GetInformerForKind(t.Context(), gvk)
	require.NoError(t, err, "GetInformerForKind failed")
	require.Equal(t, inf, inf2, "GetInformer and GetInformerForKind should return the same informer instance")

	// Register an event handler
	events := make(chan string, 10)
	t.Cleanup(func() {
		close(events)
	})
	handler := cache.ResourceEventHandlerFuncs{
		AddFunc: func(_ any) {
			events <- "add"
		},
		UpdateFunc: func(_, _ any) {
			events <- "update"
		},
		DeleteFunc: func(_ any) {
			events <- "delete"
		},
	}

	_, err = inf.AddEventHandler(handler)
	require.NoError(t, err, "AddEventHandler failed")

	cm := corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-config",
			Namespace: "default",
		},
	}
	ch.TriggerAdd(&cm)
	require.Equal(t, "add", <-events, "expected add event")

	ch.TriggerUpdate(&cm, &cm)
	require.Equal(t, "update", <-events, "expected update event")

	ch.TriggerDelete(&cm)
	require.Equal(t, "delete", <-events, "expected delete event")

	t.Run("IndexField indexes on a field", func(t *testing.T) {
		t.Parallel()

		// Configure the cache on a fake client
		fc := fake.NewClient(scheme, fake.ClientOptions{Cache: ch})

		// Index by a custom field
		err := ch.IndexField(t.Context(), &corev1.ConfigMap{}, "data.key",
			func(obj client.Object) []string {
				cm, ok := obj.(*corev1.ConfigMap)
				if !ok {
					return nil
				}
				if value, ok := cm.Data["key"]; ok {
					return []string{value}
				}
				return nil
			},
		)
		require.NoError(t, err, "IndexField failed")

		// Create a ConfigMap
		indexed := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "indexed-config",
				Namespace: "default",
			},
			Data: map[string]string{
				"key": "value",
			},
		}
		require.NoError(t, fc.Create(t.Context(), indexed), "Create failed")

		// List using the index
		var list corev1.ConfigMapList
		require.NoError(t, fc.List(t.Context(), &list, client.MatchingFields{"data.key": "value"}), "List failed")
		require.Len(t, list.Items, 1, "expected 1 item from indexed list")
		require.Equal(t, "value", list.Items[0].Data["key"], "expected 'value'")
	})

	require.NoError(t, ch.RemoveInformer(t.Context(), &corev1.ConfigMap{}), "RemoveInformer failed")
}
