package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/linode/ci-common/testing/fakes/fakelinode"
	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"
)

func TestClientVolumeLifecycle(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()

	require.NoError(t, api.Inject(linodego.Region{
		ID: "us-test", Status: "ok", Capabilities: []string{string(linodego.CapabilityLinodes)},
	}))

	server := httptest.NewServer(newHandler(api))
	t.Cleanup(server.Close)

	client, err := linodego.NewClient(server.Client())
	require.NoError(t, err)

	client.SetBaseURL(server.URL).SetPollDelay(time.Millisecond)

	regions, err := client.ListRegions(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, regions, 1)
	require.Equal(t, "us-test", regions[0].ID)

	region, err := client.GetRegion(t.Context(), "us-test")
	require.NoError(t, err)
	require.Equal(t, "ok", region.Status)

	volume, err := client.CreateVolume(t.Context(), linodego.VolumeCreateOptions{
		Label: "volume", Region: region.ID, Size: 10, Encryption: "enabled",
	})
	require.NoError(t, err)
	require.NotZero(t, volume.ID)
	require.NotNil(t, volume.Created)
	require.Equal(t, "enabled", volume.Encryption)

	waitCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	volume, err = client.WaitForVolumeStatus(waitCtx, volume.ID, linodego.VolumeActive)
	require.NoError(t, err)
	require.Equal(t, linodego.VolumeActive, volume.Status)
	require.NotNil(t, volume.Updated)

	volume, err = client.UpdateVolume(t.Context(), volume.ID, linodego.VolumeUpdateOptions{Label: "updated"})
	require.NoError(t, err)
	require.Equal(t, "updated", volume.Label)
	require.NoError(t, client.ResizeVolume(t.Context(), volume.ID, linodego.VolumeResizeOptions{Size: 20}))

	volume, err = client.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Equal(t, 20, volume.Size)
	require.NoError(t, client.DeleteVolume(t.Context(), volume.ID))

	_, err = client.GetVolume(t.Context(), volume.ID)
	var apiErr *linodego.Error
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusNotFound, apiErr.Code)
}

func TestPaginationAndFaults(t *testing.T) {
	t.Parallel()

	api := fakelinode.NewAPI()

	for _, id := range []int{3, 1, 2} {
		require.NoError(t, api.Inject(linodego.Volume{ID: id}))
	}

	server := httptest.NewServer(newHandler(api))
	t.Cleanup(server.Close)

	client, err := linodego.NewClient(server.Client())
	require.NoError(t, err)

	client.SetBaseURL(server.URL).SetRetryCount(0)

	opts := &linodego.ListOptions{PageSize: 1}
	volumes, err := client.ListVolumes(t.Context(), opts)
	require.NoError(t, err)
	require.Len(t, volumes, 3)
	require.Equal(t, []int{1, 2, 3}, []int{volumes[0].ID, volumes[1].ID, volumes[2].ID})
	require.Equal(t, 3, opts.Pages)
	require.Equal(t, 3, opts.Results)
	fakeOpts := &linodego.ListOptions{PageSize: 1}
	fakeVolumes, err := api.ListVolumes(t.Context(), fakeOpts)
	require.NoError(t, err)
	require.Equal(t, opts.PageOptions, fakeOpts.PageOptions)
	require.Len(t, fakeVolumes, len(volumes))
	for i := range volumes {
		require.Equal(t, volumes[i].ID, fakeVolumes[i].ID)
	}

	opts = &linodego.ListOptions{PageOptions: &linodego.PageOptions{Page: 2}, PageSize: 1}
	volumes, err = client.ListVolumes(t.Context(), opts)
	require.NoError(t, err)
	require.Len(t, volumes, 1)
	require.Equal(t, 2, volumes[0].ID)
	fakeOpts = &linodego.ListOptions{PageOptions: &linodego.PageOptions{Page: 2}, PageSize: 1}
	fakeVolumes, err = api.ListVolumes(t.Context(), fakeOpts)
	require.NoError(t, err)
	require.Equal(t, opts.PageOptions, fakeOpts.PageOptions)
	require.Len(t, fakeVolumes, 1)
	require.Equal(t, volumes[0].ID, fakeVolumes[0].ID)

	require.NoError(t, api.InjectFault(fakelinode.FaultRule{
		Operation: fakelinode.GetVolume,
		Err:       &linodego.Error{Code: http.StatusServiceUnavailable, Message: "injected"},
	}))

	_, err = client.GetVolume(t.Context(), 1)
	var apiErr *linodego.Error
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusServiceUnavailable, apiErr.Code)
	require.Contains(t, apiErr.Message, "injected")
}

func TestInvalidRequests(t *testing.T) {
	handler := newHandler(fakelinode.NewAPI())

	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
		status int
	}{
		{"unknown endpoint", "GET", "/v4/instances", "", http.StatusNotFound},
		{"wrong method", "POST", "/v4/volumes/1", "", http.StatusMethodNotAllowed},
		{"invalid ID", "GET", "/v4/volumes/no", "", http.StatusBadRequest},
		{"malformed JSON", "POST", "/v4/volumes", "{", http.StatusBadRequest},
		{"null JSON", "POST", "/v4/volumes", "null", http.StatusBadRequest},
		{"multiple JSON values", "POST", "/v4/volumes", "{} {}", http.StatusBadRequest},
		{"invalid page", "GET", "/v4/volumes?page=0", "", http.StatusBadRequest},
		{"empty page", "GET", "/v4/volumes?page=", "", http.StatusBadRequest},
		{"duplicate pages", "GET", "/v4/volumes?page=1&page=2", "", http.StatusBadRequest},
		{"unsupported query", "GET", "/v4/volumes?unknown=1", "", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			request := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			require.Equal(t, tc.status, response.Code)
			require.Equal(t, "application/json", response.Header().Get("Content-Type"))
			var body linodego.APIError
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
			require.Len(t, body.Errors, 1)
			require.NotEmpty(t, body.Errors[0].Reason)
		})
	}

	request := httptest.NewRequest(http.MethodGet, "/v4/volumes", nil)
	request.Header.Set("X-Filter", `{"label":"volume"}`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, http.StatusBadRequest, response.Code)
}
