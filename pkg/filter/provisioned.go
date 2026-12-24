package filter

import (
	"strings"

	diskv1 "github.com/harvester/node-disk-manager/pkg/apis/harvesterhci.io/v1beta1"
	"github.com/harvester/node-disk-manager/pkg/block"
)

// IsExcludeProtected returns true if a block device is provisioned or
// about to be provisioned and must not be newly excluded by the ConfigMap.
//
// Excluding such a device would make the scanner treat it as gone and mark it
// inactive, while it stays mounted and in use by the provisioner (and won't be
// mounted again after a reboot). A device has to be unprovisioned before it
// can be excluded.
func IsExcludeProtected(bd *diskv1.BlockDevice) bool {
	return bd.Spec.Provision || bd.Status.ProvisionPhase != diskv1.ProvisionPhaseUnprovisioned
}

// MatchUserExcludeFilters checks whether the user configurable exclude filters
// (excludeDevices, excludeVendors, excludePaths, excludeLabels, given as comma
// separated lists like the ones returned by MergeFilterConfigsForNode) match
// the block device, based on the information in its status. Default filters
// are not applied, they can't match devices that were accepted by the scanner.
//
// It returns the name and the rules of the first matching filter, or false
// if none matches.
func MatchUserExcludeFilters(bd *diskv1.BlockDevice, deviceFilter, vendorFilter, pathFilter, labelFilter string) (string, string, bool) {
	devPath := bd.Status.DeviceStatus.DevPath
	// Multipath devices are always accepted by the scanner, filters don't apply.
	if devPath == "" || strings.HasPrefix(devPath, "/dev/mapper/") || strings.HasPrefix(devPath, "/dev/dm-") {
		return "", "", false
	}

	details := bd.Status.DeviceStatus.Details
	disk := &block.Disk{
		Name:    strings.TrimPrefix(devPath, "/dev/"),
		Label:   details.Label,
		BusPath: details.BusPath,
		Vendor:  details.Vendor,
		Model:   details.Model,
	}
	if fs := bd.Status.DeviceStatus.FileSystem; fs != nil {
		disk.FileSystemInfo.MountPoint = fs.MountPoint
	}

	filters := []*Filter{
		RegisterDevicePathFilter(strings.Split(deviceFilter, ",")...),
		RegisterVendorFilter(strings.Split(vendorFilter, ",")...),
		RegisterPathFilter(strings.Split(pathFilter, ",")...),
		RegisterLabelFilter(strings.Split(labelFilter, ",")...),
	}
	for _, f := range filters {
		if f.ApplyDiskFilter(disk) {
			return f.Name, f.DiskFilter.Details(), true
		}
	}
	return "", "", false
}
