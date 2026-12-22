package fakelinode

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/linode/linodego/v3"
)

// NonInstanceID is a sentinel value that does not correspond to an instance ID.
// The in-memory implementation never assigns an instance ID of 0.
const NonInstanceID = 0

// errNotFound is a sentinel error returned when a resource is not found.
var errNotFound = &linodego.Error{
	Code:    http.StatusNotFound,
	Message: http.StatusText(http.StatusNotFound),
}

// API is an in-memory implementation of the Linode API for tests.
//
//nolint:gocritic // The embedded mutex is part of the existing public API.
type API struct {
	// share a single lock for access to all maps
	sync.RWMutex

	instances                                              map[int]linodego.Instance
	volumes                                                map[int]linodego.Volume
	disks                                                  map[int]linodego.InstanceDisk
	configs                                                map[int]linodego.InstanceConfig
	diskInstances                                          map[int]int
	configInstances                                        map[int]int
	nextInstanceID, nextDiskID, nextConfigID, nextRegionID int
	nextVolumeID                                           int

	regions map[string]linodego.Region

	faultMu sync.Mutex
	faults  []FaultRule
}

// API implements the LinodeClient interface.
var _ LinodeClient = &API{}

func NewAPI() *API {
	return &API{
		instances:       make(map[int]linodego.Instance),
		volumes:         make(map[int]linodego.Volume),
		disks:           make(map[int]linodego.InstanceDisk),
		configs:         make(map[int]linodego.InstanceConfig),
		diskInstances:   make(map[int]int),
		configInstances: make(map[int]int),
		regions:         make(map[string]linodego.Region),
	}
}

// ListInstances returns deep clones of the stored instances.
func (f *API) ListInstances(ctx context.Context, opts *linodego.ListOptions) ([]linodego.Instance, error) {
	return withFault(ctx, f, ListInstances, nil, nil, func() ([]linodego.Instance, error) {
		f.RLock()
		instances := make([]linodego.Instance, 0, len(f.instances))
		for _, instance := range f.instances {
			instances = append(instances, cloneInstance(instance))
		}
		f.RUnlock()

		return paginate(instances, opts, func(a, b linodego.Instance) int { return cmp.Compare(a.ID, b.ID) })
	})
}

// ListVolumes returns deep clones ordered by ID. Like linodego, it returns a
// single page when options specify a positive page, or all pages otherwise.
// Filtering is not supported.
func (f *API) ListVolumes(ctx context.Context, opts *linodego.ListOptions) ([]linodego.Volume, error) {
	return withFault(ctx, f, ListVolumes, nil, nil, func() ([]linodego.Volume, error) {
		f.RLock()
		volumes := make([]linodego.Volume, 0, len(f.volumes))
		for _, volume := range f.volumes {
			volumes = append(volumes, cloneVolume(volume))
		}
		f.RUnlock()

		return paginate(volumes, opts, func(a, b linodego.Volume) int { return cmp.Compare(a.ID, b.ID) })
	})
}

// ListInstanceVolumes returns deep clones of the volumes attached to the instance.
func (f *API) ListInstanceVolumes(ctx context.Context, id int, opts *linodego.ListOptions) ([]linodego.Volume, error) {
	return withFault(ctx, f, ListInstanceVolumes, &id, nil, func() ([]linodego.Volume, error) {
		f.RLock()
		volumes := make([]linodego.Volume, 0, len(f.volumes))
		for _, volume := range f.volumes {
			linodeID := clonePointer(volume.LinodeID)
			if linodeID != nil && *linodeID == id {
				volumes = append(volumes, cloneVolume(volume))
			}
		}
		f.RUnlock()

		return paginate(volumes, opts, func(a, b linodego.Volume) int { return cmp.Compare(a.ID, b.ID) })
	})
}

