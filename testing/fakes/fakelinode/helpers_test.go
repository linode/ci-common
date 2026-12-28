package fakelinode

import (
	"context"
	"fmt"

	"github.com/linode/linodego/v3"
)

// createVolumeForTest supplies API-required fields for tests concerned with other behavior.
func createVolumeForTest(ctx context.Context, api *API, opts linodego.VolumeCreateOptions) (*linodego.Volume, error) {
	opts.Region = ""
	api.mu.RLock()
	for id := range api.regions {
		opts.Region = id
		break
	}
	api.mu.RUnlock()
	if opts.Region == "" {
		region, err := api.Inject(linodego.Region{})
		if err != nil {
			return nil, err
		}
		opts.Region = region.ID
	}
	if opts.Label == "" {
		opts.Label = "test-volume"
	}
	if opts.Label[0] >= '0' && opts.Label[0] <= '9' {
		opts.Label = fmt.Sprintf("volume-%s", opts.Label)
	}
	volume, err := api.CreateVolume(ctx, opts)
	if err != nil {
		return nil, err
	}
	return api.Mutate(volume.ID, func(v *linodego.Volume) { v.Status = linodego.VolumeActive })
}
