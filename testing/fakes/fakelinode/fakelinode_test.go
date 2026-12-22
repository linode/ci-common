package fakelinode

import (
	"context"
	"fmt"
	"math"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"
)

func testIDs(first, last int) []int {
	ids := make([]int, 0, last-first+1)
	for id := first; id <= last; id++ {
		ids = append(ids, id)
	}
	return ids
}

func testInstance() linodego.Instance {
	now := time.Unix(100, 0)
	return linodego.Instance{
		ID:      42,
		Created: &now,
		Updated: &now,
		Alerts:  &linodego.InstanceAlert{CPU: 1},
		Backups: &linodego.InstanceBackup{LastSuccessful: &now},
		IPv4: []net.IP{{
			1,
			2,
			3,
			4,
		}},
		Specs:          &linodego.InstanceSpec{Memory: 1},
		Tags:           []string{"tag"},
		PlacementGroup: &linodego.InstancePlacementGroup{MigratingTo: new(3)},
		Capabilities:   []string{"capability"},
		Locks:          []linodego.LockType{"lock"},
	}
}

func testVolume() linodego.Volume {
	now := time.Unix(100, 0)
	return linodego.Volume{
		ID:       42,
		LinodeID: new(3),
		Tags:     []string{"tag"},
		Created:  &now,
		Updated:  &now,
		Locks:    []linodego.LockType{"lock"},
	}
}

func TestListVolumesPagination(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	for range 51 {
		_, err := api.Inject(linodego.Volume{})
		require.NoError(t, err)
	}
	for _, tc := range []struct {
		name    string
		options *linodego.ListOptions
		ids     []int
		page    int
		pages   int
	}{
		{
			"nil options",
			nil,
			testIDs(1, 51),
			0,
			0,
		},
		{
			"all pages",
			&linodego.ListOptions{PageSize: 25},
			testIDs(1, 51),
			3,
			3,
		},
		{
			"first page",
			&linodego.ListOptions{PageSize: 25, PageOptions: &linodego.PageOptions{Page: 1}},
			testIDs(1, 25),
			1,
			3,
		},
		{
			"middle page",
			&linodego.ListOptions{PageSize: 25, PageOptions: &linodego.PageOptions{Page: 2}},
			testIDs(26, 50),
			2,
			3,
		},
		{
			"last page",
			&linodego.ListOptions{PageSize: 25, PageOptions: &linodego.PageOptions{Page: 3}},
			[]int{51},
			3,
			3,
		},
		{
			"past last page",
			&linodego.ListOptions{PageSize: 25, PageOptions: &linodego.PageOptions{Page: 4}},
			[]int{},
			4,
			3,
		},
		{
			"large page",
			&linodego.ListOptions{PageSize: 25, PageOptions: &linodego.PageOptions{Page: math.MaxInt}},
			[]int{},
			math.MaxInt,
			3,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			volumes, err := api.ListVolumes(t.Context(), tc.options)
			require.NoError(t, err)
			ids := make([]int, 0, len(volumes))
			for _, volume := range volumes {
				ids = append(ids, volume.ID)
			}
			require.Equal(t, tc.ids, ids)
			if tc.options != nil {
				require.Equal(t, tc.page, tc.options.Page)
				require.Equal(t, tc.pages, tc.options.Pages)
				require.Equal(t, 51, tc.options.Results)
			}
		})
	}
}

func TestListVolumesPaginationDefaultsAndErrors(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	opts := &linodego.ListOptions{}
	volumes, err := api.ListVolumes(t.Context(), opts)
	require.NoError(t, err)
	require.Empty(t, volumes)
	require.Equal(t, &linodego.PageOptions{Page: 1}, opts.PageOptions)

	for id := 1; id <= 101; id++ {
		_, err := api.Inject(linodego.Volume{})
		require.NoError(t, err)
	}
	opts = &linodego.ListOptions{}
	volumes, err = api.ListVolumes(t.Context(), opts)
	require.NoError(t, err)
	require.Len(t, volumes, 101)
	require.Equal(t, &linodego.PageOptions{
		Page:    2,
		Pages:   2,
		Results: 101,
	}, opts.PageOptions)

	opts = &linodego.ListOptions{PageOptions: &linodego.PageOptions{Page: 2}}
	volumes, err = api.ListVolumes(t.Context(), opts)
	require.NoError(t, err)
	require.Len(t, volumes, 1)
	require.Equal(t, 101, volumes[0].ID)
	require.Equal(t, &linodego.PageOptions{
		Page:    2,
		Pages:   2,
		Results: 101,
	}, opts.PageOptions)

	_, err = api.ListVolumes(t.Context(), &linodego.ListOptions{PageSize: 501})
	require.Error(t, err)
	_, err = api.ListVolumes(t.Context(), &linodego.ListOptions{Filter: `{invalid`})
	require.ErrorContains(t, err, "invalid filter")
}

