package fakelinode

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/linode/linodego/v3"
	"github.com/stretchr/testify/require"
)

func TestFaultBeforeEachOperation(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	injected := errors.New("injected")
	for _, tc := range []struct {
		name Operation
		call func(*API) error
	}{
		{ListInstances, func(f *API) error { _, err := f.ListInstances(ctx, nil); return err }},
		{ListVolumes, func(f *API) error { _, err := f.ListVolumes(ctx, nil); return err }},
		{ListInstanceVolumes, func(f *API) error { _, err := f.ListInstanceVolumes(ctx, 1, nil); return err }},
		{ListInstanceDisks, func(f *API) error { _, err := f.ListInstanceDisks(ctx, 1, nil); return err }},
		{GetRegion, func(f *API) error { _, err := f.GetRegion(ctx, "region"); return err }},
		{GetInstance, func(f *API) error { _, err := f.GetInstance(ctx, 1); return err }},
		{GetVolume, func(f *API) error { _, err := f.GetVolume(ctx, 1); return err }},
		{CreateVolume, func(f *API) error { _, err := f.CreateVolume(ctx, linodego.VolumeCreateOptions{}); return err }},
		{CloneVolume, func(f *API) error { _, err := f.CloneVolume(ctx, 1, linodego.VolumeCloneOptions{}); return err }},
		{UpdateVolume, func(f *API) error { _, err := f.UpdateVolume(ctx, 1, linodego.VolumeUpdateOptions{}); return err }},
		{AttachVolume, func(f *API) error { _, err := f.AttachVolume(ctx, 1, nil); return err }},
		{DetachVolume, func(f *API) error { return f.DetachVolume(ctx, 1) }},
		{WaitForVolumeLinodeID, func(f *API) error { _, err := f.WaitForVolumeLinodeID(ctx, 1, nil); return err }},
		{WaitForVolumeStatus, func(f *API) error { _, err := f.WaitForVolumeStatus(ctx, 1, linodego.VolumeActive); return err }},
		{DeleteVolume, func(f *API) error { return f.DeleteVolume(ctx, 1) }},
		{ResizeVolume, func(f *API) error { return f.ResizeVolume(ctx, 1, linodego.VolumeResizeOptions{}) }},
		{NewEventPoller, func(f *API) error { _, err := f.NewEventPoller(ctx, nil, "", ""); return err }},
	} {
		t.Run(string(tc.name), func(t *testing.T) {
			t.Parallel()

			api := NewAPI()
			require.NoError(t, api.InjectFault(FaultRule{
				Operation: tc.name,
				Err:       injected,
				Times:     1,
			}))
			require.ErrorIs(t, tc.call(api), injected)
		})
	}
}

func TestFaultRulesMatchFIFOAndClear(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	api := NewAPI()
	first, err := createVolumeForTest(ctx, api, linodego.VolumeCreateOptions{})
	require.NoError(t, err)
	second, err := createVolumeForTest(ctx, api, linodego.VolumeCreateOptions{})
	require.NoError(t, err)
	one, two, persistent := errors.New("one"), errors.New("two"), errors.New("persistent")
	id := first.ID
	require.NoError(t, api.InjectFault(FaultRule{
		Operation:  GetVolume,
		ResourceID: &id,
		Err:        one,
		Times:      2,
	}))
	require.NoError(t, api.InjectFault(FaultRule{
		Operation: GetVolume,
		Err:       two,
		Times:     1,
	}))
	require.NoError(t, api.InjectFault(FaultRule{Operation: GetVolume, Err: persistent}))
	id = second.ID

	_, err = api.GetVolume(ctx, first.ID)
	require.ErrorIs(t, err, one)
	_, err = api.GetVolume(ctx, second.ID)
	require.ErrorIs(t, err, two)
	_, err = api.GetVolume(ctx, first.ID)
	require.ErrorIs(t, err, one)
	for range 2 {
		_, err = api.GetVolume(ctx, first.ID)
		require.ErrorIs(t, err, persistent)
	}
	api.ClearFaults()
	_, err = api.GetVolume(ctx, first.ID)
	require.NoError(t, err)

	region := "one"
	require.NoError(t, api.InjectFault(FaultRule{
		Operation: GetRegion,
		RegionID:  &region,
		Err:       one,
		Times:     1,
	}))
	_, err = api.GetRegion(ctx, "other")
	require.ErrorIs(t, err, errNotFound)
	_, err = api.GetRegion(ctx, "one")
	require.ErrorIs(t, err, one)
}

