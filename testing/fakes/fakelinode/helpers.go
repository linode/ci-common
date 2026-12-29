package fakelinode

import (
	"fmt"
	"time"

	"github.com/linode/linodego/v3"
)

type MutableResource interface {
	linodego.Instance | linodego.Volume | linodego.InstanceDisk | linodego.InstanceConfig
}
type InjectableResource interface {
	MutableResource | linodego.Region
}

// Get returns an isolated copy of the resource identified by its type and ID.
// IDs must be positive, or nonempty for regions. Other fields are ignored.
// A missing resource returns a Linode API not-found error.
func (f *API) Get[T InjectableResource](resource T) (*T, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	var result any
	var err error
	switch value := any(resource).(type) {
	case linodego.Instance:
		result, err = getIntegerResource(f.instances, value.ID, "instance", cloneInstance)
	case linodego.InstanceDisk:
		result, err = getIntegerResource(f.disks, value.ID, "disk", cloneDisk)
	case linodego.InstanceConfig:
		result, err = getIntegerResource(f.configs, value.ID, "config", cloneConfig)
	case linodego.Volume:
		result, err = getIntegerResource(f.volumes, value.ID, "volume", cloneVolume)
	case linodego.Region:
		if value.ID == "" {
			return nil, fmt.Errorf("region ID must not be empty")
		}
		stored, ok := f.regions[value.ID]
		if !ok {
			return nil, errNotFound
		}
		stored = cloneRegion(stored)
		result = &stored
	}
	if err != nil {
		return nil, err
	}
	return castResource[T](result)
}

func getIntegerResource[T any](resources map[int]T, id int, name string, clone func(T) T) (*T, error) {
	if id <= 0 {
		return nil, fmt.Errorf("%s ID must be positive", name)
	}
	value, ok := resources[id]
	if !ok {
		return nil, errNotFound
	}
	value = clone(value)
	return &value, nil
}

func castResource[T any](result any) (*T, error) {
	value, ok := result.(*T)
	if !ok {
		return nil, fmt.Errorf("unexpected resource type %T", result)
	}
	return value, nil
}

