package fakelinode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"
)

func TestClientVolumeLifecycle(t *testing.T) {
	t.Parallel()

	api := NewAPI()

	seeded, err := api.Inject(linodego.Region{Status: "ok", Capabilities: []string{string(linodego.CapabilityLinodes)}})
	require.NoError(t, err)

	server := httptest.NewServer(api.NewHandler())
	t.Cleanup(server.Close)

	client, err := linodego.NewClient(server.Client())
	require.NoError(t, err)

	client.SetBaseURL(server.URL).SetPollDelay(time.Millisecond)

	regions, err := client.ListRegions(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, regions, 1)
	require.Equal(t, seeded.ID, regions[0].ID)

	region, err := client.GetRegion(t.Context(), seeded.ID)
	require.NoError(t, err)
	require.Equal(t, "ok", region.Status)

	volume, err := client.CreateVolume(t.Context(), linodego.VolumeCreateOptions{
		Label:      "volume",
		Region:     region.ID,
		Size:       10,
		Encryption: "enabled",
	})
	require.NoError(t, err)
	require.NotZero(t, volume.ID)
	require.NotNil(t, volume.Created)
	require.NotNil(t, volume.Updated)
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

func TestClientVolumeAttachment(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	region, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	server := httptest.NewServer(api.NewHandler())
	t.Cleanup(server.Close)
	client, err := linodego.NewClient(server.Client())
	require.NoError(t, err)
	client.SetBaseURL(server.URL).SetPollDelay(time.Millisecond).SetRetryCount(0)

	instance, err := client.CreateInstance(t.Context(), linodego.InstanceCreateOptions{
		Label:  "instance",
		Region: region.ID,
		Type:   "g6-nanode-1",
		Booted: new(false),
	})
	require.NoError(t, err)
	require.NotZero(t, instance.ID)
	require.Equal(t, linodego.InstanceOffline, instance.Status)
	require.NotNil(t, instance.Created)
	require.NotNil(t, instance.Updated)

	injectedConfig, err := api.Inject(linodego.InstanceConfig{Label: "injected"}, WithInstance(instance.ID))
	require.NoError(t, err)
	config, err := client.CreateInstanceConfig(t.Context(), instance.ID, linodego.InstanceConfigCreateOptions{
		Label: "config",
	})
	require.NoError(t, err)
	require.Equal(t, 2, config.ID)
	require.Equal(t, "config", config.Label)
	require.NotNil(t, config.Created)
	stored, err := api.Get(linodego.InstanceConfig{ID: injectedConfig.ID})
	require.NoError(t, err)
	require.Equal(t, "injected", stored.Label)
	stored, err = api.Get(linodego.InstanceConfig{ID: config.ID})
	require.NoError(t, err)
	require.Equal(t, "config", stored.Label)

	volume, err := client.CreateVolume(t.Context(), linodego.VolumeCreateOptions{Label: "volume", Region: region.ID})
	require.NoError(t, err)
	_, err = client.WaitForVolumeLinodeID(t.Context(), volume.ID, nil)
	require.NoError(t, err)

	other, err := client.CreateInstance(t.Context(), linodego.InstanceCreateOptions{Label: "other", Region: region.ID})
	require.NoError(t, err)
	_, err = client.AttachVolume(t.Context(), volume.ID, &linodego.VolumeAttachOptions{
		LinodeID: other.ID, ConfigID: config.ID + 100,
	})
	var apiErr *linodego.Error
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusBadRequest, apiErr.Code)
	volume, err = client.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Nil(t, volume.LinodeID)

	_, err = client.AttachVolume(t.Context(), volume.ID+100, &linodego.VolumeAttachOptions{
		LinodeID: instance.ID, ConfigID: config.ID,
	})
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusNotFound, apiErr.Code)
	require.NoError(t, api.InjectFault(FaultRule{
		Operation:  AttachVolume,
		ResourceID: &volume.ID,
		Times:      1,
		Err:        &linodego.Error{Code: http.StatusServiceUnavailable, Message: "injected"},
	}))
	_, err = client.AttachVolume(t.Context(), volume.ID, &linodego.VolumeAttachOptions{
		LinodeID: instance.ID, ConfigID: config.ID,
	})
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusServiceUnavailable, apiErr.Code)
	volume, err = client.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Nil(t, volume.LinodeID)

	otherServer := httptest.NewServer(api.NewHandler())
	t.Cleanup(otherServer.Close)
	otherClient, err := linodego.NewClient(otherServer.Client())
	require.NoError(t, err)
	otherClient.SetBaseURL(otherServer.URL).SetRetryCount(0)
	volume, err = otherClient.AttachVolume(t.Context(), volume.ID, &linodego.VolumeAttachOptions{
		LinodeID: instance.ID, ConfigID: config.ID,
	})
	require.NoError(t, err)
	require.NotNil(t, volume.LinodeID)
	require.Equal(t, instance.ID, *volume.LinodeID)
	require.Equal(t, instance.Label, volume.LinodeLabel)
	require.NotNil(t, volume.Updated)

	waitCtx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err = client.WaitForVolumeLinodeID(waitCtx, volume.ID, nil)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	volume, err = client.WaitForVolumeLinodeID(t.Context(), volume.ID, &instance.ID)
	require.NoError(t, err)
	require.Equal(t, instance.Label, volume.LinodeLabel)
	_, err = client.WaitForVolumeStatus(t.Context(), volume.ID, linodego.VolumeActive)
	require.NoError(t, err)

	require.NoError(t, client.DeleteInstance(t.Context(), instance.ID))
	volume, err = client.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Nil(t, volume.LinodeID)
	require.Empty(t, volume.LinodeLabel)
	_, err = client.GetInstance(t.Context(), instance.ID)
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusNotFound, apiErr.Code)
	_, err = client.AttachVolume(t.Context(), volume.ID, &linodego.VolumeAttachOptions{
		LinodeID: other.ID, ConfigID: config.ID,
	})
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusBadRequest, apiErr.Code)
}