func TestFaultBeforeMutationLeavesStateUnchanged(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	api := NewAPI()
	created, err := createVolumeForTest(ctx, api, linodego.VolumeCreateOptions{Label: "original"})
	require.NoError(t, err)
	injected := errors.New("injected")
	require.NoError(t, api.InjectFault(FaultRule{
		Operation: UpdateVolume,
		Err:       injected,
		Times:     1,
	}))
	_, err = api.UpdateVolume(ctx, created.ID, linodego.VolumeUpdateOptions{Label: "changed"})
	require.ErrorIs(t, err, injected)
	volume, err := api.GetVolume(ctx, created.ID)
	require.NoError(t, err)
	require.Equal(t, "original", volume.Label)
	_, err = api.UpdateVolume(ctx, created.ID, linodego.VolumeUpdateOptions{Label: "changed"})
	require.NoError(t, err)
}

func TestConcurrentCallsConsumeFaultOnce(t *testing.T) {
	t.Parallel()

	const count = 50
	ctx := t.Context()
	api := NewAPI()
	created, err := createVolumeForTest(ctx, api, linodego.VolumeCreateOptions{})
	require.NoError(t, err)
	injected := errors.New("injected")
	require.NoError(t, api.InjectFault(FaultRule{
		Operation: GetVolume,
		Err:       injected,
		Times:     1,
	}))
	start := make(chan struct{})
	results := make(chan error, count)
	for range count {
		go func() {
			<-start
			_, err := api.GetVolume(ctx, created.ID)
			results <- err
		}()
	}
	close(start)
	failures := 0
	for range count {
		if err := <-results; err != nil {
			require.ErrorIs(t, err, injected)
			failures++
		}
	}
	require.Equal(t, 1, failures)
}

func TestFaultAfterCommit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	api := NewAPI()
	instance, err := api.Inject(linodego.Instance{})
	require.NoError(t, err)
	injected := errors.New("response lost")
	set := func(operation Operation) {
		t.Helper()
		require.NoError(t, api.InjectFault(FaultRule{
			Operation: operation,
			Phase:     FaultAfter,
			Err:       injected,
			Times:     1,
		}))
	}

	set(CreateVolume)
	created, err := createVolumeForTest(ctx, api, linodego.VolumeCreateOptions{Label: "created"})
	require.Nil(t, created)
	require.ErrorIs(t, err, injected)
	volumes, err := api.ListVolumes(ctx, nil)
	require.NoError(t, err)
	require.Len(t, volumes, 1)
	id := volumes[0].ID
	_, err = api.Mutate(instance.ID, func(inst *linodego.Instance) { inst.Region = volumes[0].Region })
	require.NoError(t, err)
	_, err = api.Inject(linodego.InstanceConfig{}, WithInstance(instance.ID))
	require.NoError(t, err)
	_, err = api.Mutate(id, func(volume *linodego.Volume) { volume.Status = linodego.VolumeActive })
	require.NoError(t, err)

	set(UpdateVolume)
	_, err = api.UpdateVolume(ctx, id, linodego.VolumeUpdateOptions{Label: "updated"})
	require.ErrorIs(t, err, injected)
	set(ResizeVolume)
	require.ErrorIs(t, api.ResizeVolume(ctx, id, linodego.VolumeResizeOptions{Size: 30}), injected)
	set(AttachVolume)
	_, err = api.AttachVolume(ctx, id, &linodego.VolumeAttachOptions{LinodeID: instance.ID})
	require.ErrorIs(t, err, injected)
	volume, err := api.GetVolume(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "updated", volume.Label)
	require.Equal(t, 30, volume.Size)
	require.Equal(t, instance.ID, *volume.LinodeID)
	_, err = api.Mutate(id, func(volume *linodego.Volume) { volume.Status = linodego.VolumeActive })
	require.NoError(t, err)

	set(CloneVolume)
	_, err = api.CloneVolume(ctx, id, linodego.VolumeCloneOptions{Label: "clone"})
	require.ErrorIs(t, err, injected)
	volumes, err = api.ListVolumes(ctx, nil)
	require.NoError(t, err)
	require.Len(t, volumes, 2)

	set(DetachVolume)
	require.ErrorIs(t, api.DetachVolume(ctx, id), injected)
	volume, err = api.GetVolume(ctx, id)
	require.NoError(t, err)
	require.Nil(t, volume.LinodeID)
	set(DeleteVolume)
	require.ErrorIs(t, api.DeleteVolume(ctx, id), injected)
	_, err = api.GetVolume(ctx, id)
	require.ErrorIs(t, err, errNotFound)

	set(DeleteVolume)
	require.ErrorIs(t, api.DeleteVolume(ctx, id), errNotFound)
}

