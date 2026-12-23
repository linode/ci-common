package fakelinode

import (
	"net"
	"testing"
	"time"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"
)

func TestInstanceInputAndMutationIsolation(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	input := testInstance()
	input.ID = 0
	input.Alerts.SystemAlerts = []int{1}
	input.Alerts.UserAlerts = []int{2}
	input.IPv4 = []net.IP{{
		1,
		2,
		3,
		4,
	}}
	instance, err := api.Inject(input)
	require.NoError(t, err)
	created := *instance.Created
	input.Alerts.SystemAlerts[0] = 9
	instance.Alerts.UserAlerts[0] = 9
	instance.IPv4[0][0] = 9
	stored, err := api.GetInstance(t.Context(), instance.ID)
	require.NoError(t, err)
	require.Equal(t, []int{1}, stored.Alerts.SystemAlerts)
	require.Equal(t, []int{2}, stored.Alerts.UserAlerts)
	require.Equal(t, byte(1), stored.IPv4[0][0])

	external := []string{"callback"}
	mutated, err := api.Mutate(instance.ID, func(value *linodego.Instance) {
		value.Tags = external
		value.Alerts.SystemAlerts[0] = 3
		*value.Created = time.Time{}
	})
	require.NoError(t, err)
	require.Equal(t, created, *mutated.Created)
	external[0] = "outside"
	mutated.Alerts.SystemAlerts[0] = 4
	*mutated.Created = time.Time{}
	stored, err = api.GetInstance(t.Context(), instance.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"callback"}, stored.Tags)
	require.Equal(t, []int{3}, stored.Alerts.SystemAlerts)
	require.Equal(t, created, *stored.Created)

	require.PanicsWithValue(t, "panic", func() {
		_, _ = api.Mutate(instance.ID, func(value *linodego.Instance) {
			value.Tags[0] = "panic"
			value.Alerts.SystemAlerts[0] = 99
			panic("panic")
		})
	})
	stored, err = api.GetInstance(t.Context(), instance.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"callback"}, stored.Tags)
	require.Equal(t, []int{3}, stored.Alerts.SystemAlerts)
}