func TestOtherListMethodsPagination(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	for range 51 {
		_, err := api.Inject(linodego.Instance{})
		require.NoError(t, err)
		_, err = api.Inject(linodego.Volume{LinodeID: new(1), Tags: []string{"original"}})
		require.NoError(t, err)
	}
	_, err := api.Inject(linodego.Volume{LinodeID: new(6)})
	require.NoError(t, err)
	_, err = api.Inject(linodego.Volume{})
	require.NoError(t, err)
	for range 51 {
		_, err = api.Inject(linodego.InstanceDisk{}, WithInstance(1))
		require.NoError(t, err)
	}
	_, err = api.Inject(linodego.InstanceDisk{}, WithInstance(2))
	require.NoError(t, err)

	for _, tc := range []struct {
		name string
		list func(*linodego.ListOptions) ([]int, error)
	}{
		{"instances", func(opts *linodego.ListOptions) ([]int, error) {
			instances, err := api.ListInstances(t.Context(), opts)
			ids := make([]int, 0, len(instances))
			for _, instance := range instances {
				ids = append(ids, instance.ID)
			}
			return ids, err
		}},
		{"instance volumes", func(opts *linodego.ListOptions) ([]int, error) {
			volumes, err := api.ListInstanceVolumes(t.Context(), 1, opts)
			ids := make([]int, 0, len(volumes))
			for _, volume := range volumes {
				ids = append(ids, volume.ID)
			}
			return ids, err
		}},
		{"instance disks", func(opts *linodego.ListOptions) ([]int, error) {
			disks, err := api.ListInstanceDisks(t.Context(), 1, opts)
			ids := make([]int, 0, len(disks))
			for _, disk := range disks {
				ids = append(ids, disk.ID)
			}
			return ids, err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ids, err := tc.list(nil)
			require.NoError(t, err)
			require.Equal(t, testIDs(1, 51), ids)

			opts := &linodego.ListOptions{PageSize: 25}
			ids, err = tc.list(opts)
			require.NoError(t, err)
			require.Equal(t, testIDs(1, 51), ids)
			require.Equal(t, &linodego.PageOptions{
				Page:    3,
				Pages:   3,
				Results: 51,
			}, opts.PageOptions)

			opts = &linodego.ListOptions{PageSize: 25, PageOptions: &linodego.PageOptions{Page: 2}}
			ids, err = tc.list(opts)
			require.NoError(t, err)
			require.Equal(t, testIDs(26, 50), ids)
			require.Equal(t, &linodego.PageOptions{
				Page:    2,
				Pages:   3,
				Results: 51,
			}, opts.PageOptions)

			opts = &linodego.ListOptions{PageSize: 25, PageOptions: &linodego.PageOptions{Page: math.MaxInt}}
			ids, err = tc.list(opts)
			require.NoError(t, err)
			require.Empty(t, ids)
			require.Equal(t, &linodego.PageOptions{
				Page:    math.MaxInt,
				Pages:   3,
				Results: 51,
			}, opts.PageOptions)

			for _, opts := range []*linodego.ListOptions{{PageSize: 501}, {Filter: `{invalid`}} {
				_, err = tc.list(opts)
				var apiErr *linodego.Error
				require.ErrorAs(t, err, &apiErr)
				require.Equal(t, http.StatusBadRequest, apiErr.Code)
			}
		})
	}

	opts := &linodego.ListOptions{PageSize: 25, PageOptions: &linodego.PageOptions{Page: 2}}
	volumes, err := api.ListInstanceVolumes(t.Context(), 1, opts)
	require.NoError(t, err)
	require.Len(t, volumes, 25)
	volumes[0].Tags[0] = "changed"
	stored, err := api.GetVolume(t.Context(), volumes[0].ID)
	require.NoError(t, err)
	require.Equal(t, []string{"original"}, stored.Tags)
}