func TestConcurrentInstanceCreation(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	_, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	server := httptest.NewServer(api.NewHandler())
	t.Cleanup(server.Close)
	client, err := linodego.NewClient(server.Client())
	require.NoError(t, err)
	client.SetBaseURL(server.URL)
	otherServer := httptest.NewServer(api.NewHandler())
	t.Cleanup(otherServer.Close)
	otherClient, err := linodego.NewClient(otherServer.Client())
	require.NoError(t, err)
	otherClient.SetBaseURL(otherServer.URL)

	type result struct {
		instance *linodego.Instance
		err      error
	}
	const count = 10
	results := make(chan result, count)
	for i := range count {
		go func() {
			c := client
			if i%2 == 0 {
				c = otherClient
			}
			instance, err := c.CreateInstance(t.Context(), linodego.InstanceCreateOptions{})
			results <- result{instance, err}
		}()
	}
	ids := make(map[int]bool)
	for range count {
		result := <-results
		require.NoError(t, result.err)
		require.NotEqual(t, 1, result.instance.ID)
		require.False(t, ids[result.instance.ID])
		ids[result.instance.ID] = true
	}
}

func TestConcurrentConfigCreation(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	_, err = api.Inject(linodego.InstanceConfig{Label: "injected"}, WithInstance(instance.ID))
	require.NoError(t, err)
	server := httptest.NewServer(api.NewHandler())
	t.Cleanup(server.Close)
	otherServer := httptest.NewServer(api.NewHandler())
	t.Cleanup(otherServer.Close)
	client, err := linodego.NewClient(server.Client())
	require.NoError(t, err)
	client.SetBaseURL(server.URL)
	otherClient, err := linodego.NewClient(otherServer.Client())
	require.NoError(t, err)
	otherClient.SetBaseURL(otherServer.URL)

	type result struct {
		config *linodego.InstanceConfig
		err    error
	}
	const count = 10
	results := make(chan result, count)
	for i := range count {
		go func() {
			c := client
			if i%2 == 0 {
				c = otherClient
			}
			config, err := c.CreateInstanceConfig(t.Context(), 1, linodego.InstanceConfigCreateOptions{Label: "created"})
			results <- result{config, err}
		}()
	}
	ids := map[int]bool{1: true}
	for range count {
		result := <-results
		require.NoError(t, result.err)
		require.False(t, ids[result.config.ID])
		stored, err := api.Get(linodego.InstanceConfig{ID: result.config.ID})
		require.NoError(t, err)
		require.Equal(t, result.config.ID, stored.ID)
		ids[result.config.ID] = true
	}
}

