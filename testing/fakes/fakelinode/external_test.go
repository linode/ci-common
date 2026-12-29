package fakelinode_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"

	"github.com/linode/ci-common/testing/fakes/fakelinode"
)

func TestInjectAndRemoveResources(t *testing.T) {
	t.Parallel()

	t.Run("instance", func(t *testing.T) {
		t.Parallel()

		api := fakelinode.NewAPI()
		instance, err := api.Inject(linodego.Instance{Label: "instance"})
		require.NoError(t, err)
		_, err = api.Inject(linodego.InstanceDisk{}, fakelinode.WithInstance(instance.ID))
		require.NoError(t, err)
		disks, err := api.ListInstanceDisks(t.Context(), instance.ID, nil)
		require.NoError(t, err)
		require.Len(t, disks, 1)
		require.NotZero(t, disks[0].ID)
		_, err = api.Inject(linodego.Instance{ID: instance.ID})
		require.Error(t, err)
		require.NoError(t, api.Remove(linodego.InstanceDisk{ID: disks[0].ID}))
		require.NoError(t, api.Remove(*instance))
		_, err = api.GetInstance(t.Context(), instance.ID)
		var apiErr *linodego.Error
		require.ErrorAs(t, err, &apiErr)
		require.Equal(t, http.StatusNotFound, apiErr.Code)
	})

	t.Run("volume", func(t *testing.T) {
		t.Parallel()

		api := fakelinode.NewAPI()
		volume, err := api.Inject(linodego.Volume{Label: "volume", Tags: []string{"original"}})
		require.NoError(t, err)
		volume.Tags[0] = "changed"
		stored, err := api.GetVolume(t.Context(), volume.ID)
		require.NoError(t, err)
		require.Equal(t, []string{"original"}, stored.Tags)
		require.NoError(t, api.Remove(*volume))
	})

	t.Run("region", func(t *testing.T) {
		t.Parallel()

		api := fakelinode.NewAPI()
		region, err := api.Inject(linodego.Region{Label: "region"})
		require.NoError(t, err)
		require.NotEmpty(t, region.ID)
		got, err := api.GetRegion(t.Context(), region.ID)
		require.NoError(t, err)
		require.Equal(t, "region", got.Label)
		require.NoError(t, api.Remove(*region))
	})
}

func TestRemoveRetainsFaults(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	volume, err := api.Inject(linodego.Volume{})
	require.NoError(t, err)
	injected := errors.New("injected")
	require.NoError(t, api.InjectFault(fakelinode.FaultRule{
		Operation:  fakelinode.GetVolume,
		ResourceID: &volume.ID,
		Err:        injected,
	}))
	require.NoError(t, api.Remove(*volume))
	_, err = api.GetVolume(t.Context(), volume.ID)
	require.ErrorIs(t, err, injected)
	next, err := api.Inject(linodego.Volume{})
	require.NoError(t, err)
	require.NotEqual(t, volume.ID, next.ID)
	_, err = api.GetVolume(t.Context(), volume.ID)
	require.ErrorIs(t, err, injected)
}

func TestCreateVolumeSkipsInjectedID(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	injected, err := api.Inject(linodego.Volume{Label: "injected"})
	require.NoError(t, err)
	region, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	created, err := api.CreateVolume(t.Context(), linodego.VolumeCreateOptions{Label: "created", Region: region.ID})
	require.NoError(t, err)
	require.NotEqual(t, injected.ID, created.ID)
	stored, err := api.GetVolume(t.Context(), injected.ID)
	require.NoError(t, err)
	require.Equal(t, "injected", stored.Label)
}

func TestMutateFromAnotherPackage(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	region, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	created, err := api.CreateVolume(t.Context(), linodego.VolumeCreateOptions{Label: "created", Region: region.ID})
	require.NoError(t, err)

	mutated, err := api.Mutate(created.ID, func(volume *linodego.Volume) {
		volume.Status = linodego.VolumeActive
	})
	require.NoError(t, err)
	require.Equal(t, linodego.VolumeActive, mutated.Status)
	mutated, err = api.Mutate(created.ID, func(volume *linodego.Volume) {
		volume.Size = 20
	})
	require.NoError(t, err)
	require.Equal(t, 20, mutated.Size)
	got, err := api.GetVolume(t.Context(), created.ID)
	require.NoError(t, err)
	require.Equal(t, linodego.VolumeActive, got.Status)
	require.Equal(t, 20, got.Size)
}

