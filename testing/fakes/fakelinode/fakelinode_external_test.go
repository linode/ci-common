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

	t.Run("instance", func(t *testing.T) {
		disk := linodego.InstanceDisk{ID: 1}
		instance := fakelinode.Instance{
			ID:    42,
			Label: "instance",
			Disks: map[int]linodego.InstanceDisk{1: disk},
		}
		require.NoError(t, api.Inject(instance))

		gotInstance, err := api.GetInstance(t.Context(), instance.ID)
		require.NoError(t, err)
		require.Equal(t, instance.Label, gotInstance.Label)

		disks, err := api.ListInstanceDisks(t.Context(), instance.ID, nil)
		require.NoError(t, err)
		require.Len(t, disks, 1)
		require.Equal(t, disk.ID, disks[0].ID)

		require.Error(t, api.Inject(fakelinode.Instance{ID: instance.ID, Label: "duplicate"}))

		_, err = api.Mutate(instance.ID, func(inst *fakelinode.Instance) {
			inst.Disks = map[int]linodego.InstanceDisk{}
		})
		require.NoError(t, err)
		disks, err = api.ListInstanceDisks(t.Context(), instance.ID, nil)
		require.NoError(t, err)
		require.Empty(t, disks)

		require.NoError(t, api.Remove(fakelinode.Instance{ID: instance.ID}))
		_, err = api.GetInstance(t.Context(), instance.ID)
		var apiErr *linodego.Error
		require.ErrorAs(t, err, &apiErr)
		require.Equal(t, http.StatusNotFound, apiErr.Code)

		require.ErrorAs(t, api.Remove(instance), &apiErr)
	})

	t.Run("volume", func(t *testing.T) {
		volume := linodego.Volume{ID: 42, Label: "volume", Tags: []string{"original"}}
		require.NoError(t, api.Inject(volume))

		volume.Tags[0] = "changed"
		gotVolume, err := api.GetVolume(t.Context(), volume.ID)
		require.NoError(t, err)
		require.Equal(t, []string{"original"}, gotVolume.Tags)

		_, err = api.GetVolume(t.Context(), volume.ID)
		require.NoError(t, err)

		require.NoError(t, api.Remove(linodego.Volume{ID: volume.ID}))
		_, err = api.GetVolume(t.Context(), volume.ID)
		var apiErr *linodego.Error
		require.ErrorAs(t, err, &apiErr)
		require.Equal(t, http.StatusNotFound, apiErr.Code)

		require.ErrorAs(t, api.Remove(volume), &apiErr)
	})

	t.Run("region", func(t *testing.T) {
		region := linodego.Region{ID: "region", Label: "region"}
		require.NoError(t, api.Inject(region))

		gotRegion, err := api.GetRegion(t.Context(), region.ID)
		require.NoError(t, err)
		require.Equal(t, region.Label, gotRegion.Label)

		require.NoError(t, api.Remove(linodego.Region{ID: region.ID}))
		_, err = api.GetRegion(t.Context(), region.ID)
		var apiErr *linodego.Error
		require.ErrorAs(t, err, &apiErr)
		require.Equal(t, http.StatusNotFound, apiErr.Code)

		require.ErrorAs(t, api.Remove(region), &apiErr)
	})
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
