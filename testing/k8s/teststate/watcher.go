package teststate

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// T is an alias for require.TestingT.
type T = require.TestingT

// When is a generic wrapper for Watcher.when that provides type safety.
// It ensures the object type O matches between the third parameter and the mutation function.
func When[O client.Object](w *Watcher, desc string, obj O, fn func(T, O)) {
	// Convert the typed function to the internal signature
	untypedFn := func(t T, o client.Object) {
		if fn != nil {
			fn(t, o.(O))
		}
	}

	w.when(desc, obj, untypedFn)
}

// WhenDelete performs a cached delete of the given object (provided it has at least a namespaced name).
// It is a no-op if the object does not exist.
func WhenDelete[O client.Object](w *Watcher, desc string, obj O) {
	w.whenDelete(desc, obj)
}

// Effect is syntactic sugar for Watcher.effect.
func Effect(w *Watcher, desc string, fn func(T)) {
	w.effect(desc, fn)
}

// Eventually is a generic wrapper for Watcher.eventually that provides type safety.
// It ensures the object type O matches between the third parameter and the assertion function.
// The args parameter accepts additional triplets of (string, O, func(T, O)) to register
// multiple expectations in a single call.
func Eventually[O runtime.Object](w *Watcher, desc string, obj O, fn func(T, O)) {
	// Convert the typed function to the internal signature
	untypedFn := func(t T, o runtime.Object) {
		if fn != nil {
			fn(t, o.(O))
		}
	}

	w.eventually(desc, obj, untypedFn)
}

// Always is a generic wrapper for Watcher.always that provides type safety.
// It ensures the object type O matches between the third parameter and the condition function.
func Always[O runtime.Object](w *Watcher, desc string, obj O, fn func(O) bool) {
	// Convert the typed function to the internal signature
	untypedFn := func(o runtime.Object) bool {
		return fn(o.(O))
	}

	w.always(desc, obj, untypedFn)
}

type Watcher struct {
	cluster.Cluster

	ts   *TestState
	gvks map[schema.GroupVersionKind]struct{}
}

var (
	reset  = "\033[0m"
	yellow = "\033[33m"
	red    = "\033[31m"
	green  = "\033[32m"
	blue   = "\033[34m"
)

func (w *Watcher) runTest(kind, desc string, fn func(*testing.T)) {
	w.ts.t.Helper()

	fmt.Printf(
		"%s%s%s | ⏳ %s%s(%s)%s\n",
		blue, w.ts.t.Name(), reset, yellow, kind, desc, reset,
	)

	start := time.Now()
	pass := w.ts.t.Run(desc, fn)
	elapsed := time.Since(start)
	took := elapsed.String()
	if elapsed > time.Second*5 {
		took = fmt.Sprintf("%s%s%s", yellow, took, reset)
	}

	var color, result string
	if pass {
		result = "✅"
		color = green
	} else {
		result = "❌"
		color = red
	}

	w.ts.results = append(w.ts.results, fmt.Sprintf(
		"%s%s%s | %s%s %s(%s)%s (took %s)",
		blue, w.ts.t.Name(), reset, result, color, kind, desc, reset, took),
	)
}

// when is the internal implementation of When.
func (w *Watcher) when(desc string, obj client.Object, fn func(T, client.Object)) {
	w.runTest("When", desc, func(t *testing.T) {
		t.Helper()

		_, err := controllerutil.CreateOrPatch(t.Context(), w.GetClient(), obj,
			func() error {
				fn(t, obj)
				return nil
			},
		)
		require.NoError(t, err)
	})
}

func (w *Watcher) whenDelete(desc string, obj client.Object) {
	w.runTest("WhenDelete", desc, func(t *testing.T) {
		t.Helper()

		err := w.GetClient().Get(t.Context(), client.ObjectKeyFromObject(obj), obj)
		require.NoError(t, client.IgnoreNotFound(err))

		err = w.GetClient().Delete(t.Context(), obj)
		require.NoError(t, client.IgnoreNotFound(err))
	})
}

func (w *Watcher) effect(desc string, fn func(T)) {
	w.runTest("Effect", desc, func(t *testing.T) {
		t.Helper()

		fn(t)
	})
}

// eventually is the internal implementation of Eventually.
func (w *Watcher) eventually(desc string, obj runtime.Object, fn func(T, runtime.Object)) {
	w.runTest("Eventually", desc, func(t *testing.T) {
		t.Helper()

		if !isNil(obj) {
			w.watch(w.ts.t, obj)
		}

		require.EventuallyWithT(t, func(ct *assert.CollectT) {
			t.Helper()

			if !isNil(obj) {
				require.NoError(ct, w.sync(t.Context(), obj))
			}
			fn(ct, obj)
		}, w.ts.opts.EventuallyTimeout, time.Millisecond*100)
	})
}

// always is the internal implementation of Always.
func (w *Watcher) always(desc string, obj runtime.Object, fn func(runtime.Object) bool) {
	w.runTest("Always", desc, func(t *testing.T) {
		t.Helper()

		if !isNil(obj) {
			w.watch(w.ts.t, obj)
		}

		require.Never(t, func() bool {
			if !isNil(obj) {
				_ = w.sync(t.Context(), obj)
			}
			if !fn(obj) {
				t.Fatalf("condition not met for object: %#v", obj)
				return true
			}
			return false
		}, w.ts.opts.EventuallyTimeout, time.Millisecond*100)
	})
}

func (w *Watcher) watch(t *testing.T, obj runtime.Object) {
	t.Helper()

	var gvk schema.GroupVersionKind
	var err error
	switch ot := obj.(type) {
	case client.Object:
		gvk, err = apiutil.GVKForObject(ot, w.GetScheme())
		require.NoError(t, err)
	case listInternal:
		gvk, err = gvkFromList(w.GetScheme(), ot.get())
		require.NoError(t, err)
	default:
		require.Failf(t, "failed", "runtime.Object %T is not a client.Object or List", obj)
	}

	// If GVK is already added to watcher, its informer has already been started
	if _, ok := w.gvks[gvk]; ok {
		return
	}

	_, err = w.GetCache().GetInformerForKind(t.Context(), gvk)
	require.NoError(t, err)
	w.gvks[gvk] = struct{}{}
}

func (w *Watcher) sync(ctx context.Context, obj runtime.Object) error {
	ch := w.GetCache()
	switch ot := obj.(type) {
	case client.Object:
		return ch.Get(ctx, client.ObjectKeyFromObject(ot), ot)
	case listInternal:
		return ch.List(ctx, ot.get(), ot.opts()...)
	default:
		return fmt.Errorf("runtime.Object %T is not a client.Object or List", obj)
	}
}

// isNil returns true if obj is nil or a typed nil pointer wrapped in an interface.
func isNil(obj runtime.Object) bool {
	if obj == nil {
		return true
	}

	v := reflect.ValueOf(obj)
	return v.Kind() == reflect.Pointer && v.IsNil()
}

func gvkFromList(scheme *runtime.Scheme, list client.ObjectList) (schema.GroupVersionKind, error) {
	listGVK, err := apiutil.GVKForObject(list, scheme)
	if err != nil {
		return schema.GroupVersionKind{}, err
	}

	gvk := listGVK.GroupVersion().WithKind(listGVK.Kind[:len(listGVK.Kind)-4])
	return gvk, nil
}