func TestFaultOperationFromAnotherPackage(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	injected := errors.New("injected")
	require.NoError(t, api.InjectFault(fakelinode.FaultRule{
		Operation: fakelinode.GetVolume,
		Err:       injected,
		Times:     1,
	}))
	_, err := api.GetVolume(t.Context(), 1)
	require.ErrorIs(t, err, injected)
}

func TestChildResources(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	_, err := api.Inject(linodego.InstanceDisk{}, fakelinode.WithInstance(99))
	var apiErr *linodego.Error
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusNotFound, apiErr.Code)
	_, err = api.Inject(linodego.InstanceConfig{}, fakelinode.WithInstance(99))
	require.ErrorAs(t, err, &apiErr)
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	disk, err := api.Inject(linodego.InstanceDisk{Label: "disk"}, fakelinode.WithInstance(instance.ID))
	require.NoError(t, err)
	config, err := api.Inject(linodego.InstanceConfig{Label: "config"}, fakelinode.WithInstance(instance.ID))
	require.NoError(t, err)
	changedDisk, err := api.Mutate(disk.ID, func(d *linodego.InstanceDisk) { d.Label = "updated disk" })
	require.NoError(t, err)
	require.Equal(t, "updated disk", changedDisk.Label)
	changedConfig, err := api.Mutate(config.ID, func(c *linodego.InstanceConfig) { c.Label = "updated config" })
	require.NoError(t, err)
	require.Equal(t, "updated config", changedConfig.Label)
	require.NoError(t, api.Remove(*instance))
	_, err = api.Get(linodego.InstanceDisk{ID: disk.ID})
	require.ErrorAs(t, err, &apiErr)
	_, err = api.Get(linodego.InstanceConfig{ID: config.ID})
	require.ErrorAs(t, err, &apiErr)
}

func TestGetResources(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	instance, err := api.Inject(linodego.Instance{Tags: []string{"instance"}})
	require.NoError(t, err)
	disk, err := api.Inject(linodego.InstanceDisk{Label: "disk"}, fakelinode.WithInstance(instance.ID))
	require.NoError(t, err)
	config, err := api.Inject(linodego.InstanceConfig{Devices: &linodego.InstanceConfigDeviceMap{SDA: &linodego.InstanceConfigDevice{DiskID: disk.ID}}}, fakelinode.WithInstance(instance.ID))
	require.NoError(t, err)
	volume, err := api.Inject(linodego.Volume{Tags: []string{"volume"}})
	require.NoError(t, err)
	region, err := api.Inject(linodego.Region{Capabilities: []string{"region"}})
	require.NoError(t, err)
	gotInstance, err := api.Get(linodego.Instance{ID: instance.ID})
	require.NoError(t, err)
	gotInstance.Tags[0] = "changed"
	gotDisk, err := api.Get(linodego.InstanceDisk{ID: disk.ID})
	require.NoError(t, err)
	require.Equal(t, disk.ID, gotDisk.ID)
	gotConfig, err := api.Get(linodego.InstanceConfig{ID: config.ID})
	require.NoError(t, err)
	require.Equal(t, config.ID, gotConfig.ID)
	gotConfig.Devices.SDA.DiskID = 999
	gotVolume, err := api.Get(linodego.Volume{ID: volume.ID})
	require.NoError(t, err)
	gotVolume.Tags[0] = "changed"
	gotRegion, err := api.Get(linodego.Region{ID: region.ID})
	require.NoError(t, err)
	gotRegion.Capabilities[0] = "changed"
	gotInstance, err = api.Get(linodego.Instance{ID: instance.ID})
	require.NoError(t, err)
	require.Equal(t, []string{"instance"}, gotInstance.Tags)
	gotConfig, err = api.Get(linodego.InstanceConfig{ID: config.ID})
	require.NoError(t, err)
	require.Equal(t, disk.ID, gotConfig.Devices.SDA.DiskID)
	gotVolume, err = api.Get(linodego.Volume{ID: volume.ID})
	require.NoError(t, err)
	require.Equal(t, []string{"volume"}, gotVolume.Tags)
	gotRegion, err = api.Get(linodego.Region{ID: region.ID})
	require.NoError(t, err)
	require.Equal(t, []string{"region"}, gotRegion.Capabilities)
}

