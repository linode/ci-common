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
type API struct {
	// mu protects the resource maps and ID counters.
	mu sync.RWMutex

	instances       map[int]linodego.Instance
	volumes         map[int]linodego.Volume
	disks           map[int]linodego.InstanceDisk
	configs         map[int]linodego.InstanceConfig
	diskInstances   map[int]int
	configInstances map[int]int
	nextInstanceID  int
	nextDiskID      int
	nextConfigID    int
	nextRegionID    int
	nextVolumeID    int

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
		f.mu.RLock()
		instances := make([]linodego.Instance, 0, len(f.instances))
		for _, instance := range f.instances {
			instances = append(instances, cloneInstance(instance))
		}
		f.mu.RUnlock()

		return paginate(instances, opts, func(a, b linodego.Instance) int { return cmp.Compare(a.ID, b.ID) })
	})
}

// ListVolumes returns deep clones ordered by ID. Like linodego, it returns a
// single page when options specify a positive page, or all pages otherwise.
// Filtering is not supported.
func (f *API) ListVolumes(ctx context.Context, opts *linodego.ListOptions) ([]linodego.Volume, error) {
	return withFault(ctx, f, ListVolumes, nil, nil, func() ([]linodego.Volume, error) {
		f.mu.RLock()
		volumes := make([]linodego.Volume, 0, len(f.volumes))
		for _, volume := range f.volumes {
			volumes = append(volumes, cloneVolume(volume))
		}
		f.mu.RUnlock()

		return paginate(volumes, opts, func(a, b linodego.Volume) int { return cmp.Compare(a.ID, b.ID) })
	})
}

// ListInstanceVolumes returns deep clones of the volumes attached to the instance.
func (f *API) ListInstanceVolumes(ctx context.Context, id int, opts *linodego.ListOptions) ([]linodego.Volume, error) {
	return withFault(ctx, f, ListInstanceVolumes, &id, nil, func() ([]linodego.Volume, error) {
		f.mu.RLock()
		if _, ok := f.instances[id]; !ok {
			f.mu.RUnlock()
			return nil, errNotFound
		}
		volumes := make([]linodego.Volume, 0, len(f.volumes))
		for _, volume := range f.volumes {
			linodeID := clonePointer(volume.LinodeID)
			if linodeID != nil && *linodeID == id {
				volumes = append(volumes, cloneVolume(volume))
			}
		}
		f.mu.RUnlock()

		return paginate(volumes, opts, func(a, b linodego.Volume) int { return cmp.Compare(a.ID, b.ID) })
	})
}

// ListInstanceDisks returns deep clones of the stored disks.
func (f *API) ListInstanceDisks(ctx context.Context, id int, opts *linodego.ListOptions) ([]linodego.InstanceDisk, error) {
	return withFault(ctx, f, ListInstanceDisks, &id, nil, func() ([]linodego.InstanceDisk, error) {
		f.mu.RLock()
		if _, ok := f.instances[id]; !ok {
			f.mu.RUnlock()
			return nil, errNotFound
		}
		disks := make([]linodego.InstanceDisk, 0)
		for diskID, disk := range f.disks {
			if f.diskInstances[diskID] == id {
				disks = append(disks, cloneDisk(disk))
			}
		}
		f.mu.RUnlock()

		return paginate(disks, opts, func(a, b linodego.InstanceDisk) int { return cmp.Compare(a.ID, b.ID) })
	})
}

