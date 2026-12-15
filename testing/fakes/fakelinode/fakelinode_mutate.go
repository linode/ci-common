package fakelinode

import (
	"fmt"

	"github.com/linode/linodego/v3"
)

// MutableResource identifies the resources that can be changed through Mutate.
type MutableResource interface {
	linodego.Instance | linodego.Volume | InstanceDisk
}

// InjectableResource identifies the resources that can be injected or removed.
type InjectableResource interface {
	MutableResource | linodego.Region
}

// Inject adds a resource using its ID. It returns an error if the ID already
// exists for that resource type. Only volumes are deep copied.
func (f *API) Inject[T InjectableResource](resource T) error {
	f.Lock()
	defer f.Unlock()

	switch resource := any(resource).(type) {
	case linodego.Instance:
		return injectResource(f.instances, resource.ID, resource)
	case linodego.Volume:
		return injectResource(f.volumes, resource.ID, cloneVolume(resource))
	case InstanceDisk:
		return injectResource(f.instanceDisks, resource.ID, resource)
	case linodego.Region:
		return injectResource(f.regions, resource.ID, resource)
	default:
		return fmt.Errorf("unsupported resource type %T", resource)
	}
}

func injectResource[K comparable, V any](resources map[K]V, id K, resource V) error {
	if _, exists := resources[id]; exists {
		return fmt.Errorf("resource with ID %v already exists", id)
	}
	resources[id] = resource
	return nil
}

// Remove removes a resource by its type and ID. It returns a Linode API
// not-found error if the resource does not exist. Fault rules are unchanged.
func (f *API) Remove[T InjectableResource](resource T) error {
	f.Lock()
	defer f.Unlock()

	switch resource := any(resource).(type) {
	case linodego.Instance:
		return removeResource(f.instances, resource.ID)
	case linodego.Volume:
		return removeResource(f.volumes, resource.ID)
	case InstanceDisk:
		return removeResource(f.instanceDisks, resource.ID)
	case linodego.Region:
		return removeResource(f.regions, resource.ID)
	default:
		return fmt.Errorf("unsupported resource type %T", resource)
	}
}

func removeResource[K comparable, V any](resources map[K]V, id K) error {
	if _, exists := resources[id]; !exists {
		return errNotFound
	}
	delete(resources, id)
	return nil
}

// Mutate atomically applies mut to an existing instance, volume, or instance disk.
// It returns a Linode API not-found error if the resource does not exist.
// The callback must not call methods on f or use the resource after it returns.
func (f *API) Mutate[T MutableResource](id int, mut func(*T)) error {
	if mut == nil {
		return fmt.Errorf("mutation callback must not be nil")
	}

	f.Lock()
	defer f.Unlock()

	switch mut := any(mut).(type) {
	case func(*linodego.Instance):
		return mutateResource(f.instances, id, mut, nil)
	case func(*linodego.Volume):
		return mutateResource(f.volumes, id, mut, cloneVolume)
	case func(*InstanceDisk):
		return mutateResource(f.instanceDisks, id, mut, nil)
	default:
		return fmt.Errorf("unsupported resource mutation type %T", mut)
	}
}

func mutateResource[T any](resources map[int]T, id int, mut func(*T), clone func(T) T) error {
	resource, ok := resources[id]
	if !ok {
		return errNotFound
	}
	if clone != nil {
		resource = clone(resource)
	}
	mut(&resource)
	if clone != nil {
		resource = clone(resource)
	}
	resources[id] = resource
	return nil
}
