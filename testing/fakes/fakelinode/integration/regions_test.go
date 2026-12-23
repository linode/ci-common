package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"

	"github.com/linode/ci-common/testing/fakes/fakelinode"
)

func TestRegionListFilters(t *testing.T) {
	t.Parallel()
	api := fakelinode.NewAPI()
	region, err := api.Inject(linodego.Region{Capabilities: []string{"Linodes", "Block Storage Encryption"}})
	require.NoError(t, err)
	handler := newHandler(api, region.ID)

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
	api := fakelinode.NewAPI()
	region, err := api.Inject(linodego.Region{})
	require.NoError(t, err)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/v4/regions", http.NoBody)
	request.Header.Set("X-Filter", `{"capabilities":{"+contains":"Linodes"}}`)
	response := httptest.NewRecorder()
	newHandler(api, region.ID).ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	var page struct {
		Data []linodego.Region `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
	require.Empty(t, page.Data)
}
