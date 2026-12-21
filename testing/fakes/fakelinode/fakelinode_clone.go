package fakelinode

import (
	"slices"

	"github.com/linode/linodego/v3"
)

// These copies follow the nested fields of the SDK resource types.
// Keep them in sync when upgrading linodego.

func cloneInstance(instance linodego.Instance) linodego.Instance {
	instance.Created = clonePointer(instance.Created)
	instance.Updated = clonePointer(instance.Updated)
	instance.Alerts = clonePointer(instance.Alerts)
	if instance.Alerts != nil {
		instance.Alerts.SystemAlerts = slices.Clone(instance.Alerts.SystemAlerts)
		instance.Alerts.UserAlerts = slices.Clone(instance.Alerts.UserAlerts)
	}
	instance.Backups = clonePointer(instance.Backups)
	if instance.Backups != nil {
		instance.Backups.LastSuccessful = clonePointer(instance.Backups.LastSuccessful)
	}
	instance.IPv4 = slices.Clone(instance.IPv4)
	for i := range instance.IPv4 {
		instance.IPv4[i] = slices.Clone(instance.IPv4[i])
	}
	instance.Specs = clonePointer(instance.Specs)
	instance.Tags = slices.Clone(instance.Tags)
	instance.PlacementGroup = clonePointer(instance.PlacementGroup)
	if instance.PlacementGroup != nil {
		instance.PlacementGroup.MigratingTo = clonePointer(instance.PlacementGroup.MigratingTo)
	}
	instance.Capabilities = slices.Clone(instance.Capabilities)
	instance.Locks = slices.Clone(instance.Locks)
	return instance
}

func cloneVolume(volume linodego.Volume) linodego.Volume {
	volume.LinodeID = clonePointer(volume.LinodeID)
	volume.Tags = slices.Clone(volume.Tags)
	volume.Created = clonePointer(volume.Created)
	volume.Updated = clonePointer(volume.Updated)
	volume.Locks = slices.Clone(volume.Locks)
	return volume
}

func cloneDisk(disk linodego.InstanceDisk) linodego.InstanceDisk {
	disk.Created = clonePointer(disk.Created)
	disk.Updated = clonePointer(disk.Updated)
	return disk
}