func TestListInstanceDisksMissingInstance(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	_, err := api.ListInstanceDisks(t.Context(), 42, nil)
	require.ErrorIs(t, err, errNotFound)
	require.True(t, api.mu.TryLock())
	api.mu.Unlock()
}

func TestMutate(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	api.instances[42] = linodego.Instance{ID: 42, Status: linodego.InstanceBooting}
	api.disks[42] = linodego.InstanceDisk{ID: 42, Status: linodego.DiskNotReady}
	api.diskInstances[42] = 42
	api.volumes[42] = testVolume()

	mutatedInstance, err := api.Mutate(42, func(instance *linodego.Instance) { instance.Status = linodego.InstanceRunning })
	require.NoError(t, err)
	require.Equal(t, linodego.InstanceRunning, mutatedInstance.Status)
	_, err = api.Mutate(42, func(disk *linodego.InstanceDisk) { disk.Status = linodego.DiskReady })
	require.NoError(t, err)
	require.NotNil(t, mutatedInstance.Updated)
	mutatedVolume, err := api.Mutate(42, func(volume *linodego.Volume) {
		volume.Status = linodego.VolumeActive
		volume.Tags[0] = "changed"
	})
	require.NoError(t, err)
	require.Equal(t, linodego.VolumeActive, mutatedVolume.Status)
	require.NotNil(t, mutatedVolume.Updated)
	instance, err := api.GetInstance(t.Context(), 42)
	require.NoError(t, err)
	require.Equal(t, linodego.InstanceRunning, instance.Status)
	volume, err := api.GetVolume(t.Context(), 42)
	require.NoError(t, err)
	require.Equal(t, linodego.VolumeActive, volume.Status)
	require.Equal(t, []string{"changed"}, volume.Tags)
	disks, err := api.ListInstanceDisks(t.Context(), 42, nil)
	require.NoError(t, err)
	require.Len(t, disks, 1)
	require.Equal(t, linodego.DiskReady, disks[0].Status)
}

func TestInstanceConfigOwnership(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	first, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	second, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	config, err := api.Inject(linodego.InstanceConfig{Label: "config"}, WithInstance(first.ID))
	require.NoError(t, err)
	stored, err := api.Get(linodego.InstanceConfig{ID: config.ID})
	require.NoError(t, err)
	require.Equal(t, "config", stored.Label)
	require.Equal(t, first.ID, api.configInstances[config.ID])
	require.NotEqual(t, second.ID, api.configInstances[config.ID])
	require.NoError(t, api.Remove(linodego.InstanceConfig{ID: config.ID}))
	_, err = api.Get(linodego.InstanceConfig{ID: config.ID})
	require.ErrorIs(t, err, errNotFound)
	require.NotContains(t, api.configs, config.ID)
}

func TestConcurrentInstanceConfigMutation(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	const count = 20
	results := make(chan *linodego.InstanceConfig, count)
	for range count {
		go func() {
			config, err := api.Inject(linodego.InstanceConfig{}, WithInstance(instance.ID))
			if err != nil {
				results <- nil
				return
			}
			results <- config
		}()
	}
	ids := map[int]bool{}
	for range count {
		config := <-results
		require.NotNil(t, config)
		require.False(t, ids[config.ID])
		ids[config.ID] = true
		stored, err := api.Get(linodego.InstanceConfig{ID: config.ID})
		require.NoError(t, err)
		require.Equal(t, config.ID, stored.ID)
		api.mu.RLock()
		parent := api.configInstances[config.ID]
		api.mu.RUnlock()
		require.Equal(t, instance.ID, parent)
	}
}