// Mutate updates an existing resource using an isolated working copy. Callbacks
// must not call methods on f or retain their argument after returning.
// Child mutations are selected by their globally unique ID; their parent cannot be changed.
func (f *API) Mutate[T MutableResource](id int, mut func(*T)) (*T, error) {
	if mut == nil {
		return nil, fmt.Errorf("mutation callback must not be nil")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	var result any
	switch callback := any(mut).(type) {
	case func(*linodego.Instance):
		instance, ok := f.instances[id]
		if !ok {
			return nil, errNotFound
		}
		created := clonePointer(instance.Created)
		instance = cloneInstance(instance)
		callback(&instance)
		if instance.ID != id {
			return nil, fmt.Errorf("cannot change instance ID")
		}
		instance.Created, instance.Updated = created, &now
		f.instances[id] = cloneInstance(instance)
		result = &instance
	case func(*linodego.InstanceDisk):
		disk, ok := f.disks[id]
		if !ok {
			return nil, errNotFound
		}
		created := clonePointer(disk.Created)
		disk = cloneDisk(disk)
		callback(&disk)
		if disk.ID != id {
			return nil, fmt.Errorf("cannot change disk ID")
		}
		disk.Created = created
		f.disks[id] = cloneDisk(disk)
		result = &disk
	case func(*linodego.InstanceConfig):
		config, ok := f.configs[id]
		if !ok {
			return nil, errNotFound
		}
		created := clonePointer(config.Created)
		config = cloneConfig(config)
		callback(&config)
		if config.ID != id {
			return nil, fmt.Errorf("cannot change config ID")
		}
		config.Created = created
		f.configs[id] = cloneConfig(config)
		result = &config
	case func(*linodego.Volume):
		volume, ok := f.volumes[id]
		if !ok {
			return nil, errNotFound
		}
		created := clonePointer(volume.Created)
		volume = cloneVolume(volume)
		callback(&volume)
		if volume.ID != id {
			return nil, fmt.Errorf("cannot change volume ID")
		}
		volume.Created, volume.Updated = created, &now
		f.volumes[id] = cloneVolume(volume)
		result = &volume
	}
	return castResource[T](result)
}

func nextID[V any](next *int, resources map[int]V) int {
	for {
		*next++
		if _, exists := resources[*next]; !exists {
			return *next
		}
	}
}

// InjectOption configures associations for a resource being injected.
type InjectOption func(*injectOptions) error

type injectOptions struct {
	instanceID  int
	hasInstance bool
}

// WithInstance associates an injected disk or config with an existing instance.
func WithInstance(id int) InjectOption {
	return func(opts *injectOptions) error {
		if opts.hasInstance {
			return fmt.Errorf("instance option supplied more than once")
		}
		if id <= 0 {
			return fmt.Errorf("instance ID must be positive")
		}
		opts.instanceID, opts.hasInstance = id, true
		return nil
	}
}

// Inject creates a resource with a fake-allocated ID and returns it. Explicit
// resource IDs are rejected. Disks and configs require exactly one WithInstance.
func (f *API) Inject[T InjectableResource](resource T, options ...InjectOption) (*T, error) {
	opts, err := parseInjectOptions(resource, options)
	if err != nil {
		return nil, err
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	var result any
	switch value := any(resource).(type) {
	case linodego.Instance:
		if value.ID != 0 {
			return nil, fmt.Errorf("instance ID must be zero")
		}
		value.ID = nextID(&f.nextInstanceID, f.instances)
		value.Created = &now
		f.instances[value.ID] = cloneInstance(value)
		result = &value
	case linodego.InstanceDisk:
		if value.ID != 0 {
			return nil, fmt.Errorf("disk ID must be zero")
		}
		if _, ok := f.instances[opts.instanceID]; !ok {
			return nil, errNotFound
		}
		value.ID = nextID(&f.nextDiskID, f.disks)
		f.disks[value.ID] = cloneDisk(value)
		f.diskInstances[value.ID] = opts.instanceID
		result = &value
	case linodego.InstanceConfig:
		if value.ID != 0 {
			return nil, fmt.Errorf("config ID must be zero")
		}
		if _, ok := f.instances[opts.instanceID]; !ok {
			return nil, errNotFound
		}
		value.ID = nextID(&f.nextConfigID, f.configs)
		f.configs[value.ID] = cloneConfig(value)
		f.configInstances[value.ID] = opts.instanceID
		result = &value
	case linodego.Volume:
		if value.ID != 0 {
			return nil, fmt.Errorf("volume ID must be zero")
		}
		value.ID = nextID(&f.nextVolumeID, f.volumes)
		value.Created = &now
		f.volumes[value.ID] = cloneVolume(value)
		result = &value
	case linodego.Region:
		result, err = injectRegionLocked(f, value)
		if err != nil {
			return nil, err
		}
	}
	return castResource[T](result)
}

func injectRegionLocked(api *API, region linodego.Region) (*linodego.Region, error) {
	if region.ID != "" {
		return nil, fmt.Errorf("region ID must be empty")
	}
	for {
		api.nextRegionID++
		region.ID = fmt.Sprintf("region-%d", api.nextRegionID)
		if _, exists := api.regions[region.ID]; !exists {
			break
		}
	}
	api.regions[region.ID] = cloneRegion(region)
	return &region, nil
}

func parseInjectOptions(resource any, options []InjectOption) (injectOptions, error) {
	var opts injectOptions
	for _, option := range options {
		if option == nil {
			return opts, fmt.Errorf("inject option must not be nil")
		}
		if err := option(&opts); err != nil {
			return opts, err
		}
	}
	switch resource.(type) {
	case linodego.InstanceDisk, linodego.InstanceConfig:
		if !opts.hasInstance {
			return opts, fmt.Errorf("instance option is required")
		}
	default:
		if opts.hasInstance {
			return opts, fmt.Errorf("instance option is not supported for %T", resource)
		}
	}
	return opts, nil
}

// Remove removes an existing resource. Fault rules are unchanged.
func (f *API) Remove[T InjectableResource](resource T) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch value := any(resource).(type) {
	case linodego.Instance:
		return removeInstanceLocked(f, value.ID)
	case linodego.InstanceDisk:
		if _, ok := f.disks[value.ID]; !ok {
			return errNotFound
		}
		delete(f.disks, value.ID)
		delete(f.diskInstances, value.ID)
	case linodego.InstanceConfig:
		if _, ok := f.configs[value.ID]; !ok {
			return errNotFound
		}
		delete(f.configs, value.ID)
		delete(f.configInstances, value.ID)
	case linodego.Volume:
		if _, ok := f.volumes[value.ID]; !ok {
			return errNotFound
		}
		delete(f.volumes, value.ID)
	case linodego.Region:
		if _, ok := f.regions[value.ID]; !ok {
			return errNotFound
		}
		delete(f.regions, value.ID)
	}
	return nil
}

func removeInstanceLocked(api *API, id int) error {
	if _, ok := api.instances[id]; !ok {
		return errNotFound
	}
	for _, volume := range api.volumes {
		if volume.LinodeID != nil && *volume.LinodeID == id {
			detachVolumeLocked(api, volume)
		}
	}
	for diskID, parent := range api.diskInstances {
		if parent == id {
			delete(api.disks, diskID)
			delete(api.diskInstances, diskID)
		}
	}
	for configID, parent := range api.configInstances {
		if parent == id {
			delete(api.configs, configID)
			delete(api.configInstances, configID)
		}
	}
	delete(api.instances, id)
	return nil
}