// ListInstanceDisks returns deep clones of the stored disks.
func (f *API) ListInstanceDisks(ctx context.Context, id int, opts *linodego.ListOptions) ([]linodego.InstanceDisk, error) {
	return withFault(ctx, f, ListInstanceDisks, &id, nil, func() ([]linodego.InstanceDisk, error) {
		f.RLock()
		if _, ok := f.instances[id]; !ok {
			f.RUnlock()
			return nil, errNotFound
		}
		disks := make([]linodego.InstanceDisk, 0)
		for diskID, disk := range f.disks {
			if f.diskInstances[diskID] == id {
				disks = append(disks, cloneDisk(disk))
			}
		}
		f.RUnlock()

		return paginate(disks, opts, func(a, b linodego.InstanceDisk) int { return cmp.Compare(a.ID, b.ID) })
	})
}

func paginate[T any](resources []T, opts *linodego.ListOptions, compare func(T, T) int) ([]T, error) {
	const maxPageSize = 500
	pageSize := 100
	page := 0
	if opts != nil {
		if opts.Filter != "" {
			return nil, &linodego.Error{Code: http.StatusBadRequest, Message: "filtering is not implemented"}
		}
		if opts.PageSize > maxPageSize {
			return nil, &linodego.Error{Code: http.StatusBadRequest, Message: "page size must not exceed 500"}
		}
		if opts.PageSize > 0 {
			pageSize = opts.PageSize
		}
		if opts.PageOptions != nil {
			page = opts.Page
		}
	}

	slices.SortFunc(resources, compare)
	pages := (len(resources) + pageSize - 1) / pageSize
	if opts != nil {
		if opts.PageOptions == nil {
			opts.PageOptions = &linodego.PageOptions{}
		}
		opts.Pages = pages
		opts.Results = len(resources)
		if page > 0 {
			opts.Page = page
		} else {
			opts.Page = max(1, pages)
		}
	}
	if page > 0 {
		start := len(resources)
		if page <= pages {
			start = (page - 1) * pageSize
		}
		end := min(start+pageSize, len(resources))
		return resources[start:end], nil
	}
	return resources, nil
}

// GetRegion returns a deep clone of the stored region.
func (f *API) GetRegion(ctx context.Context, id string) (*linodego.Region, error) {
	return withFault(ctx, f, GetRegion, nil, &id, func() (*linodego.Region, error) {
		f.RLock()
		defer f.RUnlock()

		region, ok := f.regions[id]
		if !ok {
			return nil, errNotFound
		}

		region = cloneRegion(region)
		return &region, nil
	})
}

// GetInstance returns a deep clone of the stored instance.
func (f *API) GetInstance(ctx context.Context, id int) (*linodego.Instance, error) {
	return withFault(ctx, f, GetInstance, &id, nil, func() (*linodego.Instance, error) {
		f.RLock()
		defer f.RUnlock()

		instance, ok := f.instances[id]
		if !ok {
			return nil, errNotFound
		}

		instance = cloneInstance(instance)
		return &instance, nil
	})
}

// GetVolume returns a deep clone of the stored volume.
func (f *API) GetVolume(ctx context.Context, id int) (*linodego.Volume, error) {
	return withFault(ctx, f, GetVolume, &id, nil, func() (*linodego.Volume, error) {
		return f.getVolume(ctx, id)
	})
}

// CreateVolume creates a volume with the given options.
func (f *API) CreateVolume(ctx context.Context, opts linodego.VolumeCreateOptions) (*linodego.Volume, error) {
	return withFault(ctx, f, CreateVolume, nil, nil, func() (*linodego.Volume, error) {
		return f.createVolume(ctx, opts)
	})
}

func (f *API) getVolume(_ context.Context, id int) (*linodego.Volume, error) {
	f.RLock()
	defer f.RUnlock()
	volume, ok := f.volumes[id]

	if !ok {
		return nil, errNotFound
	}

	volume = cloneVolume(volume)
	return &volume, nil
}

