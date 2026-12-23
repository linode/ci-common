package fakelinode

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"
)

func TestInstanceVolumeLimitAcrossAttachments(t *testing.T) {
	t.Parallel()

	for _, existingPersistent := range []bool{false, true} {
		for _, newPersistent := range []bool{false, true} {
			for _, create := range []bool{false, true} {
				for _, existingCount := range []int{7, 8} {
					name := fmt.Sprintf("existing-persistent=%t/new-persistent=%t/create=%t/count=%d", existingPersistent, newPersistent, create, existingCount)
					t.Run(name, func(t *testing.T) {
						t.Parallel()
						checkInstanceVolumeLimit(t, existingPersistent, newPersistent, create, existingCount)
					})
				}
			}
		}
	}
}

func checkInstanceVolumeLimit(t *testing.T, existingPersistent, newPersistent, create bool, existingCount int) {
	t.Helper()
	api := NewAPI()
	region, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	instance, err := api.Inject(linodego.Instance{Region: region.ID, Status: linodego.InstanceRunning})
	require.NoError(t, err)
	firstConfig, err := api.Inject(linodego.InstanceConfig{}, WithInstance(instance.ID))
	require.NoError(t, err)
	targetConfig, err := api.Inject(linodego.InstanceConfig{}, WithInstance(instance.ID))
	require.NoError(t, err)
	for range existingCount {
		volume, injectErr := api.Inject(linodego.Volume{Region: region.ID})
		require.NoError(t, injectErr)
		opts := &linodego.VolumeAttachOptions{LinodeID: instance.ID, PersistAcrossBoots: new(existingPersistent)}
		if existingPersistent {
			opts.ConfigID = firstConfig.ID
		}
		_, attachErr := api.AttachVolume(t.Context(), volume.ID, opts)
		require.NoError(t, attachErr)
	}

	before, err := api.Get(linodego.InstanceConfig{ID: targetConfig.ID})
	require.NoError(t, err)
	configID := 0
	if newPersistent {
		configID = targetConfig.ID
	}
	var candidate *linodego.Volume
	if create {
		candidate, err = api.CreateVolume(t.Context(), linodego.VolumeCreateOptions{
			Label:              "candidate",
			Region:             region.ID,
			LinodeID:           instance.ID,
			ConfigID:           configID,
			PersistAcrossBoots: new(newPersistent),
		})
	} else {
		candidate, err = api.Inject(linodego.Volume{Region: region.ID})
		require.NoError(t, err)
		_, err = api.AttachVolume(t.Context(), candidate.ID, &linodego.VolumeAttachOptions{
			LinodeID:           instance.ID,
			ConfigID:           configID,
			PersistAcrossBoots: new(newPersistent),
		})
	}
	if existingCount < 8 {
		require.NoError(t, err)
		attached, listErr := api.ListInstanceVolumes(t.Context(), instance.ID, nil)
		require.NoError(t, listErr)
		require.Len(t, attached, existingCount+1)
		return
	}
	var apiErr *linodego.Error
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusBadRequest, apiErr.Code)
	after, err := api.Get(linodego.InstanceConfig{ID: targetConfig.ID})
	require.NoError(t, err)
	require.Equal(t, before, after)
	attached, err := api.ListInstanceVolumes(t.Context(), instance.ID, nil)
	require.NoError(t, err)
	require.Len(t, attached, existingCount)
	all, err := api.ListVolumes(t.Context(), nil)
	require.NoError(t, err)
	if create {
		require.Len(t, all, existingCount)
	} else {
		require.Len(t, all, existingCount+1)
	}
	if !create {
		stored, getErr := api.GetVolume(t.Context(), candidate.ID)
		require.NoError(t, getErr)
		require.Nil(t, stored.LinodeID)
	}
}
