package fakelinode

import (
	"net/http"
	"testing"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"
)

func TestListVolumesRejectsInvalidFilterWithoutMatching(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		filter string
	}{
		{"unknown operator", `{"size":{"+bogus":10}}`},
		{"unknown field", `{"unknown":10}`},
		{"unknown field after nonmatch", `{"label":"not-present","unknown":10}`},
		{"unknown operator after nonmatch", `{"label":"not-present","size":{"+bogus":10}}`},
		{"unknown operator after valid operator", `{"size":{"+lt":0,"+bogus":10}}`},
		{"unsupported numeric operator", `{"size":{"+gt":"large"}}`},
		{"unsupported numeric operator on string", `{"label":{"+gt":10}}`},
		{"invalid contains operand", `{"label":{"+contains":10}}`},
		{"invalid logical value", `{"+or":{}}`},
		{"invalid nested condition", `{"+and":[{"label":"not-present"},false]}`},
		{"invalid nested operator", `{"+or":[{"label":"volume"},{"size":{"+bogus":10}}]}`},
		{"invalid nested ordering", `{"+and":[{"label":"not-present"},{"+order":"sideways"}]}`},
		{"custom sort field", `{"+order_by":"size"}`},
		{"custom sort order", `{"+order":"desc"}`},
		{"nested field path", `{"specs.memory":10}`},
		{"substring operator", `{"label":{"+contains":"vol"}}`},
		{"multiple operators", `{"size":{"+eq":10,"+neq":20}}`},
		{"array operand", `{"label":["volume"]}`},
		{"object operand", `{"label":{"+eq":{"nested":"volume"}}}`},
		{"or group", `{"+or":[{"label":"volume"}]}`},
		{"range operator", `{"size":{"+gte":10}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			api := NewAPI()
			for _, populated := range []bool{false, true} {
				if populated {
					_, err := api.Inject(linodego.Volume{Label: "volume", Size: 20})
					require.NoError(t, err)
				}
				for range 20 {
					_, err := api.ListVolumes(t.Context(), &linodego.ListOptions{Filter: tc.filter})
					var apiErr *linodego.Error
					require.ErrorAs(t, err, &apiErr)
					require.Equal(t, http.StatusBadRequest, apiErr.Code)
				}
			}
		})
	}
}

func TestListVolumesFilterCombinesFields(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	for _, volume := range []linodego.Volume{
		{Label: "match", Region: "east", Tags: []string{"ready"}},
		{Label: "wrong-region", Region: "west", Tags: []string{"ready"}},
		{Label: "wrong-tag", Region: "east", Tags: []string{"other"}},
	} {
		_, err := api.Inject(volume)
		require.NoError(t, err)
	}
	volumes, err := api.ListVolumes(t.Context(), &linodego.ListOptions{
		Filter: `{"region":{"+eq":"east"},"tags":{"+contains":"ready"}}`,
	})
	require.NoError(t, err)
	require.Len(t, volumes, 1)
	require.Equal(t, "match", volumes[0].Label)
}

func TestListVolumesValidFilterOnEmptyFake(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	volumes, err := api.ListVolumes(t.Context(), &linodego.ListOptions{Filter: `{"size":10,"label":{"+neq":"other"}}`})
	require.NoError(t, err)
	require.Empty(t, volumes)
}

func TestListVolumesTagEqualityAndInequality(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	for _, volume := range []linodego.Volume{
		{Label: "blocked", Tags: []string{"allowed", "blocked"}},
		{Label: "allowed", Tags: []string{"allowed"}},
		{Label: "empty", Tags: []string{}},
		{Label: "nil"},
	} {
		_, err := api.Inject(volume)
		require.NoError(t, err)
	}
	for _, tc := range []struct {
		name   string
		filter string
		labels []string
	}{
		{
			name:   "equal",
			filter: `{"tags":{"+eq":"blocked"}}`,
			labels: []string{"blocked"},
		},
		{
			name:   "not equal",
			filter: `{"tags":{"+neq":"blocked"}}`,
			labels: []string{"allowed", "empty", "nil"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			volumes, err := api.ListVolumes(t.Context(), &linodego.ListOptions{Filter: tc.filter})
			require.NoError(t, err)
			labels := make([]string, 0, len(volumes))
			for _, volume := range volumes {
				labels = append(labels, volume.Label)
			}
			require.Equal(t, tc.labels, labels)
		})
	}
}

func TestOtherListsRejectInvalidFilterOnEmptyFake(t *testing.T) {
	t.Parallel()
	api := NewAPI()
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	opts := &linodego.ListOptions{Filter: `{"id":{"+bogus":10}}`}
	for _, tc := range []struct {
		name string
		list func() error
	}{
		{"instances", func() error { _, err := api.ListInstances(t.Context(), opts); return err }},
		{"instance volumes", func() error { _, err := api.ListInstanceVolumes(t.Context(), instance.ID, opts); return err }},
		{"instance disks", func() error { _, err := api.ListInstanceDisks(t.Context(), instance.ID, opts); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var apiErr *linodego.Error
			require.ErrorAs(t, tc.list(), &apiErr)
			require.Equal(t, http.StatusBadRequest, apiErr.Code)
		})
	}
}