func (f *API) createVolume(_ context.Context, opts linodego.VolumeCreateOptions) (*linodego.Volume, error) {
	f.Lock()
	defer f.Unlock()
	return createVolumeLocked(f, opts), nil
}

// createVolumeLocked creates and inserts a volume with f locked.
func createVolumeLocked(api *API, opts linodego.VolumeCreateOptions) *linodego.Volume {
	// TODO: not all create options are handled; missing ConfigID and PersistAcrossBoots
	volume := linodego.Volume{
		Label:      opts.Label,
		Region:     opts.Region,
		Size:       opts.Size,
		Tags:       opts.Tags,
		Encryption: opts.Encryption,
	}

	if opts.LinodeID != NonInstanceID {
		volume.LinodeID = &opts.LinodeID
	}

	now := time.Now()
	volume.Created = &now
	for {
		api.nextVolumeID++
		if _, exists := api.volumes[api.nextVolumeID]; !exists {
			break
		}
	}
	volume.ID = api.nextVolumeID
	api.volumes[volume.ID] = cloneVolume(volume)
	return &volume
}

// CloneVolume creates a volume by cloning the specified volume.
// Cloned volumes are always detached from the original volume's instance.
func (f *API) CloneVolume(ctx context.Context, id int, opts linodego.VolumeCloneOptions) (*linodego.Volume, error) {
	return withFault(ctx, f, CloneVolume, &id, nil, func() (*linodego.Volume, error) {
		f.Lock()
		defer f.Unlock()
		original, ok := f.volumes[id]
		if !ok {
			return nil, errNotFound
		}
		original = cloneVolume(original)
		return createVolumeLocked(f, linodego.VolumeCreateOptions{
			Label:      opts.Label,
			Region:     original.Region,
			Size:       original.Size,
			Tags:       original.Tags,
			Encryption: original.Encryption,
		}), nil
	})
}

// UpdateVolume updates the specified volume.
func (f *API) UpdateVolume(ctx context.Context, id int, opts linodego.VolumeUpdateOptions) (*linodego.Volume, error) {
	return withFault(ctx, f, UpdateVolume, &id, nil, func() (*linodego.Volume, error) {
		f.Lock()
		defer f.Unlock()

		volume, ok := f.volumes[id]
		if !ok {
			return nil, errNotFound
		}

		if opts.Label != "" {
			volume.Label = opts.Label
		}
		if opts.Tags != nil {
			volume.Tags = opts.Tags
		}

		now := time.Now()
		volume.Updated = &now

		f.volumes[id] = cloneVolume(volume)

		return &volume, nil
	})
}

// AttachVolume attaches the volume to an instance.
func (f *API) AttachVolume(ctx context.Context, id int, opts *linodego.VolumeAttachOptions) (*linodego.Volume, error) {
	return withFault(ctx, f, AttachVolume, &id, nil, func() (*linodego.Volume, error) {
		if opts == nil {
			return nil, &linodego.Error{Code: http.StatusBadRequest, Message: "missing attach options"}
		}

		f.Lock()
		defer f.Unlock()

		if _, ok := f.instances[opts.LinodeID]; !ok {
			return nil, &linodego.Error{Code: http.StatusBadRequest, Message: "instance not found"}
		}

		volume, ok := f.volumes[id]
		if !ok {
			return nil, errNotFound
		}

		if volume.LinodeID != nil {
			return nil, &linodego.Error{Code: http.StatusBadRequest, Message: "volume already attached"}
		}

		volume.LinodeID = &opts.LinodeID

		f.volumes[id] = cloneVolume(volume)

		return &volume, nil
	})
}

// DetachVolume detaches the volume from its instance.
func (f *API) DetachVolume(ctx context.Context, id int) error {
	return withFaultError(ctx, f, DetachVolume, &id, func() error {
		f.Lock()
		defer f.Unlock()

		volume, ok := f.volumes[id]
		if !ok {
			return errNotFound
		}

		volume.LinodeID = nil

		f.volumes[id] = cloneVolume(volume)

		return nil
	})
}