func TestMutateMissingAndNilCallback(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	called := false
	instance, instanceErr := api.Mutate(42, func(*linodego.Instance) { called = true })
	volume, volumeErr := api.Mutate(42, func(*linodego.Volume) { called = true })
	require.Nil(t, instance)
	require.Nil(t, volume)
	for _, err := range []error{instanceErr, volumeErr} {
		var apiErr *linodego.Error
		require.ErrorAs(t, err, &apiErr)
		require.Equal(t, http.StatusNotFound, apiErr.Code)
	}
	require.False(t, called)
	volume, err := api.Mutate[linodego.Volume](42, nil)
	require.Error(t, err)
	require.Nil(t, volume)
}

func TestMutateVolumeCopiesCallbackData(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	api.volumes[42] = testVolume()
	tags := []string{"updated"}
	mutated, err := api.Mutate(42, func(volume *linodego.Volume) {
		volume.Tags = tags
	})
	require.NoError(t, err)
	require.Equal(t, []string{"updated"}, mutated.Tags)
	tags[0] = "changed"
	got, err := api.GetVolume(context.Background(), 42)
	require.NoError(t, err)
	require.Equal(t, []string{"updated"}, got.Tags)
	mutated.Tags[0] = "result changed"
	*mutated.Updated = time.Time{}
	got, err = api.GetVolume(context.Background(), 42)
	require.NoError(t, err)
	require.Equal(t, []string{"updated"}, got.Tags)
	require.False(t, got.Updated.IsZero())
}

func TestConcurrentMutateVolume(t *testing.T) {
	t.Parallel()

	const workers = 10
	const iterations = 100
	api := NewAPI()
	created, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{})
	require.NoError(t, err)
	results := make(chan error, workers)
	for range workers {
		go func() {
			for range iterations {
				if _, err := api.Mutate(created.ID, func(volume *linodego.Volume) {
					volume.Size++
				}); err != nil {
					results <- err
					return
				}
			}
			results <- nil
		}()
	}
	for range workers {
		require.NoError(t, <-results)
	}
	volume, err := api.GetVolume(t.Context(), created.ID)
	require.NoError(t, err)
	require.Equal(t, defaultVolumeSize+workers*iterations, volume.Size)
}

func TestResourceReadOwnership(t *testing.T) {
	t.Parallel()

	t.Run("instance cannot mutate", func(t *testing.T) {
		t.Parallel()

		api := NewAPI()
		api.instances[42] = testInstance()
		mutate := func(instance *linodego.Instance) {
			*instance.Created = time.Time{}
			*instance.Updated = time.Time{}
			instance.Alerts.CPU++
			*instance.Backups.LastSuccessful = time.Time{}
			instance.IPv4[0][0]++
			instance.Specs.Memory++
			instance.Tags[0] = "changed"
			*instance.PlacementGroup.MigratingTo = 4
			instance.Capabilities[0] = "changed"
			instance.Locks[0] = "changed"
		}

		instance, err := api.GetInstance(t.Context(), 42)
		require.NoError(t, err)
		mutate(instance)
		require.Equal(t, testInstance(), api.instances[42])

		instances, err := api.ListInstances(t.Context(), nil)
		require.NoError(t, err)
		require.Len(t, instances, 1)
		mutate(&instances[0])
		require.Equal(t, testInstance(), api.instances[42])
	})

	t.Run("disk", func(t *testing.T) {
		t.Parallel()

		api := NewAPI()
		now := time.Unix(100, 0)
		api.instances[3] = linodego.Instance{ID: 3}
		api.disks[42] = linodego.InstanceDisk{
			ID:      42,
			Created: &now,
			Updated: &now,
		}
		api.diskInstances[42] = 3
		disks, err := api.ListInstanceDisks(t.Context(), 3, nil)
		require.NoError(t, err)
		require.Len(t, disks, 1)
		*disks[0].Created = time.Time{}
		*disks[0].Updated = time.Time{}
		require.Equal(t, time.Unix(100, 0), *api.disks[42].Created)
		require.Equal(t, time.Unix(100, 0), *api.disks[42].Updated)
	})

	t.Run("region", func(t *testing.T) {
		t.Parallel()

		api := NewAPI()
		api.regions["region"] = linodego.Region{
			Capabilities:         []string{"capability"},
			Monitors:             linodego.RegionMonitors{Alerts: []string{"alert"}, Metrics: []string{"metric"}},
			PlacementGroupLimits: &linodego.RegionPlacementGroupLimits{MaximumPGsPerCustomer: 1},
		}
		region, err := api.GetRegion(t.Context(), "region")
		require.NoError(t, err)
		region.Capabilities[0] = "changed"
		region.Monitors.Alerts[0] = "changed"
		region.Monitors.Metrics[0] = "changed"
		region.PlacementGroupLimits.MaximumPGsPerCustomer++
		require.Equal(t, linodego.Region{
			Capabilities:         []string{"capability"},
			Monitors:             linodego.RegionMonitors{Alerts: []string{"alert"}, Metrics: []string{"metric"}},
			PlacementGroupLimits: &linodego.RegionPlacementGroupLimits{MaximumPGsPerCustomer: 1},
		}, api.regions["region"])
	})

	t.Run("volume cannot mutate", func(t *testing.T) {
		t.Parallel()

		api := NewAPI()
		api.volumes[42] = testVolume()
		api.instances[3] = linodego.Instance{ID: 3}
		mutate := func(volume *linodego.Volume) {
			*volume.LinodeID = 4
			volume.Tags[0] = "changed"
			*volume.Created = time.Time{}
			*volume.Updated = time.Time{}
			volume.Locks[0] = "changed"
		}

		volume, err := api.GetVolume(t.Context(), 42)
		require.NoError(t, err)
		mutate(volume)
		require.Equal(t, testVolume(), api.volumes[42])

		volumes, err := api.ListVolumes(t.Context(), nil)
		require.NoError(t, err)
		require.Len(t, volumes, 1)
		mutate(&volumes[0])
		require.Equal(t, testVolume(), api.volumes[42])

		volumes, err = api.ListInstanceVolumes(t.Context(), 3, nil)
		require.NoError(t, err)
		require.Len(t, volumes, 1)
		mutate(&volumes[0])
		require.Equal(t, testVolume(), api.volumes[42])
	})
}