func TestGetInvalidAndMissingIDs(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	for _, tc := range []struct {
		name     string
		notFound bool
		get      func() error
	}{
		{
			"instance/invalid",
			false,
			func() error { _, err := api.Get(linodego.Instance{}); return err },
		},
		{
			"volume/invalid",
			false,
			func() error { _, err := api.Get(linodego.Volume{ID: -1}); return err },
		},
		{
			"disk/invalid",
			false,
			func() error { _, err := api.Get(linodego.InstanceDisk{}); return err },
		},
		{
			"config/invalid",
			false,
			func() error { _, err := api.Get(linodego.InstanceConfig{}); return err },
		},
		{
			"region/invalid",
			false,
			func() error { _, err := api.Get(linodego.Region{}); return err },
		},
		{
			"instance/missing",
			true,
			func() error { _, err := api.Get(linodego.Instance{ID: 99}); return err },
		},
		{
			"volume/missing",
			true,
			func() error { _, err := api.Get(linodego.Volume{ID: 99}); return err },
		},
		{
			"disk/missing",
			true,
			func() error { _, err := api.Get(linodego.InstanceDisk{ID: 99}); return err },
		},
		{
			"config/missing",
			true,
			func() error { _, err := api.Get(linodego.InstanceConfig{ID: 99}); return err },
		},
		{
			"region/missing",
			true,
			func() error { _, err := api.Get(linodego.Region{ID: "missing"}); return err },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.get()
			require.Error(t, err)
			if tc.notFound {
				var apiErr *linodego.Error
				require.ErrorAs(t, err, &apiErr)
				require.Equal(t, http.StatusNotFound, apiErr.Code)
			}
		})
	}
}

func TestInjectInstanceOptions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		inject   func(*fakelinode.API, int) error
		notFound bool
	}{
		{
			"disk missing option",
			func(api *fakelinode.API, _ int) error { _, err := api.Inject(linodego.InstanceDisk{}); return err },
			false,
		},
		{
			"config missing option",
			func(api *fakelinode.API, _ int) error { _, err := api.Inject(linodego.InstanceConfig{}); return err },
			false,
		},
		{
			"zero instance",
			func(api *fakelinode.API, _ int) error {
				_, err := api.Inject(linodego.InstanceDisk{}, fakelinode.WithInstance(0))
				return err
			},
			false,
		},
		{
			"negative instance",
			func(api *fakelinode.API, _ int) error {
				_, err := api.Inject(linodego.InstanceConfig{}, fakelinode.WithInstance(-1))
				return err
			},
			false,
		},
		{
			"missing instance",
			func(api *fakelinode.API, _ int) error {
				_, err := api.Inject(linodego.InstanceDisk{}, fakelinode.WithInstance(999))
				return err
			},
			true,
		},
		{
			"config missing instance",
			func(api *fakelinode.API, _ int) error {
				_, err := api.Inject(linodego.InstanceConfig{}, fakelinode.WithInstance(999))
				return err
			},
			true,
		},
		{
			"duplicate option",
			func(api *fakelinode.API, id int) error {
				first := fakelinode.WithInstance(id)
				second := fakelinode.WithInstance(id)
				_, err := api.Inject(linodego.InstanceConfig{}, first, second)
				return err
			},
			false,
		},
		{
			"unsupported instance",
			func(api *fakelinode.API, id int) error {
				_, err := api.Inject(linodego.Instance{}, fakelinode.WithInstance(id))
				return err
			},
			false,
		},
		{
			"unsupported volume",
			func(api *fakelinode.API, id int) error {
				_, err := api.Inject(linodego.Volume{}, fakelinode.WithInstance(id))
				return err
			},
			false,
		},
		{
			"unsupported region",
			func(api *fakelinode.API, id int) error {
				_, err := api.Inject(linodego.Region{}, fakelinode.WithInstance(id))
				return err
			},
			false,
		},
		{
			"nil option",
			func(api *fakelinode.API, _ int) error { _, err := api.Inject(linodego.InstanceDisk{}, nil); return err },
			false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := fakelinode.NewAPI()
			instance, err := api.Inject(linodego.Instance{})
			require.NoError(t, err)
			err = tc.inject(api, instance.ID)
			require.Error(t, err)
			if tc.notFound {
				var apiErr *linodego.Error
				require.ErrorAs(t, err, &apiErr)
				require.Equal(t, http.StatusNotFound, apiErr.Code)
			}
			disk, err := api.Inject(linodego.InstanceDisk{}, fakelinode.WithInstance(instance.ID))
			require.NoError(t, err)
			require.Equal(t, 1, disk.ID)
			config, err := api.Inject(linodego.InstanceConfig{}, fakelinode.WithInstance(instance.ID))
			require.NoError(t, err)
			require.Equal(t, 1, config.ID)
		})
	}
}