func cloneConfig(config linodego.InstanceConfig) linodego.InstanceConfig {
	config.Created = clonePointer(config.Created)
	config.Updated = clonePointer(config.Updated)
	config.InitRD = clonePointer(config.InitRD)
	config.Helpers = clonePointer(config.Helpers)
	config.Devices = clonePointer(config.Devices)
	if config.Devices != nil {
		config.Devices.SDA = clonePointer(config.Devices.SDA)
		config.Devices.SDB = clonePointer(config.Devices.SDB)
		config.Devices.SDC = clonePointer(config.Devices.SDC)
		config.Devices.SDD = clonePointer(config.Devices.SDD)
		config.Devices.SDE = clonePointer(config.Devices.SDE)
		config.Devices.SDF = clonePointer(config.Devices.SDF)
		config.Devices.SDG = clonePointer(config.Devices.SDG)
		config.Devices.SDH = clonePointer(config.Devices.SDH)
		config.Devices.SDI = clonePointer(config.Devices.SDI)
		config.Devices.SDJ = clonePointer(config.Devices.SDJ)
		config.Devices.SDK = clonePointer(config.Devices.SDK)
		config.Devices.SDL = clonePointer(config.Devices.SDL)
		config.Devices.SDM = clonePointer(config.Devices.SDM)
		config.Devices.SDN = clonePointer(config.Devices.SDN)
		config.Devices.SDO = clonePointer(config.Devices.SDO)
		config.Devices.SDP = clonePointer(config.Devices.SDP)
		config.Devices.SDQ = clonePointer(config.Devices.SDQ)
		config.Devices.SDR = clonePointer(config.Devices.SDR)
		config.Devices.SDS = clonePointer(config.Devices.SDS)
		config.Devices.SDT = clonePointer(config.Devices.SDT)
		config.Devices.SDU = clonePointer(config.Devices.SDU)
		config.Devices.SDV = clonePointer(config.Devices.SDV)
		config.Devices.SDW = clonePointer(config.Devices.SDW)
		config.Devices.SDX = clonePointer(config.Devices.SDX)
		config.Devices.SDY = clonePointer(config.Devices.SDY)
		config.Devices.SDZ = clonePointer(config.Devices.SDZ)
		config.Devices.SDAA = clonePointer(config.Devices.SDAA)
		config.Devices.SDAB = clonePointer(config.Devices.SDAB)
		config.Devices.SDAC = clonePointer(config.Devices.SDAC)
		config.Devices.SDAD = clonePointer(config.Devices.SDAD)
		config.Devices.SDAE = clonePointer(config.Devices.SDAE)
		config.Devices.SDAF = clonePointer(config.Devices.SDAF)
		config.Devices.SDAG = clonePointer(config.Devices.SDAG)
		config.Devices.SDAH = clonePointer(config.Devices.SDAH)
		config.Devices.SDAI = clonePointer(config.Devices.SDAI)
		config.Devices.SDAJ = clonePointer(config.Devices.SDAJ)
		config.Devices.SDAK = clonePointer(config.Devices.SDAK)
		config.Devices.SDAL = clonePointer(config.Devices.SDAL)
		config.Devices.SDAM = clonePointer(config.Devices.SDAM)
		config.Devices.SDAN = clonePointer(config.Devices.SDAN)
		config.Devices.SDAO = clonePointer(config.Devices.SDAO)
		config.Devices.SDAP = clonePointer(config.Devices.SDAP)
		config.Devices.SDAQ = clonePointer(config.Devices.SDAQ)
		config.Devices.SDAR = clonePointer(config.Devices.SDAR)
		config.Devices.SDAS = clonePointer(config.Devices.SDAS)
		config.Devices.SDAT = clonePointer(config.Devices.SDAT)
		config.Devices.SDAU = clonePointer(config.Devices.SDAU)
		config.Devices.SDAV = clonePointer(config.Devices.SDAV)
		config.Devices.SDAW = clonePointer(config.Devices.SDAW)
		config.Devices.SDAX = clonePointer(config.Devices.SDAX)
		config.Devices.SDAY = clonePointer(config.Devices.SDAY)
		config.Devices.SDAZ = clonePointer(config.Devices.SDAZ)
		config.Devices.SDBA = clonePointer(config.Devices.SDBA)
		config.Devices.SDBB = clonePointer(config.Devices.SDBB)
		config.Devices.SDBC = clonePointer(config.Devices.SDBC)
		config.Devices.SDBD = clonePointer(config.Devices.SDBD)
		config.Devices.SDBE = clonePointer(config.Devices.SDBE)
		config.Devices.SDBF = clonePointer(config.Devices.SDBF)
		config.Devices.SDBG = clonePointer(config.Devices.SDBG)
		config.Devices.SDBH = clonePointer(config.Devices.SDBH)
		config.Devices.SDBI = clonePointer(config.Devices.SDBI)
		config.Devices.SDBJ = clonePointer(config.Devices.SDBJ)
		config.Devices.SDBK = clonePointer(config.Devices.SDBK)
		config.Devices.SDBL = clonePointer(config.Devices.SDBL)
	}
	config.Interfaces = slices.Clone(config.Interfaces)
	for i := range config.Interfaces {
		iface := &config.Interfaces[i]
		iface.VPCID = clonePointer(iface.VPCID)
		iface.SubnetID = clonePointer(iface.SubnetID)
		iface.IPv4 = clonePointer(iface.IPv4)
		if iface.IPv4 != nil {
			iface.IPv4.NAT1To1 = clonePointer(iface.IPv4.NAT1To1)
		}
		iface.IPv6 = clonePointer(iface.IPv6)
		if iface.IPv6 != nil {
			iface.IPv6.SLAAC = slices.Clone(iface.IPv6.SLAAC)
			iface.IPv6.Ranges = slices.Clone(iface.IPv6.Ranges)
			iface.IPv6.IsPublic = clonePointer(iface.IPv6.IsPublic)
		}
		iface.IPRanges = slices.Clone(iface.IPRanges)
	}
	return config
}

func cloneRegion(region linodego.Region) linodego.Region {
	region.Capabilities = slices.Clone(region.Capabilities)
	region.Monitors.Alerts = slices.Clone(region.Monitors.Alerts)
	region.Monitors.Metrics = slices.Clone(region.Monitors.Metrics)
	region.PlacementGroupLimits = clonePointer(region.PlacementGroupLimits)
	return region
}

func clonePointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}
