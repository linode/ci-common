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

	api := fakelinode.NewAPI()
	instance := linodego.Instance{ID: 42, Label: "instance"}
	volume := linodego.Volume{ID: 42, Label: "volume", Tags: []string{"original"}}
	disk := fakelinode.InstanceDisk{InstanceDisk: linodego.InstanceDisk{ID: 42}, InstanceID: instance.ID}
	region := linodego.Region{ID: "region", Label: "region"}
	require.NoError(t, api.Inject(instance))
	require.NoError(t, api.Inject(volume))
	require.NoError(t, api.Inject(disk))
	require.NoError(t, api.Inject(region))

	volume.Tags[0] = "changed"
	gotVolume, err := api.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"original"}, gotVolume.Tags)
	gotInstance, err := api.GetInstance(t.Context(), instance.ID)
	require.NoError(t, err)
	require.Equal(t, instance.Label, gotInstance.Label)
	disks, err := api.ListInstanceDisks(t.Context(), instance.ID, nil)
	require.NoError(t, err)
	require.Len(t, disks, 1)
	require.Equal(t, disk.ID, disks[0].ID)
	gotRegion, err := api.GetRegion(t.Context(), region.ID)
	require.NoError(t, err)
	require.Equal(t, region.Label, gotRegion.Label)

	require.Error(t, api.Inject(linodego.Instance{ID: instance.ID, Label: "duplicate"}))
	gotInstance, err = api.GetInstance(t.Context(), instance.ID)
	require.NoError(t, err)
	require.Equal(t, instance.Label, gotInstance.Label)

	require.NoError(t, api.Remove(linodego.Instance{ID: instance.ID}))
	_, err = api.GetInstance(t.Context(), instance.ID)
	var apiErr *linodego.Error
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusNotFound, apiErr.Code)
	_, err = api.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.NoError(t, api.Remove(linodego.Volume{ID: volume.ID}))
	require.NoError(t, api.Remove(fakelinode.InstanceDisk{InstanceDisk: linodego.InstanceDisk{ID: disk.ID}}))
	require.NoError(t, api.Remove(linodego.Region{ID: region.ID}))
	_, err = api.GetVolume(t.Context(), volume.ID)
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusNotFound, apiErr.Code)
	disks, err = api.ListInstanceDisks(t.Context(), instance.ID, nil)
	require.NoError(t, err)
	require.Empty(t, disks)
	_, err = api.GetRegion(t.Context(), region.ID)
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusNotFound, apiErr.Code)
	for _, err := range []error{
		api.Remove(instance), api.Remove(volume), api.Remove(disk), api.Remove(region),
	} {
		require.ErrorAs(t, err, &apiErr)
		require.Equal(t, http.StatusNotFound, apiErr.Code)
	}
}

func TestRemoveRetainsFaults(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	volume := linodego.Volume{ID: 1}
	require.NoError(t, api.Inject(volume))
	injected := errors.New("injected")
	require.NoError(t, api.InjectFault(fakelinode.FaultRule{
		Operation: fakelinode.GetVolume, ResourceID: &volume.ID, Err: injected,
	}))
	require.NoError(t, api.Remove(volume))
	_, err := api.GetVolume(t.Context(), volume.ID)
	require.ErrorIs(t, err, injected)
	require.NoError(t, api.Inject(volume))
	_, err = api.GetVolume(t.Context(), volume.ID)
	require.ErrorIs(t, err, injected)
}

func TestCreateVolumeSkipsInjectedID(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	require.NoError(t, api.Inject(linodego.Volume{ID: 1, Label: "injected"}))
	created, err := api.CreateVolume(t.Context(), linodego.VolumeCreateOptions{})
	require.NoError(t, err)
	require.NotEqual(t, 1, created.ID)
	injected, err := api.GetVolume(t.Context(), 1)
	require.NoError(t, err)
	require.Equal(t, "injected", injected.Label)
}

func TestMutateFromAnotherPackage(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	created, err := api.CreateVolume(t.Context(), linodego.VolumeCreateOptions{})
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
	require.NoError(t, api.InjectFault(fakelinode.FaultRule{Operation: fakelinode.GetVolume, Err: injected, Times: 1}))
	_, err := api.GetVolume(t.Context(), 1)
	require.ErrorIs(t, err, injected)
}
