package fakelinode

import (
	"net/http"
	"testing"
	"time"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"
)

func TestCreateVolumeAPIDefaultsAndTransitions(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	region, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	volume, err := api.CreateVolume(t.Context(), linodego.VolumeCreateOptions{Label: "test-volume", Region: region.ID})
	require.NoError(t, err)
	require.Equal(t, 20, volume.Size)
	require.Equal(t, "enabled", volume.Encryption)
	require.Equal(t, "/dev/disk/by-id/scsi-0Linode_Volume_test-volume", volume.FilesystemPath)
	require.Equal(t, linodego.VolumeStatus("creating"), volume.Status)
	require.Eventually(t, func() bool {
		stored, err := api.GetVolume(t.Context(), volume.ID)
		return err == nil && stored.Status == linodego.VolumeActive
	}, time.Second, time.Millisecond)
	updated, err := api.UpdateVolume(t.Context(), volume.ID, linodego.VolumeUpdateOptions{Label: "renamed"})
	require.NoError(t, err)
	require.Equal(t, "/dev/disk/by-id/scsi-0Linode_Volume_renamed", updated.FilesystemPath)
	require.NoError(t, api.ResizeVolume(t.Context(), volume.ID, linodego.VolumeResizeOptions{Size: 30}))
	resized, err := api.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Equal(t, linodego.VolumeStatus("resizing"), resized.Status)
	require.Eventually(t, func() bool {
		stored, err := api.GetVolume(t.Context(), volume.ID)
		return err == nil && stored.Status == linodego.VolumeActive
	}, time.Second, time.Millisecond)
}

func TestCreateVolumeRejectsInvalidOptions(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		options func(string) linodego.VolumeCreateOptions
	}{
		{"missing label", func(region string) linodego.VolumeCreateOptions { return linodego.VolumeCreateOptions{Region: region} }},
		{"invalid label", func(region string) linodego.VolumeCreateOptions {
			return linodego.VolumeCreateOptions{Label: "a--b", Region: region}
		}},
		{"missing region", func(string) linodego.VolumeCreateOptions { return linodego.VolumeCreateOptions{Label: "valid"} }},
		{"missing instance", func(string) linodego.VolumeCreateOptions {
			return linodego.VolumeCreateOptions{Label: "valid", LinodeID: 999}
		}},
		{"config without instance", func(region string) linodego.VolumeCreateOptions {
			return linodego.VolumeCreateOptions{
				Label:    "valid",
				Region:   region,
				ConfigID: 1,
			}
		}},
		{"size too small", func(region string) linodego.VolumeCreateOptions {
			return linodego.VolumeCreateOptions{
				Label:  "valid",
				Region: region,
				Size:   9,
			}
		}},
		{"size too large", func(region string) linodego.VolumeCreateOptions {
			return linodego.VolumeCreateOptions{
				Label:  "valid",
				Region: region,
				Size:   10241,
			}
		}},
		{"invalid encryption", func(region string) linodego.VolumeCreateOptions {
			return linodego.VolumeCreateOptions{
				Label:      "valid",
				Region:     region,
				Encryption: "unknown",
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := NewAPI()
			region, err := api.Inject(linodego.Region{})
			require.NoError(t, err)
			_, err = api.CreateVolume(t.Context(), tc.options(region.ID))
			var apiErr *linodego.Error
			require.ErrorAs(t, err, &apiErr)
			require.Equal(t, http.StatusBadRequest, apiErr.Code)
			volumes, err := api.ListVolumes(t.Context(), nil)
			require.NoError(t, err)
			require.Empty(t, volumes)
		})
	}
}