func TestChildAndRegionIsolation(t *testing.T) {
	t.Parallel()

	t.Run("disk", func(t *testing.T) {
		t.Parallel()

		api := NewAPI()
		instance, err := api.Inject(linodego.Instance{})
		require.NoError(t, err)
		now := time.Unix(100, 0)
		disk, err := api.Inject(linodego.InstanceDisk{Created: &now, Updated: &now}, WithInstance(instance.ID))
		require.NoError(t, err)
		*disk.Created = time.Time{}
		disks, err := api.ListInstanceDisks(t.Context(), instance.ID, nil)
		require.NoError(t, err)
		require.Equal(t, time.Unix(100, 0), *disks[0].Created)
		require.Panics(t, func() {
			_, _ = api.Mutate(disk.ID, func(d *linodego.InstanceDisk) { *d.Updated = time.Time{}; panic("disk") })
		})
		disks, err = api.ListInstanceDisks(t.Context(), instance.ID, nil)
		require.NoError(t, err)
		require.Equal(t, time.Unix(100, 0), *disks[0].Updated)
	})

	t.Run("config", func(t *testing.T) {
		t.Parallel()

		api := NewAPI()
		instance, err := api.Inject(linodego.Instance{})
		require.NoError(t, err)

		now := time.Unix(100, 0)
		nat := "192.0.2.1"
		input := linodego.InstanceConfig{
			Created: &now,
			InitRD:  new(7),
			Helpers: &linodego.InstanceConfigHelpers{Distro: true},
			Devices: &linodego.InstanceConfigDeviceMap{SDA: &linodego.InstanceConfigDevice{DiskID: 1}, SDBL: &linodego.InstanceConfigDevice{DiskID: 2}},
			Interfaces: []linodego.InstanceConfigInterface{{
				VPCID:    new(3),
				SubnetID: new(4),
				IPv4:     &linodego.VPCIPv4{NAT1To1: &nat},
				IPv6: &linodego.InstanceConfigInterfaceIPv6{
					SLAAC:    []linodego.InstanceConfigInterfaceIPv6SLAAC{{Address: "a"}},
					Ranges:   []linodego.InstanceConfigInterfaceIPv6Range{{Range: "b"}},
					IsPublic: new(true),
				},
				IPRanges: []string{"c"},
			}},
		}
		config, err := api.Inject(input, WithInstance(instance.ID))
		require.NoError(t, err)
		input.Devices.SDA.DiskID = 9
		*input.InitRD = 9
		input.Helpers.Distro = false
		*input.Interfaces[0].VPCID = 9
		*input.Interfaces[0].SubnetID = 9
		*config.Interfaces[0].IPv4.NAT1To1 = "changed"
		config.Interfaces[0].IPv6.SLAAC[0].Address = "changed"
		*config.Interfaces[0].IPv6.IsPublic = false
		snapshot, err := api.Mutate(config.ID, func(mutatedConfig *linodego.InstanceConfig) {
			require.Equal(t, 1, mutatedConfig.Devices.SDA.DiskID)
			require.Equal(t, 7, *mutatedConfig.InitRD)
			require.True(t, mutatedConfig.Helpers.Distro)
			require.Equal(t, 3, *mutatedConfig.Interfaces[0].VPCID)
			require.Equal(t, 4, *mutatedConfig.Interfaces[0].SubnetID)
			require.True(t, *mutatedConfig.Interfaces[0].IPv6.IsPublic)
			require.Equal(t, "192.0.2.1", *mutatedConfig.Interfaces[0].IPv4.NAT1To1)
			require.Equal(t, "a", mutatedConfig.Interfaces[0].IPv6.SLAAC[0].Address)
			mutatedConfig.Devices.SDBL.DiskID = 5
			mutatedConfig.Interfaces[0].IPv6.Ranges[0].Range = "updated"
			*mutatedConfig.Created = time.Time{}
		})
		require.NoError(t, err)
		require.Equal(t, time.Unix(100, 0), *snapshot.Created)
		snapshot.Devices.SDBL.DiskID = 99
		snapshot.Interfaces[0].IPv6.Ranges[0].Range = "changed"
		require.Panics(t, func() {
			_, _ = api.Mutate(config.ID, func(c *linodego.InstanceConfig) { c.Interfaces[0].IPRanges[0] = "panic"; panic("config") })
		})
		_, err = api.Mutate(config.ID, func(c *linodego.InstanceConfig) {
			require.Equal(t, 5, c.Devices.SDBL.DiskID)
			require.Equal(t, "updated", c.Interfaces[0].IPv6.Ranges[0].Range)
			require.Equal(t, "c", c.Interfaces[0].IPRanges[0])
			require.Equal(t, time.Unix(100, 0), *c.Created)
		})
		require.NoError(t, err)
	})

	t.Run("region", func(t *testing.T) {
		t.Parallel()

		api := NewAPI()

		regionInput := linodego.Region{
			Capabilities:         []string{"cap"},
			Monitors:             linodego.RegionMonitors{Alerts: []string{"alert"}, Metrics: []string{"metric"}},
			PlacementGroupLimits: &linodego.RegionPlacementGroupLimits{MaximumPGsPerCustomer: 1},
		}
		region, err := api.Inject(regionInput)
		require.NoError(t, err)
		regionInput.Capabilities[0] = "changed"
		region.Monitors.Alerts[0] = "changed"
		read, err := api.GetRegion(t.Context(), region.ID)
		require.NoError(t, err)
		read.Monitors.Metrics[0] = "changed"
		read.PlacementGroupLimits.MaximumPGsPerCustomer = 2
		got, err := api.GetRegion(t.Context(), region.ID)
		require.NoError(t, err)
		require.Equal(t, []string{"cap"}, got.Capabilities)
		require.Equal(t, []string{"alert"}, got.Monitors.Alerts)
		require.Equal(t, []string{"metric"}, got.Monitors.Metrics)
		require.Equal(t, 1, got.PlacementGroupLimits.MaximumPGsPerCustomer)
	})
}

func TestTimestampsFollowLockAcquisition(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	created := *instance.Created
	api.mu.Lock()
	started := make(chan struct{})
	result := make(chan *linodego.Instance, 1)
	errs := make(chan error, 1)
	go func() {
		close(started)
		value, err := api.Mutate(instance.ID, func(value *linodego.Instance) { value.Created = nil })
		result <- value
		errs <- err
	}()
	<-started
	barrier := time.Now()
	api.mu.Unlock()
	value := <-result
	require.NoError(t, <-errs)
	require.Equal(t, created, *value.Created)
	require.False(t, value.Updated.Before(barrier))

	api.mu.Lock()
	started = make(chan struct{})
	volumes := make(chan *linodego.Volume, 1)
	go func() {
		close(started)
		volume, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{})
		volumes <- volume
		errs <- err
	}()
	<-started
	barrier = time.Now()
	api.mu.Unlock()
	volume := <-volumes
	require.NoError(t, <-errs)
	require.False(t, volume.Created.Before(barrier))
	original := *volume.Created
	volume, err = api.Mutate(volume.ID, func(v *linodego.Volume) { v.Created = nil })
	require.NoError(t, err)
	require.Equal(t, original, *volume.Created)
}