func TestPaginationAndFaults(t *testing.T) {
	t.Parallel()

	api := NewAPI()

	for range 51 {
		_, err := api.Inject(linodego.Volume{})
		require.NoError(t, err)
	}

	server := httptest.NewServer(api.NewHandler())
	t.Cleanup(server.Close)

	client, err := linodego.NewClient(server.Client())
	require.NoError(t, err)

	client.SetBaseURL(server.URL).SetRetryCount(0)

	opts := &linodego.ListOptions{PageSize: 25}
	volumes, err := client.ListVolumes(t.Context(), opts)
	require.NoError(t, err)
	require.Len(t, volumes, 51)
	require.Equal(t, []int{1, 2, 3}, []int{volumes[0].ID, volumes[1].ID, volumes[2].ID})
	require.Equal(t, 3, opts.Pages)
	require.Equal(t, 51, opts.Results)
	fakeOpts := &linodego.ListOptions{PageSize: 25}
	fakeVolumes, err := api.ListVolumes(t.Context(), fakeOpts)
	require.NoError(t, err)
	require.Equal(t, opts.PageOptions, fakeOpts.PageOptions)
	require.Len(t, fakeVolumes, len(volumes))
	for i := range volumes {
		require.Equal(t, volumes[i].ID, fakeVolumes[i].ID)
	}

	opts = &linodego.ListOptions{PageOptions: &linodego.PageOptions{Page: 2}, PageSize: 25}
	volumes, err = client.ListVolumes(t.Context(), opts)
	require.NoError(t, err)
	require.Len(t, volumes, 25)
	require.Equal(t, 26, volumes[0].ID)
	fakeOpts = &linodego.ListOptions{PageOptions: &linodego.PageOptions{Page: 2}, PageSize: 25}
	fakeVolumes, err = api.ListVolumes(t.Context(), fakeOpts)
	require.NoError(t, err)
	require.Equal(t, opts.PageOptions, fakeOpts.PageOptions)
	require.Len(t, fakeVolumes, 25)
	require.Equal(t, volumes[0].ID, fakeVolumes[0].ID)

	require.NoError(t, api.InjectFault(FaultRule{
		Operation: GetVolume,
		Err:       &linodego.Error{Code: http.StatusServiceUnavailable, Message: "injected"},
	}))

	_, err = client.GetVolume(t.Context(), 1)
	var apiErr *linodego.Error
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusServiceUnavailable, apiErr.Code)
	require.Contains(t, apiErr.Message, "injected")
}

func TestInvalidRequests(t *testing.T) {
	t.Parallel()

	handler := NewAPI().NewHandler()

	for _, tc := range []struct {
		name   string
		method string
		path   string
		body   string
		status int
	}{
		{
			"unknown endpoint",
			"GET",
			"/v4/instances",
			"",
			http.StatusNotFound,
		},
		{
			"wrong method",
			"POST",
			"/v4/volumes/1",
			"",
			http.StatusMethodNotAllowed,
		},
		{
			"invalid ID",
			"GET",
			"/v4/volumes/no",
			"",
			http.StatusBadRequest,
		},
		{
			"invalid instance ID",
			"GET",
			"/v4/linode/instances/no",
			"",
			http.StatusBadRequest,
		},
		{
			"missing instance",
			"POST",
			"/v4/linode/instances/99/configs",
			`{}`,
			http.StatusNotFound,
		},
		{
			"invalid attachment",
			"POST",
			"/v4/volumes/1/attach",
			`{}`,
			http.StatusBadRequest,
		},
		{
			"missing attachment instance",
			"POST",
			"/v4/volumes/1/attach",
			`{"linode_id":99}`,
			http.StatusBadRequest,
		},
		{
			"malformed JSON",
			"POST",
			"/v4/volumes",
			"{",
			http.StatusBadRequest,
		},
		{
			"null JSON",
			"POST",
			"/v4/volumes",
			"null",
			http.StatusBadRequest,
		},
		{
			"multiple JSON values",
			"POST",
			"/v4/volumes",
			"{} {}",
			http.StatusBadRequest,
		},
		{
			"invalid page",
			"GET",
			"/v4/volumes?page=0",
			"",
			http.StatusBadRequest,
		},
		{
			"empty page",
			"GET",
			"/v4/volumes?page=",
			"",
			http.StatusBadRequest,
		},
		{
			"duplicate pages",
			"GET",
			"/v4/volumes?page=1&page=2",
			"",
			http.StatusBadRequest,
		},
		{
			"unsupported query",
			"GET",
			"/v4/volumes?unknown=1",
			"",
			http.StatusBadRequest,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			request := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, bytes.NewBufferString(tc.body))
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

	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v4/volumes", http.NoBody)
	request.Header.Set("X-Filter", `{invalid`)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, http.StatusBadRequest, response.Code)
}

