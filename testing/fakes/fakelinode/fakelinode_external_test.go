package fakelinode_test

import (
	"errors"
	"testing"

	"github.com/linode/linodego/v2"
	"github.com/stretchr/testify/require"

	"github.com/linode/ci-common/testing/fakes/fakelinode"
)

func TestMutateFromAnotherPackage(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()
	created, err := api.CreateVolume(t.Context(), linodego.VolumeCreateOptions{})
	require.NoError(t, err)

	err = api.Mutate(created.ID, func(volume *linodego.Volume) {
		volume.Status = linodego.VolumeActive
	})
	require.NoError(t, err)
	err = api.Mutate(created.ID, func(volume *linodego.Volume) {
		volume.Size = 20
	})
	require.NoError(t, err)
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
