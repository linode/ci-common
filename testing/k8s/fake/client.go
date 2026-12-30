package fake

import (
	"context"
	"errors"
	"fmt"
	"sync"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/utils/set"
	"sigs.k8s.io/controller-runtime/pkg/client"
	fakeclient "sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// fakeClient wraps the fake client.
// When configured to use a fake Cache, it adds informer event triggering and runtime indexer additions.
type fakeClient struct {
	// WithWatch is the interceptor-wrapped fake client.
	client.WithWatch
	// underlying stores a pointer to the original fake client which is type-checked by AddIndex.
	underlying client.WithWatch

	// ownerDepsMu guards ownerDeps, which is mutated concurrently by the
	// Create/Update/Patch/Delete interceptors (e.g. the controller reconcile
	// goroutine and test-driven direct writes via teststate.When/WhenDelete).
	ownerDepsMu sync.Mutex
	// ownerDeps tracks owners and their dependents to trigger cascading deletions.
	ownerDeps map[types.UID][]client.Object

	mapper meta.RESTMapper
}

// ClientOptions holds options for creating a new fake Client.
type ClientOptions struct {
	Cache            *fakeCache
	EnableRESTMapper bool
	AddRESTMappings  func(*meta.DefaultRESTMapper)
}

// NewClient creates a new fake client with interceptors for event triggering and runtime indexer additions.
func NewClient(scheme *runtime.Scheme, opts ClientOptions) *fakeClient {
	fc := &fakeClient{
		ownerDeps: map[types.UID][]client.Object{},
	}

	fc.underlying = fakeclient.NewClientBuilder().
		WithScheme(scheme).
		// In order to manage object statuses, fake client needs to be told those object types explicitly.
		// We can inspect the scheme to find all types with status subresources registered.
		WithStatusSubresource(GetStatusTypes(scheme)...).
		Build()

	var add []func(client.Object)
	var update []func(oldObj, newObj client.Object)
	var del []func(client.Object)

	if opts.Cache != nil {
		opts.Cache.fakeClient = fc
		add = append(add, func(obj client.Object) { opts.Cache.TriggerAdd(obj) })
		update = append(update, func(oldObj, newObj client.Object) { opts.Cache.TriggerUpdate(oldObj, newObj) })
		del = append(del, func(obj client.Object) { opts.Cache.TriggerDelete(obj) })
	}

	fc.WithWatch = interceptor.NewClient(fc.underlying, interceptor.Funcs{
		Create:            interceptCreate(fc, add...),
		Update:            interceptUpdate(fc, update...),
		Patch:             interceptPatch(fc, update...),
		Delete:            interceptDelete(fc, del...),
		SubResourceUpdate: interceptSubResourceUpdate(fc, update...),
		SubResourcePatch:  interceptSubResourcePatch(fc, update...),
	})

	if opts.EnableRESTMapper {
		mapper := createRESTMapper(scheme)
		if opts.AddRESTMappings != nil {
			opts.AddRESTMappings(mapper)
		}
		fc.mapper = mapper
	}

	return fc
}

// Define a set of in-tree resource groups with well-known statuses.
// We exclude these from status type detection as their statuses are known to the fake client.
// For simplicity we are only checking group here;
// See https://github.com/kubernetes-sigs/controller-runtime/blob/v0.22.4/pkg/client/fake/client.go#L1653
var inTreeResourceGroups = set.New(
	"",
	"apiextensions.k8s.io",
	"apps",
	"autoscaling",
	"batch",
	"flowcontrol.apiserver.k8s.io",
	"networking.k8s.io",
	"policy",
	"storage.k8s.io",
)

// GetStatusTypes inspects the scheme and returns all object types that have a Status field.
func GetStatusTypes(scheme *runtime.Scheme) []client.Object {
	knownTypes := scheme.AllKnownTypes()
	typesWithStatuses := make([]client.Object, 0, len(knownTypes))
	for gvk, typ := range knownTypes {
		if inTreeResourceGroups.Has(gvk.Group) {
			continue
		}

		if _, ok := typ.FieldByName("Status"); !ok {
			continue
		}

		obj, err := scheme.New(gvk)
		if err != nil {
			continue
		}

		clientObj, ok := obj.(client.Object)
		if !ok {
			continue
		}

		typesWithStatuses = append(typesWithStatuses, clientObj)
	}

	return typesWithStatuses
}

// createRESTMapper creates a RESTMapper for all registered types in the scheme.
func createRESTMapper(scheme *runtime.Scheme) *meta.DefaultRESTMapper {
	mapper := meta.NewDefaultRESTMapper(scheme.PreferredVersionAllGroups())

	for gvk := range scheme.AllKnownTypes() {
		// Only map concrete types (not internal types)
		if gvk.Version == "" || gvk.Version == runtime.APIVersionInternal {
			continue
		}

		// Specify namespace-scoped by default.
		// To override this, the user can call Add() on the RESTMapper with meta.RESTScopeRoot.
		// This is also exposed in fake.Cluster via RegisterClusterScopedResource().
		mapper.Add(gvk, meta.RESTScopeNamespace)
	}

	return mapper
}

// RESTMapper returns the REST mapper.
func (c *fakeClient) RESTMapper() meta.RESTMapper {
	if c.mapper == nil {
		panic("RESTMapper not enabled for this fake client")
	}

	return c.mapper
}

// DefaultRESTMapper returns the default REST mapper.
func (c *fakeClient) DefaultRESTMapper() *meta.DefaultRESTMapper {
	return c.mapper.(*meta.DefaultRESTMapper)
}

func interceptCreate(fc *fakeClient, after ...func(client.Object)) func(context.Context, client.WithWatch, client.Object, ...client.CreateOption) error {
	return func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
		// Set UID and creation timestamp on create
		obj.SetUID(uuid.NewUUID())
		obj.SetCreationTimestamp(metav1.Now())
		obj.SetGeneration(1)

		if err := cl.Create(ctx, obj, opts...); err != nil {
			return err
		}

		for _, fn := range after {
			fn(obj)
		}

		// Track owner and dependent for cascading deletion
		ref := metav1.GetControllerOfNoCopy(obj)
		if ref == nil {
			return nil
		}
		fc.ownerDepsMu.Lock()
		fc.ownerDeps[ref.UID] = append(fc.ownerDeps[ref.UID], obj)
		fc.ownerDepsMu.Unlock()

		return nil
	}
}

