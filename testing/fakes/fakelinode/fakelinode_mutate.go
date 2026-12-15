package fakelinode

import (
	"fmt"

	"github.com/linode/linodego/v2"
)

// MutableResource identifies the resources that can be changed through Mutate.
type MutableResource interface {
	linodego.Instance | linodego.Volume | InstanceDisk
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