func TestVolumeWriteOwnership(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	region, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	for range 3 {
		_, err = api.Inject(linodego.Instance{Region: region.ID})
		require.NoError(t, err)
	}
	_, err = api.Inject(linodego.InstanceConfig{}, WithInstance(3))
	require.NoError(t, err)
	tags := []string{"created"}
	created, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{LinodeID: 3, Tags: tags})
	require.NoError(t, err)
	tags[0] = "input changed"
	created.Tags[0] = "response changed"
	*created.LinodeID = 4
	*created.Created = time.Time{}

	volume, err := api.GetVolume(t.Context(), created.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"created"}, volume.Tags)
	require.Equal(t, 3, *volume.LinodeID)
	require.False(t, volume.Created.IsZero())

	tags = []string{"updated"}
	updated, err := api.UpdateVolume(t.Context(), created.ID, linodego.VolumeUpdateOptions{Tags: tags})
	require.NoError(t, err)
	tags[0] = "input changed"
	updated.Tags[0] = "response changed"
	*updated.Updated = time.Time{}

	volume, err = api.GetVolume(t.Context(), created.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"updated"}, volume.Tags)
	require.False(t, volume.Updated.IsZero())

	cloned, err := api.CloneVolume(t.Context(), created.ID, linodego.VolumeCloneOptions{Label: "clone"})
	require.NoError(t, err)
	cloned.Tags[0] = "clone changed"
	volume, err = api.GetVolume(t.Context(), cloned.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"updated"}, volume.Tags)
	volume, err = api.GetVolume(t.Context(), created.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"updated"}, volume.Tags)

	require.NoError(t, api.DetachVolume(t.Context(), created.ID))
	instance, err := api.Inject(linodego.Instance{Region: region.ID})
	require.NoError(t, err)
	_, err = api.Inject(linodego.InstanceConfig{}, WithInstance(instance.ID))
	require.NoError(t, err)
	opts := &linodego.VolumeAttachOptions{LinodeID: instance.ID}
	attached, err := api.AttachVolume(t.Context(), created.ID, opts)
	require.NoError(t, err)
	opts.LinodeID = 6
	*attached.LinodeID = 7

	volume, err = api.GetVolume(t.Context(), created.ID)
	require.NoError(t, err)
	require.Equal(t, instance.ID, *volume.LinodeID)
}