func TestFaultDoesNotAffectInternalCalls(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	api := NewAPI()
	original, err := createVolumeForTest(ctx, api, linodego.VolumeCreateOptions{})
	require.NoError(t, err)
	injected := errors.New("injected")
	require.NoError(t, api.InjectFault(FaultRule{
		Operation: GetVolume,
		Err:       injected,
		Times:     1,
	}))
	require.NoError(t, api.InjectFault(FaultRule{
		Operation: CreateVolume,
		Err:       injected,
		Times:     1,
	}))
	_, err = api.CloneVolume(ctx, original.ID, linodego.VolumeCloneOptions{Label: "cloned"})
	require.NoError(t, err)
	_, err = api.GetVolume(ctx, original.ID)
	require.ErrorIs(t, err, injected)
	_, err = createVolumeForTest(ctx, api, linodego.VolumeCreateOptions{})
	require.ErrorIs(t, err, injected)

	_, err = api.Mutate(original.ID, func(volume *linodego.Volume) { volume.Status = linodego.VolumeActive })
	require.NoError(t, err)
	require.NoError(t, api.InjectFault(FaultRule{
		Operation: GetVolume,
		Err:       injected,
		Times:     1,
	}))
	waitCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err = api.WaitForVolumeStatus(waitCtx, original.ID, linodego.VolumeActive)
	require.NoError(t, err)
	_, err = api.GetVolume(ctx, original.ID)
	require.ErrorIs(t, err, injected)
}

func TestFaultWaitForContext(t *testing.T) {
	t.Parallel()

	api := NewAPI()
	volume, err := createVolumeForTest(context.Background(), api, linodego.VolumeCreateOptions{})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	require.NoError(t, api.InjectFault(FaultRule{
		Operation:      ResizeVolume,
		Phase:          FaultAfter,
		Times:          1,
		WaitForContext: true,
	}))
	done := make(chan error, 1)
	go func() { done <- api.ResizeVolume(ctx, volume.ID, linodego.VolumeResizeOptions{Size: 30}) }()
	require.Eventually(t, func() bool {
		got, getErr := api.GetVolume(context.Background(), volume.ID)
		return getErr == nil && got.Size == 30
	}, time.Second, time.Millisecond)
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)

	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	require.NoError(t, api.InjectFault(FaultRule{
		Operation:      GetVolume,
		Times:          1,
		WaitForContext: true,
	}))
	_, err = api.GetVolume(ctx, volume.ID)
	require.ErrorIs(t, err, context.Canceled)
}

func TestInvalidFaultRules(t *testing.T) {
	t.Parallel()

	injected := errors.New("injected")
	for _, tc := range []struct {
		name string
		rule FaultRule
	}{
		{"unknown operation", FaultRule{Operation: "Unknown", Err: injected}},
		{"conflicting selectors", FaultRule{
			Operation:  GetVolume,
			ResourceID: new(1),
			RegionID:   new("region"),
			Err:        injected,
		}},
		{"unsupported selector", FaultRule{
			Operation:  CreateVolume,
			ResourceID: new(1),
			Err:        injected,
		}},
		{"post-commit read fault", FaultRule{
			Operation: GetVolume,
			Phase:     FaultAfter,
			Err:       injected,
		}},
		{"invalid phase", FaultRule{
			Operation: GetVolume,
			Phase:     2,
			Err:       injected,
		}},
		{"negative count", FaultRule{
			Operation: GetVolume,
			Times:     -1,
			Err:       injected,
		}},
		{"no failure", FaultRule{Operation: GetVolume}},
		{"conflicting failures", FaultRule{
			Operation:      GetVolume,
			Err:            injected,
			WaitForContext: true,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			require.Error(t, NewAPI().InjectFault(tc.rule))
		})
	}
}