// WaitForVolumeLinodeID waits until the volume has the specified instance ID.
func (f *API) WaitForVolumeLinodeID(ctx context.Context, volumeID int, linodeID *int) (*linodego.Volume, error) {
	return withFault(ctx, f, WaitForVolumeLinodeID, &volumeID, nil, func() (*linodego.Volume, error) {
		return poll(
			ctx,
			func(ctx context.Context) (*linodego.Volume, bool, error) {
				volume, err := f.getVolume(ctx, volumeID)
				if err != nil {
					return nil, false, err
				}

				switch {
				case linodeID == nil && volume.LinodeID == nil:
					return volume, true, nil
				case linodeID == nil || volume.LinodeID == nil:
					// Continue polling.
				case *volume.LinodeID == *linodeID:
					return volume, true, nil
				}

				return volume, false, nil
			},
			func() error {
				return fmt.Errorf("error waiting for Volume %d to have Instance %v: %w", volumeID, linodeID, ctx.Err())
			},
		)
	})
}

// WaitForVolumeStatus waits until the volume reaches the specified status.
func (f *API) WaitForVolumeStatus(ctx context.Context, id int, status linodego.VolumeStatus) (*linodego.Volume, error) {
	return withFault(ctx, f, WaitForVolumeStatus, &id, nil, func() (*linodego.Volume, error) {
		return poll(
			ctx,
			func(ctx context.Context) (*linodego.Volume, bool, error) {
				volume, err := f.getVolume(ctx, id)
				if err != nil {
					return nil, false, err
				}

				return volume, volume.Status == status, nil
			},
			func() error {
				return fmt.Errorf("error waiting for Volume %d to have Status %s: %w", id, status, ctx.Err())
			},
		)
	})
}

// poll runs check on each tick until check reports done, returns an error, or ctx is canceled.
//
//nolint:ireturn // false positive: returning a generic concrete type, not an interface
func poll[T any](ctx context.Context, check func(context.Context) (T, bool, error), timeoutErr func() error) (T, error) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			result, done, err := check(ctx)
			if err != nil {
				return result, err
			}

			if done {
				return result, nil
			}
		case <-ctx.Done():
			var zero T
			return zero, timeoutErr()
		}
	}
}

// DeleteVolume deletes the stored volume.
func (f *API) DeleteVolume(ctx context.Context, id int) error {
	return withFaultError(ctx, f, DeleteVolume, &id, func() error {
		f.Lock()
		defer f.Unlock()

		volume, ok := f.volumes[id]
		if !ok {
			return errNotFound
		}

		if volume.LinodeID != nil {
			return &linodego.Error{Code: http.StatusBadRequest, Message: "volume must be detached before deletion"}
		}

		delete(f.volumes, id)

		return nil
	})
}

// ResizeVolume resizes the stored volume.
func (f *API) ResizeVolume(ctx context.Context, id int, opts linodego.VolumeResizeOptions) error {
	return withFaultError(ctx, f, ResizeVolume, &id, func() error {
		f.Lock()
		defer f.Unlock()

		volume, ok := f.volumes[id]
		if !ok {
			return errNotFound
		}

		if opts.Size <= volume.Size {
			return &linodego.Error{Code: http.StatusBadRequest, Message: "volume size can only be increased"}
		}

		volume.Size = opts.Size

		now := time.Now()
		volume.Updated = &now

		f.volumes[id] = volume

		return nil
	})
}

// NewEventPoller returns an error because event pollers are not implemented.
func (f *API) NewEventPoller(ctx context.Context, _ any, _ linodego.EntityType, _ linodego.EventAction) (*linodego.EventPoller, error) {
	return withFault(ctx, f, NewEventPoller, nil, nil, func() (*linodego.EventPoller, error) {
		return nil, fmt.Errorf("event poller is not implemented by the fake Linode API")
	})
}