func TestAttachmentRejectsConfigFromOtherInstance(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	owner, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	target, err := api.Inject(linodego.Instance{Label: "target"})
	require.NoError(t, err)
	config, err := api.Inject(linodego.InstanceConfig{}, WithInstance(owner.ID))
	require.NoError(t, err)
	volume, err := api.Inject(linodego.Volume{})
	require.NoError(t, err)
	body := fmt.Sprintf(`{"linode_id":%d,"config_id":%d}`, target.ID, config.ID)
	rec := httptest.NewRecorder()
	api.NewHandler().ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, fmt.Sprintf("/v4/volumes/%d/attach", volume.ID), bytes.NewBufferString(body)))
	require.Equal(t, http.StatusBadRequest, rec.Code)
	stored, err := api.Get(linodego.Volume{ID: volume.ID})
	require.NoError(t, err)
	require.Nil(t, stored.LinodeID)
	require.Empty(t, stored.LinodeLabel)
}

func TestClientAdditionalVolumeEndpoints(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	instance, err := api.Inject(linodego.Instance{Label: "instance"})
	require.NoError(t, err)
	disk, err := api.Inject(linodego.InstanceDisk{Label: "disk"}, WithInstance(instance.ID))
	require.NoError(t, err)
	volume, err := api.Inject(linodego.Volume{
		Label:    "volume",
		Size:     20,
		Status:   linodego.VolumeActive,
		LinodeID: &instance.ID,
	})
	require.NoError(t, err)
	server := httptest.NewServer(api.NewHandler())
	t.Cleanup(server.Close)
	client, err := linodego.NewClient(server.Client())
	require.NoError(t, err)
	client.SetBaseURL(server.URL).SetPollDelay(time.Millisecond).SetRetryCount(0)
	instances, err := client.ListInstances(t.Context(), nil)
	require.NoError(t, err)
	require.Len(t, instances, 1)
	require.Equal(t, instance.ID, instances[0].ID)
	disks, err := client.ListInstanceDisks(t.Context(), instance.ID, nil)
	require.NoError(t, err)
	require.Len(t, disks, 1)
	require.Equal(t, disk.ID, disks[0].ID)
	volumes, err := client.ListInstanceVolumes(t.Context(), instance.ID, nil)
	require.NoError(t, err)
	require.Len(t, volumes, 1)
	require.Equal(t, volume.ID, volumes[0].ID)
	cloned, err := client.CloneVolume(t.Context(), volume.ID, linodego.VolumeCloneOptions{Label: "clone"})
	require.NoError(t, err)
	require.Nil(t, cloned.LinodeID)
	require.NoError(t, client.DetachVolume(t.Context(), volume.ID))
	detached, err := client.GetVolume(t.Context(), volume.ID)
	require.NoError(t, err)
	require.Nil(t, detached.LinodeID)
}

func TestClientDeleteAttachedVolume(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	volume, err := api.Inject(linodego.Volume{LinodeID: &instance.ID})
	require.NoError(t, err)
	server := httptest.NewServer(api.NewHandler())
	t.Cleanup(server.Close)
	client, err := linodego.NewClient(server.Client())
	require.NoError(t, err)
	client.SetBaseURL(server.URL).SetRetryCount(0)
	require.NoError(t, client.DeleteVolume(t.Context(), volume.ID))
	_, err = client.GetVolume(t.Context(), volume.ID)
	var apiErr *linodego.Error
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusNotFound, apiErr.Code)
}

func TestInvalidFilterOnEmptyVolumeList(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v4/volumes", http.NoBody)
	request.Header.Set("X-Filter", `{"label":"not-present","size":{"+bogus":10}}`)
	response := httptest.NewRecorder()
	NewAPI().NewHandler().ServeHTTP(response, request)
	require.Equal(t, http.StatusBadRequest, response.Code)
}