func TestRemoveInstanceDetachesVolumes(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	region, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	instance, err := api.Inject(linodego.Instance{Label: "original", Region: region.ID})
	require.NoError(t, err)
	other, err := api.Inject(linodego.Instance{Label: "other", Region: region.ID})
	require.NoError(t, err)
	volume, err := api.Inject(linodego.Volume{
		Label:       "volume",
		Region:      region.ID,
		LinodeID:    &instance.ID,
		LinodeLabel: instance.Label,
		IOReady:     true,
	})
	require.NoError(t, err)
	second, err := api.Inject(linodego.Volume{LinodeID: &instance.ID})
	require.NoError(t, err)
	unrelated, err := api.Inject(linodego.Volume{LinodeID: &other.ID})
	require.NoError(t, err)
	config, err := api.Inject(linodego.InstanceConfig{}, fakelinode.WithInstance(instance.ID))
	require.NoError(t, err)
	disk, err := api.Inject(linodego.InstanceDisk{}, fakelinode.WithInstance(instance.ID))
	require.NoError(t, err)
	otherConfig, err := api.Inject(linodego.InstanceConfig{
		Devices: &linodego.InstanceConfigDeviceMap{
			SDA: &linodego.InstanceConfigDevice{VolumeID: volume.ID},
			SDB: &linodego.InstanceConfigDevice{VolumeID: unrelated.ID},
		},
	}, fakelinode.WithInstance(other.ID))
	require.NoError(t, err)

	require.NoError(t, api.Remove(linodego.Instance{ID: instance.ID}))
	for _, id := range []int{volume.ID, second.ID} {
		detached, getErr := api.GetVolume(t.Context(), id)
		require.NoError(t, getErr)
		require.Nil(t, detached.LinodeID)
		require.Empty(t, detached.LinodeLabel)
		require.False(t, detached.IOReady)
		require.NotNil(t, detached.Updated)
	}
	storedConfig, err := api.Get(linodego.InstanceConfig{ID: otherConfig.ID})
	require.NoError(t, err)
	require.Nil(t, storedConfig.Devices.SDA)
	require.Equal(t, unrelated.ID, storedConfig.Devices.SDB.VolumeID)
	stillAttached, err := api.GetVolume(t.Context(), unrelated.ID)
	require.NoError(t, err)
	require.Equal(t, other.ID, *stillAttached.LinodeID)
	_, err = api.Get(linodego.InstanceConfig{ID: config.ID})
	require.Error(t, err)
	_, err = api.Get(linodego.InstanceDisk{ID: disk.ID})
	require.Error(t, err)

	reattached, err := api.AttachVolume(t.Context(), volume.ID, &linodego.VolumeAttachOptions{
		LinodeID: other.ID,
		ConfigID: otherConfig.ID,
	})
	require.NoError(t, err)
	require.Equal(t, other.ID, *reattached.LinodeID)
}
