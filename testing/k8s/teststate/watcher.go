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

type Watcher struct {
	cluster.Cluster

	ts   *TestState
	gvks map[schema.GroupVersionKind]struct{}
}

// When creates or mutates the given client.Object inside of a test context.
func (w *Watcher) When[O client.Object](desc string, obj O, fns ...func(T, O)) *Watcher {
	w.runTest("When", desc, func(t *testing.T) {
		t.Helper()

		_, err := controllerutil.CreateOrPatch(t.Context(), w.GetClient(), obj,
			func() error {
				for _, fn := range fns {
					fn(t, obj)
				}
				return nil
			},
		)
		require.NoError(t, err)
	})
	return w
}

// When is a legacy wrapper for Watcher.When.
func When[O client.Object](w *Watcher, desc string, obj O, fns ...func(T, O)) {
	w.When(desc, obj, fns...)
}

// Eventually watches the given object until it meets the assertions or timeout is reached.
func (w *Watcher) Eventually[O runtime.Object](desc string, obj O, fns ...func(T, O)) *Watcher {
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
			for _, fn := range fns {
				fn(ct, obj)
			}
		}, w.ts.opts.EventuallyTimeout, time.Millisecond*100)
	})
	return w
}

// Eventually is a legacy wrapper for Watcher.Eventually.
func Eventually[O runtime.Object](w *Watcher, desc string, obj O, fns ...func(T, O)) {
	w.Eventually(desc, obj, fns...)
}

// Always watches the given object and asserts the condition until it fails or timeout is reached.
func (w *Watcher) Always[O runtime.Object](desc string, obj O, fns ...func(O) bool) *Watcher {
	w.runTest("Always", desc, func(t *testing.T) {
		t.Helper()

		if !isNil(obj) {
			w.watch(w.ts.t, obj)
		}

		require.Never(t, func() bool {
			if !isNil(obj) {
				_ = w.sync(t.Context(), obj)
			}
			for _, fn := range fns {
				if !fn(obj) {
					t.Fatalf("condition not met for object: %#v", obj)
					return true
				}
			}
			return false
		}, w.ts.opts.EventuallyTimeout, time.Millisecond*100)
	})
	return w
}

// Always is a legacy wrapper for Watcher.Always.
func Always[O runtime.Object](w *Watcher, desc string, obj O, fns ...func(O) bool) {
	w.Always(desc, obj, fns...)
}

// WhenDelete deletes the given client.Object inside of a test context.
// It is a no-op if the object does not exist.
func (w *Watcher) WhenDelete[O client.Object](desc string, obj O) *Watcher {
	w.runTest("WhenDelete", desc, func(t *testing.T) {
		t.Helper()

		err := w.GetClient().Get(t.Context(), client.ObjectKeyFromObject(obj), obj)
		require.NoError(t, client.IgnoreNotFound(err))

		err = w.GetClient().Delete(t.Context(), obj)
		require.NoError(t, client.IgnoreNotFound(err))
	})
	return w
}

// WhenDelete is a legacy wrapper for Watcher.WhenDelete.
func WhenDelete[O client.Object](w *Watcher, desc string, obj O) {
	w.WhenDelete(desc, obj)
}

// Effect does a side effect inside of a test context.
func (w *Watcher) Effect(desc string, fns ...func(T)) *Watcher {
	w.runTest("Effect", desc, func(t *testing.T) {
		t.Helper()

		for _, fn := range fns {
			fn(t)
		}
	})
	return w
}

// Effect is syntactic sugar for Watcher.effect.
func Effect(w *Watcher, desc string, fns ...func(T)) {
	w.Effect(desc, fns...)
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