func interceptUpdate(fc *fakeClient, after ...func(client.Object, client.Object)) func(context.Context, client.WithWatch, client.Object, ...client.UpdateOption) error {
	return func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
		old, ok := obj.DeepCopyObject().(client.Object)
		if !ok {
			return errors.New("failed to deep copy object for update")
		}
		key := client.ObjectKeyFromObject(obj)
		if err := cl.Get(ctx, key, old); err != nil {
			return err
		}

		diff := diffObject(old, obj)
		if !diff.Any() {
			return nil
		}

		if diff.spec {
			obj.SetGeneration(old.GetGeneration() + 1)
		}

		if err := cl.Update(ctx, obj, opts...); err != nil {
			return err
		}

		for _, fn := range after {
			fn(old, obj)
		}

		// Track owner and dependent for cascading deletion
		ref := metav1.GetControllerOfNoCopy(obj)
		if ref == nil {
			return nil
		}
		fc.ownerDepsMu.Lock()
		fc.ownerDeps[ref.UID] = append(fc.ownerDeps[ref.UID], obj)
		fc.ownerDepsMu.Unlock()

		return nil
	}
}

func interceptPatch(fc *fakeClient, after ...func(client.Object, client.Object)) func(context.Context, client.WithWatch, client.Object, client.Patch, ...client.PatchOption) error {
	return func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
		old, ok := obj.DeepCopyObject().(client.Object)
		if !ok {
			return errors.New("failed to deep copy object for patch")
		}
		key := client.ObjectKeyFromObject(obj)
		if err := cl.Get(ctx, key, old); err != nil {
			return err
		}

		if diffObject(old, obj).spec {
			obj.SetGeneration(old.GetGeneration() + 1)
		}

		if err := cl.Patch(ctx, obj, patch, opts...); err != nil {
			return err
		}

		for _, fn := range after {
			fn(old, obj)
		}

		// Track owner and dependent for cascading deletion
		ref := metav1.GetControllerOfNoCopy(obj)
		if ref == nil {
			return nil
		}
		fc.ownerDepsMu.Lock()
		fc.ownerDeps[ref.UID] = append(fc.ownerDeps[ref.UID], obj)
		fc.ownerDepsMu.Unlock()

		return nil
	}
}

func interceptDelete(fc *fakeClient, after ...func(client.Object)) func(context.Context, client.WithWatch, client.Object, ...client.DeleteOption) error {
	return func(ctx context.Context, cl client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
		if err := cl.Delete(ctx, obj, opts...); err != nil {
			return err
		}

		for _, fn := range after {
			fn(obj)
		}

		// Trigger cascading deletion of dependents. Snapshot and clear the
		// entry while holding the lock, then recurse outside the lock since
		// fc.Delete acquires ownerDepsMu itself for the dependent's own entry.
		fc.ownerDepsMu.Lock()
		dependents, ok := fc.ownerDeps[obj.GetUID()]
		if ok {
			delete(fc.ownerDeps, obj.GetUID())
		}
		fc.ownerDepsMu.Unlock()

		if !ok {
			return nil
		}

		deleted := set.New[types.UID]()
		for _, dep := range dependents {
			if deleted.Has(dep.GetUID()) {
				continue
			}

			_ = fc.Delete(ctx, dep, opts...)
			deleted.Insert(dep.GetUID())
		}

		return nil
	}
}

