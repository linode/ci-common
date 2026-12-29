package fakelinode

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/linode/linodego/v3"
)

const (
	defaultVolumeSize     = 20
	minVolumeSize         = 10
	maxVolumeSize         = 10240
	volumeTransitionDelay = 50 * time.Millisecond
)

var volumeLabelPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]+$`)

func invalidVolume(reason string) error {
	return &linodego.Error{Code: http.StatusBadRequest, Message: reason}
}

func validateVolumeLabel(label string) error {
	if len(label) > 32 || !volumeLabelPattern.MatchString(label) || strings.Contains(label, "--") || strings.Contains(label, "__") {
		return invalidVolume("invalid volume label")
	}
	return nil
}

func volumePath(label string) string { return "/dev/disk/by-id/scsi-0Linode_Volume_" + label }

// attachmentConfigLocked validates the requested attachment and returns the
// config ID, or zero when persistence is disabled. The API lock must be held.
func attachmentConfigLocked(api *API, instanceID, configID int, persist *bool, region string) (int, error) {
	instance, exists := api.instances[instanceID]
	if !exists {
		return 0, invalidVolume("instance not found")
	}
	if instance.Region != region {
		return 0, invalidVolume("volume and instance must be in the same region")
	}
	if persist != nil && !*persist {
		if configID != 0 {
			return 0, invalidVolume("config ID requires persistent attachment")
		}
		if instance.Status != linodego.InstanceRunning {
			return 0, invalidVolume("instance must be running for nonpersistent attachment")
		}
		return 0, nil
	}
	if configID != 0 {
		if _, exists := api.configs[configID]; !exists || api.configInstances[configID] != instanceID {
			return 0, invalidVolume("configuration does not belong to instance")
		}
		return configID, nil
	}
	// Last booted configuration is not tracked; use the lowest ID as a stable fallback.
	for id, parent := range api.configInstances {
		if parent == instanceID && (configID == 0 || id < configID) {
			configID = id
		}
	}
	if configID == 0 {
		return 0, invalidVolume("instance has no configuration")
	}
	return configID, nil
}

func configSlots(devices *linodego.InstanceConfigDeviceMap) []**linodego.InstanceConfigDevice {
	return []**linodego.InstanceConfigDevice{
		&devices.SDA,
		&devices.SDB,
		&devices.SDC,
		&devices.SDD,
		&devices.SDE,
		&devices.SDF,
		&devices.SDG,
		&devices.SDH,
		&devices.SDI,
		&devices.SDJ,
		&devices.SDK,
		&devices.SDL,
		&devices.SDM,
		&devices.SDN,
		&devices.SDO,
		&devices.SDP,
		&devices.SDQ,
		&devices.SDR,
		&devices.SDS,
		&devices.SDT,
		&devices.SDU,
		&devices.SDV,
		&devices.SDW,
		&devices.SDX,
		&devices.SDY,
		&devices.SDZ,
		&devices.SDAA,
		&devices.SDAB,
		&devices.SDAC,
		&devices.SDAD,
		&devices.SDAE,
		&devices.SDAF,
		&devices.SDAG,
		&devices.SDAH,
		&devices.SDAI,
		&devices.SDAJ,
		&devices.SDAK,
		&devices.SDAL,
		&devices.SDAM,
		&devices.SDAN,
		&devices.SDAO,
		&devices.SDAP,
		&devices.SDAQ,
		&devices.SDAR,
		&devices.SDAS,
		&devices.SDAT,
		&devices.SDAU,
		&devices.SDAV,
		&devices.SDAW,
		&devices.SDAX,
		&devices.SDAY,
		&devices.SDAZ,
		&devices.SDBA,
		&devices.SDBB,
		&devices.SDBC,
		&devices.SDBD,
		&devices.SDBE,
		&devices.SDBF,
		&devices.SDBG,
		&devices.SDBH,
		&devices.SDBI,
		&devices.SDBJ,
		&devices.SDBK,
		&devices.SDBL,
	}
}

func attachConfigLocked(api *API, configID, volumeID, instanceID int) error {
	const maxConfigVolumes = 64
	const mibPerGiB = 1024
	if instanceID == 0 {
		return nil
	}
	maxAttached := 8
	if spec := api.instances[instanceID].Specs; spec != nil {
		maxAttached = max(maxAttached, min(maxConfigVolumes, spec.Memory/mibPerGiB))
	}
	if err := validateInstanceVolumeLimitLocked(api, instanceID, volumeID, maxAttached); err != nil {
		return err
	}
	if configID == 0 {
		return nil
	}

	config := cloneConfig(api.configs[configID])
	if config.Devices == nil {
		config.Devices = &linodego.InstanceConfigDeviceMap{}
	}
	count := 0
	var free **linodego.InstanceConfigDevice
	for _, slot := range configSlots(config.Devices) {
		if *slot == nil || ((*slot).DiskID == 0 && (*slot).VolumeID == 0) {
			if free == nil {
				free = slot
			}
			continue
		}
		if (*slot).VolumeID != 0 {
			count++
		}
	}
	if count >= maxAttached || free == nil {
		return invalidVolume("configuration volume limit exceeded")
	}
	*free = &linodego.InstanceConfigDevice{VolumeID: volumeID}
	api.configs[configID] = config
	return nil
}

func validateInstanceVolumeLimitLocked(api *API, instanceID, volumeID, maxAttached int) error {
	count := 0
	for _, volume := range api.volumes {
		if volume.ID != volumeID && volume.LinodeID != nil && *volume.LinodeID == instanceID {
			count++
		}
	}
	if count >= maxAttached {
		return invalidVolume("instance volume limit exceeded")
	}
	return nil
}

func detachVolumeLocked(api *API, volume linodego.Volume) {
	volume.LinodeID = nil
	volume.LinodeLabel = ""
	volume.IOReady = false
	now := time.Now()
	volume.Updated = &now
	detachConfigsLocked(api, volume.ID)
	api.volumes[volume.ID] = cloneVolume(volume)
}

func detachConfigsLocked(api *API, volumeID int) {
	for id, config := range api.configs {
		if config.Devices == nil {
			continue
		}
		config = cloneConfig(config)
		changed := false
		for _, slot := range configSlots(config.Devices) {
			if *slot != nil && (*slot).VolumeID == volumeID {
				*slot = nil
				changed = true
			}
		}
		if changed {
			api.configs[id] = config
		}
	}
}

func finishVolumeTransition(api *API, id int, expected linodego.VolumeStatus) {
	time.AfterFunc(volumeTransitionDelay, func() {
		api.mu.Lock()
		defer api.mu.Unlock()
		volume, ok := api.volumes[id]
		if !ok || volume.Status != expected {
			return
		}
		volume.Status = linodego.VolumeActive
		volume.IOReady = volume.LinodeID != nil
		now := time.Now()
		volume.Updated = &now
		api.volumes[id] = volume
	})
}

func finishVolumeAttachment(api *API, id, instanceID int) {
	time.AfterFunc(volumeTransitionDelay, func() {
		api.mu.Lock()
		defer api.mu.Unlock()
		volume, ok := api.volumes[id]
		if !ok || volume.LinodeID == nil || *volume.LinodeID != instanceID || volume.Status != linodego.VolumeActive {
			return
		}
		volume.IOReady = true
		now := time.Now()
		volume.Updated = &now
		api.volumes[id] = volume
	})
}

func volumeIsLocked(volume linodego.Volume) bool {
	for _, lock := range volume.Locks {
		if lock == "cannot_delete" || lock == "cannot_delete_with_subresources" {
			return true
		}
	}
	return false
}

func volumeStateError(operation string) error {
	return invalidVolume(fmt.Sprintf("volume must be active to %s", operation))
}
