package fake

import (
	"context"
	"sync"

	"github.com/go-logr/logr"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	fakeclient "sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

// fakeCache is a fake implementation of cache.Cache.
// It stores a map of fake Informers per GVK.
// When configured on a fake Client, it is used to trigger informer events,
// as well as to implement client.Reader and cache.Informers methods.
type fakeCache struct {
	scheme    *runtime.Scheme
	informers map[schema.GroupVersionKind]*Informer
	mut       sync.RWMutex
	log       logr.Logger

	*fakeClient
}

var _ cache.Cache = &fakeCache{}

// NewCache creates a new fake Cache.
func NewCache(scheme *runtime.Scheme) *fakeCache {
	return &fakeCache{
		scheme:    scheme,
		informers: make(map[schema.GroupVersionKind]*Informer),
		log:       log.Log.WithName("fake-cache"),
	}
}

// IndexField implements client.FieldIndexer interface to add field indexers at runtime.
// Note that the underlying fake client's AddIndex panics if an index for the field already exists.
func (c *fakeCache) IndexField(ctx context.Context, obj client.Object, field string, extractValue client.IndexerFunc) error {
	return fakeclient.AddIndex(c.underlying, obj, field, extractValue)
}

// GetInformer returns an informer for the given object kind.
func (c *fakeCache) GetInformer(ctx context.Context, obj client.Object, opts ...cache.InformerGetOption) (cache.Informer, error) {
	gvk, err := apiutil.GVKForObject(obj, c.scheme)
	if err != nil {
		return nil, err
	}

	return c.GetInformerForKind(ctx, gvk, opts...)
}

// GetInformerForKind returns an informer for the given GroupVersionKind.
func (c *fakeCache) GetInformerForKind(ctx context.Context, gvk schema.GroupVersionKind, opts ...cache.InformerGetOption) (cache.Informer, error) {
	c.mut.Lock()
	defer c.mut.Unlock()

	// Return existing informer or create a new one
	if inf, ok := c.informers[gvk]; ok {
		return inf, nil
	}

	inf := &Informer{gvk: gvk}
	c.informers[gvk] = inf
	return inf, nil
}

// RemoveInformer removes an informer from the cache.
func (c *fakeCache) RemoveInformer(ctx context.Context, obj client.Object) error {
	gvk, err := apiutil.GVKForObject(obj, c.scheme)
	if err != nil {
		return nil
	}

	c.mut.Lock()
	defer c.mut.Unlock()

	delete(c.informers, gvk)
	return nil
}

// Start is a no-op for fake cache.
func (c *fakeCache) Start(ctx context.Context) error {
	return nil
}

// WaitForCacheSync waits for the cache to sync (no-op for fake cache).
func (c *fakeCache) WaitForCacheSync(ctx context.Context) bool {
	return true
}

// TriggerAdd triggers Add events on all relevant informers.
func (c *fakeCache) TriggerAdd(obj client.Object) {
	gvk, err := apiutil.GVKForObject(obj, c.scheme)
	if err != nil {
		return
	}

	c.mut.RLock()
	defer c.mut.RUnlock()

	if inf, ok := c.informers[gvk]; ok {
		inf.triggerAdd(obj)
		logEventTrigger(c.log, "Add", gvk.Kind, obj)
	}
}

// TriggerUpdate triggers Update events on all relevant informers.
func (c *fakeCache) TriggerUpdate(oldObj, newObj client.Object) {
	gvk, err := apiutil.GVKForObject(newObj, c.scheme)
	if err != nil {
		return
	}

	c.mut.RLock()
	defer c.mut.RUnlock()

	if inf, ok := c.informers[gvk]; ok {
		inf.triggerUpdate(oldObj, newObj)
		logEventTrigger(c.log, "Update", gvk.Kind, newObj)
	}
}

// TriggerDelete triggers Delete events on all relevant informers.
func (c *fakeCache) TriggerDelete(obj client.Object) {
	gvk, err := apiutil.GVKForObject(obj, c.scheme)
	if err != nil {
		return
	}

	c.mut.RLock()
	defer c.mut.RUnlock()

	if inf, ok := c.informers[gvk]; ok {
		inf.triggerDelete(obj)
		logEventTrigger(c.log, "Delete", gvk.Kind, obj)
	}
}

func logEventTrigger(logger logr.Logger, action, kind string, obj client.Object) {
	if ns := obj.GetNamespace(); ns == "" {
		logger.V(1).Info("Triggered event", "action", action, "kind", kind, "name", obj.GetName())
	} else {
		logger.V(1).Info("Triggered event", "action", action, "kind", kind, "namespace", ns, "name", obj.GetName())
	}
}