func TestReturnedVolumeDoesNotShareConcurrentState(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	created, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{Tags: []string{"original"}})
	require.NoError(t, err)

	var wg sync.WaitGroup
	wg.Go(func() {
		for range 1000 {
			created.Tags[0] = "changed"
		}
	})
	for range 1000 {
		volume, err := api.GetVolume(t.Context(), created.ID)
		require.NoError(t, err)
		require.Equal(t, "original", volume.Tags[0])
	}
	wg.Wait()
}

func TestVolumeIDAllocation(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	api.volumes[2] = linodego.Volume{ID: 2, Label: "existing"}

	first, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{Label: "first"})
	require.NoError(t, err)
	second, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{Label: "second"})
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID)
	require.NotEqual(t, 2, first.ID)
	require.NotEqual(t, 2, second.ID)
	require.NoError(t, api.DeleteVolume(t.Context(), first.ID))

	third, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{Label: "third"})
	require.NoError(t, err)
	require.Greater(t, third.ID, second.ID)
	existing, err := api.GetVolume(t.Context(), 2)
	require.NoError(t, err)
	require.Equal(t, "existing", existing.Label)
	preserved, err := api.GetVolume(t.Context(), second.ID)
	require.NoError(t, err)
	require.Equal(t, "second", preserved.Label)
}

func TestConcurrentVolumeCreates(t *testing.T) {
	t.Parallel()

	const count = 100
	api := NewAPI()
	type result struct {
		volume *linodego.Volume
		err    error
	}
	results := make(chan result, count)
	start := make(chan struct{})
	for i := range count {
		go func() {
			<-start
			volume, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{Label: fmt.Sprint(i)})
			results <- result{volume, err}
		}()
	}
	close(start)

	ids := make(map[int]bool, count)
	for range count {
		result := <-results
		require.NoError(t, result.err)
		require.False(t, ids[result.volume.ID], "duplicate ID %d", result.volume.ID)
		ids[result.volume.ID] = true
		stored, err := api.GetVolume(t.Context(), result.volume.ID)
		require.NoError(t, err)
		require.Equal(t, result.volume.Label, stored.Label)
	}
	volumes, err := api.ListVolumes(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, volumes, count)
}

func TestConcurrentVolumeUpdates(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	region, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	instance, err := api.Inject(linodego.Instance{Region: region.ID})
	require.NoError(t, err)
	_, err = api.Inject(linodego.InstanceConfig{}, WithInstance(instance.ID))
	require.NoError(t, err)
	for index := range 100 {
		volume, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{})
		require.NoError(t, err)
		start := make(chan struct{})
		results := make(chan error, 3)
		go func() {
			<-start
			_, err := api.UpdateVolume(t.Context(), volume.ID, linodego.VolumeUpdateOptions{Label: "updated"})
			results <- err
		}()
		go func() {
			<-start
			results <- api.ResizeVolume(t.Context(), volume.ID, linodego.VolumeResizeOptions{Size: index + 21})
		}()
		go func() {
			<-start
			_, err := api.AttachVolume(t.Context(), volume.ID, &linodego.VolumeAttachOptions{LinodeID: instance.ID})
			results <- err
		}()
		close(start)
		for range 3 {
			require.NoError(t, <-results)
		}

		got, err := api.GetVolume(t.Context(), volume.ID)
		require.NoError(t, err)
		require.Equal(t, "updated", got.Label)
		require.Equal(t, index+21, got.Size)
		require.NotNil(t, got.LinodeID)
		require.Equal(t, instance.ID, *got.LinodeID)
		require.NoError(t, api.DetachVolume(t.Context(), volume.ID))
	}
}

