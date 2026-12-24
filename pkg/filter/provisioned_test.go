package filter

import (
	"testing"

	"github.com/stretchr/testify/assert"

	diskv1 "github.com/harvester/node-disk-manager/pkg/apis/harvesterhci.io/v1beta1"
)

func TestIsExcludeProtected(t *testing.T) {
	tests := []struct {
		name      string
		provision bool
		phase     diskv1.BlockDeviceProvisionPhase
		expected  bool
	}{
		{"unprovisioned", false, diskv1.ProvisionPhaseUnprovisioned, false},
		{"provision requested", true, diskv1.ProvisionPhaseUnprovisioned, true},
		{"provisioned", true, diskv1.ProvisionPhaseProvisioned, true},
		{"unprovisioning", false, diskv1.ProvisionPhaseUnprovisioning, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bd := &diskv1.BlockDevice{}
			bd.Spec.Provision = tt.provision
			bd.Status.ProvisionPhase = tt.phase
			assert.Equal(t, tt.expected, IsExcludeProtected(bd))
		})
	}
}

func TestMatchUserExcludeFilters(t *testing.T) {
	newBd := func(devPath string) *diskv1.BlockDevice {
		bd := &diskv1.BlockDevice{}
		bd.Status.DeviceStatus.DevPath = devPath
		bd.Status.DeviceStatus.Details.Vendor = "ACME"
		bd.Status.DeviceStatus.Details.Model = "Disk 9000"
		bd.Status.DeviceStatus.Details.Label = "DATA"
		bd.Status.DeviceStatus.FileSystem = &diskv1.FilesystemStatus{MountPoint: "/var/lib/harvester/extra-disks/abc"}
		return bd
	}

	tests := []struct {
		name                       string
		bd                         *diskv1.BlockDevice
		device, vendor, path, labl string
		expectedFilter             string
	}{
		{name: "no filters", bd: newBd("/dev/sdb")},
		{name: "device path", bd: newBd("/dev/sdb"), device: "/dev/sda,/dev/sd[b-c]", expectedFilter: devicePathFilterName},
		{name: "device path no match", bd: newBd("/dev/sdb"), device: "/dev/sda"},
		{name: "vendor", bd: newBd("/dev/sdb"), vendor: "acme", expectedFilter: vendorFilterName},
		{name: "model", bd: newBd("/dev/sdb"), vendor: "Disk 9000", expectedFilter: vendorFilterName},
		{name: "mount path", bd: newBd("/dev/sdb"), path: "/var/lib/harvester/extra-disks/abc", expectedFilter: pathFilterName},
		{name: "label", bd: newBd("/dev/sdb"), labl: "DA*", expectedFilter: labelFilterName},
		{name: "multipath devices are never filtered", bd: newBd("/dev/mapper/mpatha"), device: "/dev/*", vendor: "acme"},
		{name: "device mapper paths are never filtered", bd: newBd("/dev/dm-0"), device: "/dev/*", vendor: "acme"},
		{name: "no dev path", bd: newBd(""), vendor: "acme"},
		{name: "nil filesystem", bd: func() *diskv1.BlockDevice {
			bd := newBd("/dev/sdb")
			bd.Status.DeviceStatus.FileSystem = nil
			return bd
		}(), path: "/var/lib/harvester/extra-disks/abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			name, _, matched := MatchUserExcludeFilters(tt.bd, tt.device, tt.vendor, tt.path, tt.labl)
			assert.Equal(t, tt.expectedFilter != "", matched)
			assert.Equal(t, tt.expectedFilter, name)
		})
	}
}

func TestMergeFilterConfigsForNode(t *testing.T) {
	loader := NewConfigMapLoader(nil, "", "", "", "", "")
	configs := []FilterConfig{
		{Hostname: "*", ExcludeVendors: []string{"v0"}},
		{Hostname: "node1", ExcludeDevices: []string{"/dev/sdb"}},
		{Hostname: "node2", ExcludeDevices: []string{"/dev/sdc"}},
	}

	device, vendor, _, _ := loader.MergeFilterConfigsForNode(configs, "node1")
	assert.Equal(t, "/dev/sdb", device)
	assert.Equal(t, "v0", vendor)

	device, vendor, _, _ = loader.MergeFilterConfigsForNode(configs, "node3")
	assert.Equal(t, "", device)
	assert.Equal(t, "v0", vendor)
}