func interceptSubResourceUpdate(_ *fakeClient, after ...func(client.Object, client.Object)) func(context.Context, client.Client, string, client.Object, ...client.SubResourceUpdateOption) error {
	return func(ctx context.Context, cl client.Client, subResourceName string, obj client.Object, opts ...client.SubResourceUpdateOption) error {
		key := client.ObjectKeyFromObject(obj)
		old, ok := obj.DeepCopyObject().(client.Object)
		if !ok {
			return errors.New("failed to deep copy object for subresource update")
		}
		if err := cl.Get(ctx, key, old); err != nil {
			return err
		}

		if !diffObject(old, obj).Any() {
			return nil
		}

		if err := cl.SubResource(subResourceName).Update(ctx, obj, opts...); err != nil {
			return fmt.Errorf("failed to update subresource %s: %w", subResourceName, err)
		}

		for _, fn := range after {
			fn(old, obj)
		}

		return nil
	}
}

func interceptSubResourcePatch(_ *fakeClient, after ...func(client.Object, client.Object)) func(context.Context, client.Client, string, client.Object, client.Patch, ...client.SubResourcePatchOption) error {
	return func(ctx context.Context, cl client.Client, subResourceName string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
		key := client.ObjectKeyFromObject(obj)
		old, ok := obj.DeepCopyObject().(client.Object)
		if !ok {
			return errors.New("failed to deep copy object for subresource patch")
		}
		if err := cl.Get(ctx, key, old); err != nil {
			return err
		}

		if !diffObject(old, obj).Any() {
			return nil
		}

		if err := cl.SubResource(subResourceName).Patch(ctx, obj, patch, opts...); err != nil {
			return fmt.Errorf("failed to patch subresource %s: %w", subResourceName, err)
		}

		for _, fn := range after {
			fn(old, obj)
		}

		return nil
	}
}

// diff describes which top-level sections of a Kubernetes object changed.
// It is used by interceptors to decide whether to trigger informer events
// and whether to bump an object's generation.
type diff struct {
	spec     bool
	metadata bool
	status   bool
}

// Any returns true when any section changed.
func (d diff) Any() bool { return d.spec || d.metadata || d.status }

// diffObject compares two objects and returns an diff describing which
// top-level sections changed, ignoring volatile auto-managed fields
// (ResourceVersion, Generation, ManagedFields, and the last-applied-configuration annotation).
// On conversion errors all sections are assumed to have changed.
func diffObject(oldObj, newObj client.Object) diff {
	oldCopy, ok1 := oldObj.DeepCopyObject().(client.Object)
	newCopy, ok2 := newObj.DeepCopyObject().(client.Object)
	if !ok1 || !ok2 {
		return diff{spec: true, metadata: true, status: true}
	}

	prepareForCompare(oldCopy)
	prepareForCompare(newCopy)

	oldMap, err := runtime.DefaultUnstructuredConverter.ToUnstructured(oldCopy)
	if err != nil {
		return diff{spec: true, metadata: true, status: true}
	}
	newMap, err := runtime.DefaultUnstructuredConverter.ToUnstructured(newCopy)
	if err != nil {
		return diff{spec: true, metadata: true, status: true}
	}

	sectionChanged := func(key string) bool {
		return !equality.Semantic.DeepEqual(oldMap[key], newMap[key])
	}

	// Collect all keys that are not metadata/status as "spec".
	specChanged := false
	for k := range oldMap {
		if k != "metadata" && k != "status" && sectionChanged(k) {
			specChanged = true
			break
		}
	}
	if !specChanged {
		for k := range newMap {
			if k != "metadata" && k != "status" && sectionChanged(k) {
				specChanged = true
				break
			}
		}
	}

	return diff{
		spec:     specChanged,
		metadata: sectionChanged("metadata"),
		status:   sectionChanged("status"),
	}
}

// sanitizes metadata fields that change on every update
func prepareForCompare(obj client.Object) {
	obj.SetResourceVersion("")
	obj.SetGeneration(0)
	obj.SetManagedFields(nil)

	anno := obj.GetAnnotations()
	if anno != nil {
		delete(anno, corev1.LastAppliedConfigAnnotation)
		obj.SetAnnotations(anno)
	}
}
