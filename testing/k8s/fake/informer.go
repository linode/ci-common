package fake

import (
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"
	toolscache "k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Informer is a fake implementation of cache.Informer.
// It stores event handlers and triggers them when objects are modified.
type Informer struct {
	mut      sync.RWMutex
	gvk      schema.GroupVersionKind
	handlers map[uint64]toolscache.ResourceEventHandler
	nextID   uint64
}

var _ cache.Informer = &Informer{}

// AddEventHandler adds an event handler to the informer.
func (i *Informer) AddEventHandler(handler toolscache.ResourceEventHandler) (toolscache.ResourceEventHandlerRegistration, error) {
	i.mut.Lock()
	defer i.mut.Unlock()

	if i.handlers == nil {
		i.handlers = make(map[uint64]toolscache.ResourceEventHandler)
	}

	id := i.nextID
	i.nextID++
	i.handlers[id] = handler

	return &HandlerRegistration{informer: i, id: id}, nil
}

// AddEventHandlerWithResyncPeriod adds an event handler with resync (ignores resync period).
func (i *Informer) AddEventHandlerWithResyncPeriod(handler toolscache.ResourceEventHandler, resyncPeriod time.Duration) (toolscache.ResourceEventHandlerRegistration, error) {
	// Ignore resync period for fake informer
	return i.AddEventHandler(handler)
}

// AddEventHandlerWithOptions adds an event handler to the informer with custom options (ignores options).
func (i *Informer) AddEventHandlerWithOptions(handler toolscache.ResourceEventHandler, options toolscache.HandlerOptions) (toolscache.ResourceEventHandlerRegistration, error) {
	// Ignore options for fake informer
	return i.AddEventHandler(handler)
}

// AddIndexers adds indexers (no-op for fake informer).
// RemoveEventHandler removes an event handler from the informer.
func (i *Informer) RemoveEventHandler(handle toolscache.ResourceEventHandlerRegistration) error {
	i.mut.Lock()
	defer i.mut.Unlock()

	reg, ok := handle.(*HandlerRegistration)
	if !ok {
		return nil
	}

	// Simply delete from the map using the ID
	delete(i.handlers, reg.id)
	return nil
}

// AddIndexers is not implemented for fake informer.
func (i *Informer) AddIndexers(indexers toolscache.Indexers) error {
	panic("unimplemented")
}

// HasSynced returns true (fake informer is always synced).
func (i *Informer) HasSynced() bool {
	return true
}

// doneChecker is a fake implementation of toolscache.DoneChecker.
type doneChecker struct{}

// Name always returns "fake" for the fake done checker.
func (d *doneChecker) Name() string {
	return "fake"
}

// Done returns a closed channel to indicate the informer is done (always done for fake informer).
func (d *doneChecker) Done() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// HasSyncedChecker completes if the informers underlying store has synced.
// Our fake Done implementation just returns a closed channel to complete immediately.
func (i *Informer) HasSyncedChecker() toolscache.DoneChecker {
	return &doneChecker{}
}

// IsStopped returns false (fake informer is never stopped).
func (i *Informer) IsStopped() bool {
	return false
}

// HandlerRegistration is a fake implementation of ResourceEventHandlerRegistration.
type HandlerRegistration struct {
	informer *Informer
	id       uint64
}

var _ toolscache.ResourceEventHandlerRegistration = &HandlerRegistration{}

// HasSynced returns true (always synced for fake informer).
func (r *HandlerRegistration) HasSynced() bool {
	return true
}

// HasSyncedChecker reports if the parent has synced and all pre-sync events have been delivered.
func (r *HandlerRegistration) HasSyncedChecker() toolscache.DoneChecker {
	return r.informer.HasSyncedChecker()
}

// triggerAdd triggers Add events on all registered handlers.
func (i *Informer) triggerAdd(obj client.Object) {
	i.mut.RLock()
	handlers := make([]toolscache.ResourceEventHandler, 0, len(i.handlers))
	for _, h := range i.handlers {
		handlers = append(handlers, h)
	}
	i.mut.RUnlock()

	for _, handler := range handlers {
		handler.OnAdd(obj, false)
	}
}

// triggerUpdate triggers Update events on all registered handlers.
func (i *Informer) triggerUpdate(oldObj, newObj client.Object) {
	i.mut.RLock()
	handlers := make([]toolscache.ResourceEventHandler, 0, len(i.handlers))
	for _, h := range i.handlers {
		handlers = append(handlers, h)
	}
	i.mut.RUnlock()

	for _, handler := range handlers {
		handler.OnUpdate(oldObj, newObj)
	}
}

// triggerDelete triggers Delete events on all registered handlers.
func (i *Informer) triggerDelete(obj client.Object) {
	i.mut.RLock()
	handlers := make([]toolscache.ResourceEventHandler, 0, len(i.handlers))
	for _, h := range i.handlers {
		handlers = append(handlers, h)
	}
	i.mut.RUnlock()

	for _, handler := range handlers {
		handler.OnDelete(obj)
	}
}
