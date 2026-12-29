package fakelinode

import (
	"testing"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"
)

func TestCloneVolumeConcurrentSourceChanges(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	source, err := api.Inject(linodego.Volume{
		Status:     linodego.VolumeActive,
		Region:     "one",
		Size:       1,
		Tags:       []string{"one"},
		Encryption: "enabled",
		LinodeID:   new(99),
	})
	require.NoError(t, err)
	const count = 200
	start := make(chan struct{})
	errs := make(chan error, 1)
	go func() {
		<-start
		for i := range count {
			_, err := api.Mutate(source.ID, func(v *linodego.Volume) {
				if i%2 == 0 {
					v.Region, v.Size, v.Tags = "two", 2, []string{"two"}
				} else {
					v.Region, v.Size, v.Tags = "one", 1, []string{"one"}
				}
			})
			if err != nil {
				errs <- err
				return
			}
		}
		errs <- nil
	}()
	close(start)
	for range count {
		clone, err := api.CloneVolume(t.Context(), source.ID, linodego.VolumeCloneOptions{Label: "clone"})
		require.NoError(t, err)
		require.Nil(t, clone.LinodeID)
		require.Equal(t, "enabled", clone.Encryption)
		if clone.Region == "one" {
			require.Equal(t, 1, clone.Size)
			require.Equal(t, []string{"one"}, clone.Tags)
		} else {
			require.Equal(t, "two", clone.Region)
			require.Equal(t, 2, clone.Size)
			require.Equal(t, []string{"two"}, clone.Tags)
		}
		clone.Tags[0] = "outside"
		stored, err := api.GetVolume(t.Context(), clone.ID)
		require.NoError(t, err)
		require.Equal(t, stored.Region, stored.Tags[0])
	}
	require.NoError(t, <-errs)
}

func TestCloneVolumeConcurrentDeletion(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	_, err := api.CloneVolume(t.Context(), 999, linodego.VolumeCloneOptions{})
	require.ErrorIs(t, err, errNotFound)
	empty, err := api.ListVolumes(t.Context(), nil)
	require.NoError(t, err)
	require.Empty(t, empty)
	for range 100 {
		source, err := createVolumeForTest(t.Context(), api, linodego.VolumeCreateOptions{
			Size:   20,
			Region: "region",
			Tags:   []string{"tag"},
		})
		require.NoError(t, err)
		start := make(chan struct{})
		type result struct {
			volume *linodego.Volume
			err    error
		}
		results := make(chan result, 1)
		go func() {
			<-start
			volume, err := api.CloneVolume(t.Context(), source.ID, linodego.VolumeCloneOptions{Label: "clone"})
			results <- result{volume, err}
		}()
		close(start)
		require.NoError(t, api.DeleteVolume(t.Context(), source.ID))
		r := <-results
		if r.err != nil {
			require.ErrorIs(t, r.err, errNotFound)
			continue
		}
		stored, err := api.GetVolume(t.Context(), r.volume.ID)
		require.NoError(t, err)
		require.Equal(t, 20, stored.Size)
		require.Equal(t, source.Region, stored.Region)
		require.Equal(t, []string{"tag"}, stored.Tags)
		require.Nil(t, stored.LinodeID)
	}
}