func TestRegionListFilters(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	region, err := api.Inject(linodego.Region{Capabilities: []string{"Linodes", "Block Storage Encryption"}})
	require.NoError(t, err)
	handler := api.NewHandler()

	for _, tc := range []struct {
		name    string
		filter  string
		query   string
		status  int
		results int
		pages   int
		count   int
	}{
		{"unfiltered", "", "", http.StatusOK, 1, 1, 1},
		{"matching id", fmt.Sprintf(`{"id":%q}`, region.ID), "", http.StatusOK, 1, 1, 1},
		{"different id", `{"id":"other"}`, "", http.StatusOK, 0, 0, 0},
		{"matching capability", `{"capabilities":{"+contains":"Linodes"}}`, "", http.StatusOK, 1, 1, 1},
		{"missing capability", `{"capabilities":{"+contains":"Unavailable"}}`, "", http.StatusOK, 0, 0, 0},
		{"excluded capability", `{"capabilities":{"+neq":"Linodes"}}`, "", http.StatusOK, 0, 0, 0},
		{"matching filter second page", fmt.Sprintf(`{"id":%q}`, region.ID), "?page=2&page_size=25", http.StatusOK, 1, 1, 0},
		{"nonmatching filter second page", `{"id":"other"}`, "?page=2&page_size=25", http.StatusOK, 0, 0, 0},
		{"invalid JSON", `{`, "", http.StatusBadRequest, 0, 0, 0},
		{"invalid field", `{"unknown":"value"}`, "", http.StatusBadRequest, 0, 0, 0},
		{"invalid operator after nonmatch", `{"id":"other","capabilities":{"+bogus":"Linodes"}}`, "", http.StatusBadRequest, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v4/regions"+tc.query, http.NoBody)
			request.Header.Set("X-Filter", tc.filter)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			require.Equal(t, tc.status, response.Code)
			if tc.status != http.StatusOK {
				return
			}
			var page struct {
				Data    []linodego.Region `json:"data"`
				Page    int               `json:"page"`
				Pages   int               `json:"pages"`
				Results int               `json:"results"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
			require.Equal(t, tc.results, page.Results)
			require.Equal(t, tc.pages, page.Pages)
			require.Len(t, page.Data, tc.count)
			if tc.count > 0 {
				require.Equal(t, region.ID, page.Data[0].ID)
			}
		})
	}
}

func TestRegionListFilterWithNoCapabilities(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	_, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v4/regions", http.NoBody)
	request.Header.Set("X-Filter", `{"capabilities":{"+contains":"Linodes"}}`)
	response := httptest.NewRecorder()
	api.NewHandler().ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	var page struct {
		Data []linodego.Region `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
	require.Empty(t, page.Data)
}

func TestRegionListPaginationUsesIDOrder(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	allIDs := make([]string, 0, 55)
	matchingIDs := make([]string, 0, 30)
	for index := range 55 {
		status := "offline"
		if index < 30 {
			status = "ok"
		}
		region, err := api.Inject(linodego.Region{Status: status})
		require.NoError(t, err)
		allIDs = append(allIDs, region.ID)
		if status == "ok" {
			matchingIDs = append(matchingIDs, region.ID)
		}
	}
	slices.Sort(allIDs)
	slices.Sort(matchingIDs)
	handler := api.NewHandler()
	for _, tc := range []struct {
		name   string
		filter string
		ids    []string
	}{
		{"all regions", "", allIDs},
		{"filtered regions", `{"status":"ok"}`, matchingIDs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const pageSize = 25
			pages := (len(tc.ids) + pageSize - 1) / pageSize
			for iteration := 0; iteration < 3; iteration++ {
				var ids []string
				for pageNumber := 1; pageNumber <= pages; pageNumber++ {
					path := fmt.Sprintf("/v4/regions?page=%d&page_size=%d", pageNumber, pageSize)
					request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
					request.Header.Set("X-Filter", tc.filter)
					response := httptest.NewRecorder()
					handler.ServeHTTP(response, request)
					require.Equal(t, http.StatusOK, response.Code)
					var page struct {
						Data    []linodego.Region `json:"data"`
						Page    int               `json:"page"`
						Pages   int               `json:"pages"`
						Results int               `json:"results"`
					}
					require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
					require.Equal(t, pageNumber, page.Page)
					require.Equal(t, pages, page.Pages)
					require.Equal(t, len(tc.ids), page.Results)
					for _, region := range page.Data {
						ids = append(ids, region.ID)
					}
				}
				require.Equal(t, tc.ids, ids)
			}
		})
	}
}