func TestAttachmentConfigurationAndMetadata(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	instance, err := api.Inject(linodego.Instance{
		Region: "region",
		Label:  "instance",
		Status: linodego.InstanceRunning,
	})
	require.NoError(t, err)
	other, err := api.Inject(linodego.Instance{Region: "other"})
	require.NoError(t, err)
	config, err := api.Inject(linodego.InstanceConfig{}, WithInstance(instance.ID))
	require.NoError(t, err)
	volume, err := api.Inject(linodego.Volume{
		Label:  "test-volume",
		Region: "region",
		Status: linodego.VolumeActive,
	})
	require.NoError(t, err)
	_, err = api.AttachVolume(t.Context(), volume.ID, &linodego.VolumeAttachOptions{LinodeID: other.ID})
	require.Error(t, err)
	_, err = api.AttachVolume(t.Context(), volume.ID, &linodego.VolumeAttachOptions{
		LinodeID:           instance.ID,
		ConfigID:           config.ID,
		PersistAcrossBoots: new(false),
	})
	require.Error(t, err)
	stored, err := api.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Nil(t, stored.LinodeID)
	attached, err := api.AttachVolume(t.Context(), volume.ID, &linodego.VolumeAttachOptions{LinodeID: instance.ID, ConfigID: config.ID})
	require.NoError(t, err)
	require.Equal(t, instance.Label, attached.LinodeLabel)
	profile, err := api.Get(linodego.InstanceConfig{ID: config.ID})
	require.NoError(t, err)
	require.Equal(t, volume.ID, profile.Devices.SDA.VolumeID)
	require.Eventually(t, func() bool {
		current, err := api.GetVolume(t.Context(), volume.ID)
		return err == nil && current.IOReady
	}, time.Second, time.Millisecond)
	require.NoError(t, api.DetachVolume(t.Context(), volume.ID))
	stored, err = api.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Nil(t, stored.LinodeID)
	require.Empty(t, stored.LinodeLabel)
	require.False(t, stored.IOReady)
	profile, err = api.Get(linodego.InstanceConfig{ID: config.ID})
	require.NoError(t, err)
	require.Nil(t, profile.Devices.SDA)
}

func TestVolumeStatusAndLockValidation(t *testing.T) {
	t.Parallel()
	for _, status := range []linodego.VolumeStatus{"creating", "resizing", "key_rotating"} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			api := NewAPI()
			volume, err := api.Inject(linodego.Volume{
				Label:  "test-volume",
				Status: status,
				Size:   20,
			})
			require.NoError(t, err)
			_, err = api.CloneVolume(t.Context(), volume.ID, linodego.VolumeCloneOptions{Label: "clone"})
			require.Error(t, err)
			require.Error(t, api.ResizeVolume(t.Context(), volume.ID, linodego.VolumeResizeOptions{Size: 30}))
			if status == "key_rotating" {
				require.Error(t, api.DeleteVolume(t.Context(), volume.ID))
			}
		})
	}
	t.Run("locked", func(t *testing.T) {
		t.Parallel()
		api := NewAPI()
		volume, err := api.Inject(linodego.Volume{Locks: []linodego.LockType{"cannot_delete"}})
		require.NoError(t, err)
		require.Error(t, api.DeleteVolume(t.Context(), volume.ID))
	})
}

func TestListVolumeFiltering(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	for _, volume := range []linodego.Volume{{Label: "alpha", Size: 10}, {Label: "beta", Size: 20}, {Label: "gamma", Size: 30}} {
		_, err := api.Inject(volume)
		require.NoError(t, err)
	}
	volumes, err := api.ListVolumes(t.Context(), &linodego.ListOptions{Filter: `{"size":{"+gte":20},"+order_by":"size","+order":"desc"}`})
	require.NoError(t, err)
	require.Len(t, volumes, 2)
	require.Equal(t, "gamma", volumes[0].Label)
	require.Equal(t, "beta", volumes[1].Label)
	_, err = api.ListVolumes(t.Context(), &linodego.ListOptions{PageSize: 1})
	require.Error(t, err)
	_, err = api.ListInstanceVolumes(t.Context(), 999, nil)
	require.ErrorIs(t, err, errNotFound)
}
