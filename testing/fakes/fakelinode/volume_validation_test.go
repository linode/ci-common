package fakelinode

import (
	"net/http"
	"testing"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"
)

func TestAttachVolumeValidation(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name            string
		options         func(int) *linodego.VolumeAttachOptions
		missingVolume   bool
		alreadyAttached bool
		code            int
	}{
		{
			"nil options",
			func(int) *linodego.VolumeAttachOptions { return nil },
			false,
			false,
			http.StatusBadRequest,
		},
		{
			"missing instance",
			func(int) *linodego.VolumeAttachOptions { return &linodego.VolumeAttachOptions{LinodeID: 999} },
			false,
			false,
			http.StatusBadRequest,
		},
		{
			"zero instance",
			func(int) *linodego.VolumeAttachOptions { return &linodego.VolumeAttachOptions{} },
			false,
			false,
			http.StatusBadRequest,
		},
		{
			"missing instance and volume",
			func(int) *linodego.VolumeAttachOptions { return &linodego.VolumeAttachOptions{LinodeID: 999} },
			true,
			false,
			http.StatusBadRequest,
		},
		{
			"missing volume",
			func(id int) *linodego.VolumeAttachOptions { return &linodego.VolumeAttachOptions{LinodeID: id} },
			true,
			false,
			http.StatusNotFound,
		},
		{
			"already attached",
			func(id int) *linodego.VolumeAttachOptions { return &linodego.VolumeAttachOptions{LinodeID: id} },
			false,
			true,
			http.StatusBadRequest,
		},
		{
			"valid instance",
			func(id int) *linodego.VolumeAttachOptions { return &linodego.VolumeAttachOptions{LinodeID: id} },
			false,
			false,
			http.StatusOK,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := NewAPI()
			instance, err := api.Inject(linodego.Instance{})
			require.NoError(t, err)
			_, err = api.Inject(linodego.InstanceConfig{}, WithInstance(instance.ID))
			require.NoError(t, err)
			vol := linodego.Volume{Label: "original", Tags: []string{"tag"}}
			if tc.alreadyAttached {
				vol.LinodeID = &instance.ID
			}
			volume, err := api.Inject(vol)
			require.NoError(t, err)
			id := volume.ID
			if tc.missingVolume {
				id += 100
			}
			result, err := api.AttachVolume(t.Context(), id, tc.options(instance.ID))
			if tc.code == http.StatusOK {
				require.NoError(t, err)
				require.Equal(t, instance.ID, *result.LinodeID)
			} else {
				require.Nil(t, result)
				var apiErr *linodego.Error
				require.ErrorAs(t, err, &apiErr)
				require.Equal(t, tc.code, apiErr.Code)
			}
			stored, err := api.GetVolume(t.Context(), volume.ID)
			require.NoError(t, err)
			if tc.code == http.StatusOK {
				require.Equal(t, instance.ID, *stored.LinodeID)
			} else {
				require.Equal(t, *volume, *stored)
			}
		})
	}
}

func TestDeleteAttachedVolume(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		status    linodego.InstanceStatus
		wantError bool
	}{
		{"running", linodego.InstanceRunning, false},
		{"migrating", linodego.InstanceMigrating, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := NewAPI()
			instance, err := api.Inject(linodego.Instance{Status: tc.status})
			require.NoError(t, err)
			volume, err := api.Inject(linodego.Volume{Label: "attached", LinodeID: &instance.ID})
			require.NoError(t, err)
			config, err := api.Inject(linodego.InstanceConfig{Devices: &linodego.InstanceConfigDeviceMap{
				SDA: &linodego.InstanceConfigDevice{VolumeID: volume.ID},
			}}, WithInstance(instance.ID))
			require.NoError(t, err)

			err = api.DeleteVolume(t.Context(), volume.ID)
			storedConfig, getErr := api.Get(linodego.InstanceConfig{ID: config.ID})
			require.NoError(t, getErr)
			if tc.wantError {
				var apiErr *linodego.Error
				require.ErrorAs(t, err, &apiErr)
				require.Equal(t, http.StatusBadRequest, apiErr.Code)
				require.Equal(t, volume.ID, storedConfig.Devices.SDA.VolumeID)
				_, err = api.GetVolume(t.Context(), volume.ID)
				require.NoError(t, err)
				return
			}
			require.NoError(t, err)
			require.Nil(t, storedConfig.Devices.SDA)
			_, err = api.GetVolume(t.Context(), volume.ID)
			require.ErrorIs(t, err, errNotFound)
		})
	}
}

func TestDetachVolumeIsIdempotent(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	volume, err := api.Inject(linodego.Volume{Label: "attached", LinodeID: &instance.ID})
	require.NoError(t, err)
	require.NoError(t, api.DetachVolume(t.Context(), volume.ID))
	stored, err := api.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Nil(t, stored.LinodeID)
	require.Equal(t, volume.Label, stored.Label)
	require.NoError(t, api.DetachVolume(t.Context(), volume.ID))
	again, err := api.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Equal(t, *stored, *again)
	require.NoError(t, api.DeleteVolume(t.Context(), volume.ID))
	require.ErrorIs(t, api.DetachVolume(t.Context(), volume.ID), errNotFound)
}

func TestResizeVolumeRequiresIncrease(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		size    int
		success bool
	}{
		{
			"negative",
			-1,
			false,
		}, {
			"zero",
			0,
			false,
		}, {
			"smaller",
			9,
			false,
		}, {
			"equal",
			10,
			false,
		}, {
			"larger",
			11,
			true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := NewAPI()
			volume, err := api.Inject(linodego.Volume{
				Size:   10,
				Label:  "original",
				Tags:   []string{"tag"},
				Status: linodego.VolumeActive,
			})
			require.NoError(t, err)
			err = api.ResizeVolume(t.Context(), volume.ID, linodego.VolumeResizeOptions{Size: tc.size})
			if tc.success {
				require.NoError(t, err)
			} else {
				var apiErr *linodego.Error
				require.ErrorAs(t, err, &apiErr)
				require.Equal(t, http.StatusBadRequest, apiErr.Code)
			}
			stored, err := api.GetVolume(t.Context(), volume.ID)
			require.NoError(t, err)
			if tc.success {
				require.Equal(t, tc.size, stored.Size)
				require.Equal(t, volume.Label, stored.Label)
				require.Equal(t, volume.Tags, stored.Tags)
				require.NotNil(t, stored.Updated)
			} else {
				require.Equal(t, *volume, *stored)
			}
		})
	}
}