func TestConcurrentVolumeUpdateAndDelete(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	region, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	instance, err := api.Inject(linodego.Instance{Region: region.ID})
	require.NoError(t, err)
	_, err = api.Inject(linodego.InstanceConfig{}, WithInstance(instance.ID))
	require.NoError(t, err)
	for range 100 {
		volume, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{})
		require.NoError(t, err)
		start := make(chan struct{})
		results := make(chan error, 3)
		go func() {
			<-start
			_, err := api.UpdateVolume(t.Context(), volume.ID, linodego.VolumeUpdateOptions{Label: "updated"})
			results <- err
		}()
		go func() {
			<-start
			results <- api.ResizeVolume(t.Context(), volume.ID, linodego.VolumeResizeOptions{Size: 30})
		}()
		go func() {
			<-start
			_, err := api.AttachVolume(t.Context(), volume.ID, &linodego.VolumeAttachOptions{LinodeID: instance.ID})
			results <- err
		}()
		close(start)
		deleteErr := api.DeleteVolume(t.Context(), volume.ID)
		for range 3 {
			if err := <-results; err != nil {
				var apiErr *linodego.Error
				require.ErrorAs(t, err, &apiErr)
				require.Equal(t, http.StatusNotFound, apiErr.Code)
			}
		}

		if deleteErr != nil {
			var apiErr *linodego.Error
			require.ErrorAs(t, deleteErr, &apiErr)
			require.Equal(t, http.StatusBadRequest, apiErr.Code)
			got, err := api.GetVolume(t.Context(), volume.ID)
			require.NoError(t, err)
			require.NotNil(t, got.LinodeID)
			require.Equal(t, instance.ID, *got.LinodeID)
			require.NoError(t, api.DetachVolume(t.Context(), volume.ID))
			require.NoError(t, api.DeleteVolume(t.Context(), volume.ID))
		}
		_, err = api.GetVolume(t.Context(), volume.ID)
		var apiErr *linodego.Error
		require.ErrorAs(t, err, &apiErr)
		require.Equal(t, http.StatusNotFound, apiErr.Code)
	}
}

func TestMissingVolumeMutations(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	_, updateErr := api.UpdateVolume(t.Context(), 42, linodego.VolumeUpdateOptions{Label: "updated"})
	_, attachErr := api.AttachVolume(t.Context(), 42, &linodego.VolumeAttachOptions{LinodeID: instance.ID})
	for _, err := range []error{
		updateErr,
		attachErr,
		api.DetachVolume(t.Context(), 42),
		api.ResizeVolume(t.Context(), 42, linodego.VolumeResizeOptions{Size: 20}),
		api.DeleteVolume(t.Context(), 42),
	} {
		var apiErr *linodego.Error
		require.ErrorAs(t, err, &apiErr)
		require.Equal(t, http.StatusNotFound, apiErr.Code)
	}
}

func TestChildAllocationAndCleanup(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	first, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	second, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	initialDisk, err := api.Inject(linodego.InstanceDisk{Label: "first"}, WithInstance(first.ID))
	require.NoError(t, err)
	initialConfig, err := api.Inject(linodego.InstanceConfig{Label: "first"}, WithInstance(first.ID))
	require.NoError(t, err)
	firstDisk, firstConfig := initialDisk.ID, initialConfig.ID
	disk, err := api.Inject(linodego.InstanceDisk{Label: "second"}, WithInstance(second.ID))
	require.NoError(t, err)
	config, err := api.Inject(linodego.InstanceConfig{Label: "second"}, WithInstance(second.ID))
	require.NoError(t, err)
	require.NotEqual(t, firstDisk, disk.ID)
	require.NotEqual(t, firstConfig, config.ID)
	_, err = api.Mutate(firstConfig, func(c *linodego.InstanceConfig) { c.ID = config.ID })
	require.Error(t, err)
	require.Equal(t, "first", api.configs[firstConfig].Label)
	updated, err := api.Mutate(firstConfig, func(c *linodego.InstanceConfig) { c.Label = "updated" })
	require.NoError(t, err)
	require.Equal(t, "updated", updated.Label)
	_, err = api.Mutate(firstDisk, func(inst *linodego.InstanceDisk) { inst.ID = disk.ID })
	require.Error(t, err)
	require.Equal(t, "first", api.disks[firstDisk].Label)
	require.NoError(t, api.Remove(*first))
	require.NotContains(t, api.disks, firstDisk)
	require.NotContains(t, api.configs, firstConfig)
	require.NotContains(t, api.diskInstances, firstDisk)
	require.NotContains(t, api.configInstances, firstConfig)
	require.Contains(t, api.disks, disk.ID)
	require.Contains(t, api.configs, config.ID)
	require.NoError(t, api.Remove(linodego.InstanceDisk{ID: disk.ID}))
	require.NotContains(t, api.disks, disk.ID)
	require.NotContains(t, api.diskInstances, disk.ID)
	disks, err := api.ListInstanceDisks(t.Context(), second.ID, nil)
	require.NoError(t, err)
	require.Empty(t, disks)
}