func paginate[T any](resources []T, opts *linodego.ListOptions, compare func(T, T) int) ([]T, error) {
	pageSize, page, err := paginationOptions(opts)
	if err != nil {
		return nil, err
	}

	var orderBy string
	var descending bool
	if opts != nil {
		var err error
		resources, orderBy, descending, err = filterResources(resources, opts.Filter)
		if err != nil {
			return nil, err
		}
	}
	slices.SortFunc(resources, func(left, right T) int {
		order := compare(left, right)
		if orderBy != "" {
			order = compareResourceFields(left, right, orderBy)
			if order == 0 {
				order = compare(left, right)
			}
		}
		if descending {
			return -order
		}
		return order
	})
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

func paginationOptions(opts *linodego.ListOptions) (pageSize, page int, err error) {
	const minPageSize, maxPageSize = 25, 500
	pageSize = 100
	if opts == nil {
		return pageSize, 0, nil
	}
	if opts.PageSize != 0 && (opts.PageSize < minPageSize || opts.PageSize > maxPageSize) {
		return 0, 0, &linodego.Error{Code: http.StatusBadRequest, Message: "page size must be between 25 and 500"}
	}
	if opts.PageSize > 0 {
		pageSize = opts.PageSize
	}
	if opts.PageOptions != nil {
		page = opts.Page
		if page < 0 {
			return 0, 0, invalidVolume("page must be positive")
		}
	}
	return pageSize, page, nil
}

// GetRegion returns a deep clone of the stored region.
func (f *API) GetRegion(ctx context.Context, id string) (*linodego.Region, error) {
	return withFault(ctx, f, GetRegion, nil, &id, func() (*linodego.Region, error) {
		f.mu.RLock()
		defer f.mu.RUnlock()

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
		f.mu.RLock()
		defer f.mu.RUnlock()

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
	f.mu.RLock()
	defer f.mu.RUnlock()
	volume, ok := f.volumes[id]

	if !ok {
		return nil, errNotFound
	}

	volume = cloneVolume(volume)
	return &volume, nil
}

func (f *API) createVolume(_ context.Context, opts linodego.VolumeCreateOptions) (*linodego.Volume, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := validateVolumeCreateOptionsLocked(f, &opts); err != nil {
		return nil, err
	}
	configID := 0
	if opts.LinodeID != 0 {
		var err error
		configID, err = attachmentConfigLocked(f, opts.LinodeID, opts.ConfigID, opts.PersistAcrossBoots, opts.Region)
		if err != nil {
			return nil, err
		}
	}
	volume := createVolumeLocked(f, opts)
	if err := attachConfigLocked(f, configID, volume.ID, opts.LinodeID); err != nil {
		delete(f.volumes, volume.ID)
		return nil, err
	}
	if volume.LinodeID != nil {
		volume.LinodeLabel = f.instances[*volume.LinodeID].Label
	}
	volume.Status = linodego.VolumeStatus("creating")
	f.volumes[volume.ID] = cloneVolume(*volume)
	finishVolumeTransition(f, volume.ID, volume.Status)
	return volume, nil
}

func validateVolumeCreateOptionsLocked(api *API, opts *linodego.VolumeCreateOptions) error {
	if err := validateVolumeLabel(opts.Label); err != nil {
		return err
	}
	if opts.Size == 0 {
		opts.Size = defaultVolumeSize
	}
	if opts.Size < minVolumeSize || opts.Size > maxVolumeSize {
		return invalidVolume("invalid volume size")
	}
	if opts.Encryption == "" {
		opts.Encryption = "enabled"
	}
	if opts.Encryption != "enabled" && opts.Encryption != "disabled" {
		return invalidVolume("invalid encryption")
	}
	if opts.LinodeID == 0 && opts.ConfigID != 0 {
		return invalidVolume("config ID requires an instance")
	}
	if opts.LinodeID != 0 && opts.Region == "" {
		instance, ok := api.instances[opts.LinodeID]
		if !ok {
			return invalidVolume("instance not found")
		}
		opts.Region = instance.Region
	}
	if _, ok := api.regions[opts.Region]; !ok {
		return invalidVolume("region not found")
	}
	return nil
}

// createVolumeLocked creates and inserts a volume with f locked.
func createVolumeLocked(api *API, opts linodego.VolumeCreateOptions) *linodego.Volume {
	volume := linodego.Volume{
		Label:          opts.Label,
		Region:         opts.Region,
		Size:           opts.Size,
		Tags:           opts.Tags,
		Encryption:     opts.Encryption,
		FilesystemPath: volumePath(opts.Label),
	}

	if opts.LinodeID != NonInstanceID {
		volume.LinodeID = &opts.LinodeID
	}

	now := time.Now()
	volume.Created = &now
	volume.Updated = &now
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
		f.mu.Lock()
		defer f.mu.Unlock()
		original, ok := f.volumes[id]
		if !ok {
			return nil, errNotFound
		}
		if original.Status != linodego.VolumeActive {
			return nil, volumeStateError("clone")
		}
		if err := validateVolumeLabel(opts.Label); err != nil {
			return nil, err
		}
		original = cloneVolume(original)
		cloned := createVolumeLocked(f, linodego.VolumeCreateOptions{
			Label:      opts.Label,
			Region:     original.Region,
			Size:       original.Size,
			Tags:       original.Tags,
			Encryption: original.Encryption,
		})
		cloned.Status = linodego.VolumeStatus("creating")
		f.volumes[cloned.ID] = cloneVolume(*cloned)
		finishVolumeTransition(f, cloned.ID, cloned.Status)
		return cloned, nil
	})
}

// UpdateVolume updates the specified volume.
func (f *API) UpdateVolume(ctx context.Context, id int, opts linodego.VolumeUpdateOptions) (*linodego.Volume, error) {
	return withFault(ctx, f, UpdateVolume, &id, nil, func() (*linodego.Volume, error) {
		f.mu.Lock()
		defer f.mu.Unlock()

		volume, ok := f.volumes[id]
		if !ok {
			return nil, errNotFound
		}

		if opts.Label != "" {
			if err := validateVolumeLabel(opts.Label); err != nil {
				return nil, err
			}
			volume.Label = opts.Label
			volume.FilesystemPath = volumePath(opts.Label)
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

		f.mu.Lock()
		defer f.mu.Unlock()

		instance, ok := f.instances[opts.LinodeID]
		if !ok {
			return nil, &linodego.Error{Code: http.StatusBadRequest, Message: "instance not found"}
		}

		volume, ok := f.volumes[id]
		if !ok {
			return nil, errNotFound
		}

		if volume.LinodeID != nil {
			return nil, &linodego.Error{Code: http.StatusBadRequest, Message: "volume already attached"}
		}
		configID, err := attachmentConfigLocked(f, opts.LinodeID, opts.ConfigID, opts.PersistAcrossBoots, volume.Region)
		if err != nil {
			return nil, err
		}
		if err := attachConfigLocked(f, configID, volume.ID, instance.ID); err != nil {
			return nil, err
		}

		volume.LinodeID = &opts.LinodeID
		volume.LinodeLabel = instance.Label
		volume.IOReady = false
		now := time.Now()
		volume.Updated = &now

		f.volumes[id] = cloneVolume(volume)
		finishVolumeAttachment(f, id, instance.ID)

		return &volume, nil
	})
}

// DetachVolume detaches the volume from its instance.
func (f *API) DetachVolume(ctx context.Context, id int) error {
	return withFaultError(ctx, f, DetachVolume, &id, func() error {
		f.mu.Lock()
		defer f.mu.Unlock()

		volume, ok := f.volumes[id]
		if !ok {
			return errNotFound
		}
		if volume.LinodeID == nil {
			return nil
		}

		volume.LinodeID = nil
		volume.LinodeLabel = ""
		volume.IOReady = false
		now := time.Now()
		volume.Updated = &now
		detachConfigsLocked(f, id)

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
func poll(ctx context.Context, check func(context.Context) (*linodego.Volume, bool, error), timeoutErr func() error) (*linodego.Volume, error) {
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
			return nil, timeoutErr()
		}
	}
}

// DeleteVolume deletes the stored volume.
func (f *API) DeleteVolume(ctx context.Context, id int) error {
	return withFaultError(ctx, f, DeleteVolume, &id, func() error {
		f.mu.Lock()
		defer f.mu.Unlock()

		volume, ok := f.volumes[id]
		if !ok {
			return errNotFound
		}

		if volume.LinodeID != nil && f.instances[*volume.LinodeID].Status == linodego.InstanceMigrating {
			return invalidVolume("volume is attached to a migrating instance")
		}
		if volume.Status == linodego.VolumeStatus("key_rotating") {
			return invalidVolume("volume encryption key is rotating")
		}
		if volumeIsLocked(volume) {
			return invalidVolume("volume is locked")
		}

		detachConfigsLocked(f, id)
		delete(f.volumes, id)

		return nil
	})
}

// ResizeVolume resizes the stored volume.
func (f *API) ResizeVolume(ctx context.Context, id int, opts linodego.VolumeResizeOptions) error {
	return withFaultError(ctx, f, ResizeVolume, &id, func() error {
		f.mu.Lock()
		defer f.mu.Unlock()

		volume, ok := f.volumes[id]
		if !ok {
			return errNotFound
		}

		if opts.Size <= volume.Size {
			return &linodego.Error{Code: http.StatusBadRequest, Message: "volume size can only be increased"}
		}
		if opts.Size > maxVolumeSize {
			return invalidVolume("volume size exceeds maximum")
		}
		if volume.Status != linodego.VolumeActive {
			return volumeStateError("resize")
		}

		volume.Size = opts.Size
		volume.Status = linodego.VolumeStatus("resizing")

		now := time.Now()
		volume.Updated = &now

		f.volumes[id] = volume
		finishVolumeTransition(f, id, volume.Status)

		return nil
	})
}

// NewEventPoller returns an error because event pollers are not implemented.
func (f *API) NewEventPoller(ctx context.Context, _ any, _ linodego.EntityType, _ linodego.EventAction) (*linodego.EventPoller, error) {
	return withFault(ctx, f, NewEventPoller, nil, nil, func() (*linodego.EventPoller, error) {
		return nil, fmt.Errorf("event poller is not implemented by the fake Linode API")
	})
}