func TestExplicitIDsRejected(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	_, err := api.Inject(linodego.Instance{ID: 1})
	require.Error(t, err)
	_, err = api.Inject(linodego.Volume{ID: 1})
	require.Error(t, err)
	_, err = api.Inject(linodego.Region{ID: "us-east"})
	require.Error(t, err)
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	_, err = api.Inject(linodego.InstanceDisk{ID: 1}, WithInstance(instance.ID))
	require.Error(t, err)
	_, err = api.Inject(linodego.InstanceConfig{ID: 1}, WithInstance(instance.ID))
	require.Error(t, err)
	_, err = api.Mutate(instance.ID, func(i *linodego.Instance) { i.ID++ })
	require.Error(t, err)
	_, err = api.GetInstance(t.Context(), instance.ID)
	require.NoError(t, err)
}

func TestAllocationSkipsExistingChildIDs(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	api.instances[1] = linodego.Instance{ID: 1}
	api.disks[1] = linodego.InstanceDisk{ID: 1, Label: "existing"}
	api.configs[1] = linodego.InstanceConfig{ID: 1, Label: "existing"}
	api.diskInstances[1] = 1
	api.configInstances[1] = 1
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	require.NotEqual(t, 1, instance.ID)
	disk, err := api.Inject(linodego.InstanceDisk{}, WithInstance(instance.ID))
	require.NoError(t, err)
	require.NotEqual(t, 1, disk.ID)
	config, err := api.Inject(linodego.InstanceConfig{}, WithInstance(instance.ID))
	require.NoError(t, err)
	require.NotEqual(t, 1, config.ID)
	require.Equal(t, "existing", api.disks[1].Label)
	require.Equal(t, "existing", api.configs[1].Label)
}

func TestConcurrentChildAllocationAcrossInstances(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	first, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	second, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	type result struct {
		parent int
		disk   int
		config int
		err    error
	}
	const count = 60
	results := make(chan result, count)
	for index := range count {
		go func() {
			parent := first.ID
			if index%2 != 0 {
				parent = second.ID
			}
			disk, err := api.Inject(linodego.InstanceDisk{}, WithInstance(parent))
			if err != nil {
				results <- result{err: err}
				return
			}
			config, err := api.Inject(linodego.InstanceConfig{}, WithInstance(parent))
			if err != nil {
				results <- result{err: err}
				return
			}
			results <- result{
				parent: parent,
				disk:   disk.ID,
				config: config.ID,
			}
		}()
	}
	disks, configs := map[int]bool{}, map[int]bool{}
	for range count {
		item := <-results
		require.NoError(t, item.err)
		require.False(t, disks[item.disk])
		disks[item.disk] = true
		require.False(t, configs[item.config])
		configs[item.config] = true
		stored, err := api.Get(linodego.InstanceConfig{ID: item.config})
		require.NoError(t, err)
		require.Equal(t, item.config, stored.ID)
		api.mu.RLock()
		parent := api.configInstances[item.config]
		api.mu.RUnlock()
		require.Equal(t, item.parent, parent)
	}
}

func TestConcurrentInjectedAndCreatedVolumes(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	const count = 60
	type result struct {
		volume *linodego.Volume
		err    error
	}
	results := make(chan result, count)
	for index := range count {
		go func() {
			var volume *linodego.Volume
			var err error
			if index%2 == 0 {
				volume, err = api.Inject(linodego.Volume{Label: fmt.Sprint(index)})
			} else {
				volume, err = createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{Label: fmt.Sprint(index)})
			}
			results <- result{volume, err}
		}()
	}
	ids := map[int]bool{}
	for range count {
		item := <-results
		require.NoError(t, item.err)
		require.False(t, ids[item.volume.ID])
		ids[item.volume.ID] = true
		stored, err := api.GetVolume(t.Context(), item.volume.ID)
		require.NoError(t, err)
		require.Equal(t, item.volume.Label, stored.Label)
	}
}
