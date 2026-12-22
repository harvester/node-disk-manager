package configmap

import (
	"testing"

	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	diskv1 "github.com/harvester/node-disk-manager/pkg/apis/harvesterhci.io/v1beta1"
	"github.com/harvester/node-disk-manager/pkg/block"
	"github.com/harvester/node-disk-manager/pkg/controller/blockdevice"
	"github.com/harvester/node-disk-manager/pkg/filter"
	"github.com/harvester/node-disk-manager/pkg/utils/fake"
)

func TestValidateFiltersYAML(t *testing.T) {
	validator := NewConfigMapValidator(nil)

	tests := []struct {
		name        string
		yamlContent string
		expectError bool
		errorMsg    string
	}{
		{
			name: "valid filters with wildcard",
			yamlContent: `- hostname: "*"
  excludeLabels: ["COS_*", "HARV_*"]
  excludeVendors: ["longhorn"]`,
			expectError: false,
		},
		{
			name: "valid filters with specific hostname",
			yamlContent: `- hostname: "harvester1"
  excludeVendors: ["longhorn"]`,
			expectError: false,
		},
		{
			name: "invalid: empty hostname",
			yamlContent: `- hostname: ""
  excludeVendors: ["longhorn"]`,
			expectError: true,
			errorMsg:    "filter config at index 0 has empty hostname",
		},
		{
			name: "invalid: empty hostname in second config",
			yamlContent: `- hostname: "*"
  excludeVendors: ["longhorn"]
- hostname: ""
  excludeDevices: ["/dev/sda"]`,
			expectError: true,
			errorMsg:    "filter config at index 1 has empty hostname",
		},
		{
			name:        "invalid: malformed YAML",
			yamlContent: `invalid: yaml: content: [[[`,
			expectError: true,
			errorMsg:    "failed to parse YAML",
		},
		{
			name:        "valid: empty content",
			yamlContent: "",
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validator.validateFiltersYAML(tt.yamlContent)
			if tt.expectError {
				assert.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestValidateAutoProvisionYAML(t *testing.T) {
	validator := NewConfigMapValidator(nil)

	tests := []struct {
		name        string
		yamlContent string
		expectError bool
		errorMsg    string
	}{
		{
			name: "valid autoprovision with wildcard",
			yamlContent: `- hostname: "*"
  devices:
    - "/dev/sdc"
    - "/dev/sdd"`,
			expectError: false,
		},
		{
			name: "valid autoprovision with specific hostname",
			yamlContent: `- hostname: "harvester1"
  devices:
    - "/dev/sdc"`,
			expectError: false,
		},
		{
			name: "invalid: empty hostname",
			yamlContent: `- hostname: ""
  devices:
    - "/dev/sdc"`,
			expectError: true,
			errorMsg:    "autoprovision config at index 0 has empty hostname",
		},
		{
			name: "invalid: empty hostname in second config",
			yamlContent: `- hostname: "*"
  devices:
    - "/dev/sdc"
- hostname: ""
  devices:
    - "/dev/sdd"`,
			expectError: true,
			errorMsg:    "autoprovision config at index 1 has empty hostname",
		},
		{
			name:        "invalid: malformed YAML",
			yamlContent: `invalid: yaml: content: [[[`,
			expectError: true,
			errorMsg:    "failed to parse YAML",
		},
		{
			name:        "valid: empty content",
			yamlContent: "",
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validator.validateAutoProvisionYAML(tt.yamlContent)
			if tt.expectError {
				assert.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestValidateConfigMap(t *testing.T) {
	validator := NewConfigMapValidator(nil)

	tests := []struct {
		name        string
		configMap   *corev1.ConfigMap
		expectError bool
		errorMsg    string
	}{
		{
			name: "valid ConfigMap with both keys",
			configMap: &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "harvester-node-disk-manager",
					Namespace: "harvester-system",
				},
				Data: map[string]string{
					filter.FiltersConfigKey: `- hostname: "*"
  excludeVendors: ["longhorn"]`,
					filter.AutoProvisionConfigKey: `- hostname: "*"
  devices: ["/dev/sdc"]`,
				},
			},
			expectError: false,
		},
		{
			name: "invalid filters.yaml with empty hostname",
			configMap: &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "harvester-node-disk-manager",
					Namespace: "harvester-system",
				},
				Data: map[string]string{
					filter.FiltersConfigKey: `- hostname: ""
  excludeVendors: ["longhorn"]`,
				},
			},
			expectError: true,
			errorMsg:    "invalid filters.yaml",
		},
		{
			name: "invalid autoprovision.yaml with empty hostname",
			configMap: &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "harvester-node-disk-manager",
					Namespace: "harvester-system",
				},
				Data: map[string]string{
					filter.AutoProvisionConfigKey: `- hostname: ""
  devices: ["/dev/sdc"]`,
				},
			},
			expectError: true,
			errorMsg:    "invalid autoprovision.yaml",
		},
		{
			name: "non-target ConfigMap should be ignored",
			configMap: &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "some-other-configmap",
					Namespace: "harvester-system",
				},
				Data: map[string]string{
					"invalid": "should not be validated",
				},
			},
			expectError: false,
		},
		{
			name: "empty data should pass",
			configMap: &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "harvester-node-disk-manager",
					Namespace: "harvester-system",
				},
				Data: map[string]string{},
			},
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validator.validateConfigMap(nil, tt.configMap)
			if tt.expectError {
				assert.Error(t, err)
				if tt.errorMsg != "" {
					assert.Contains(t, err.Error(), tt.errorMsg)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestValidateProvisionedDevicesNotExcluded(t *testing.T) {
	newBd := func(name, node, devPath string, provision bool, phase diskv1.BlockDeviceProvisionPhase) *diskv1.BlockDevice {
		bd := &diskv1.BlockDevice{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "longhorn-system"}}
		bd.Spec.NodeName = node
		bd.Spec.Provision = provision
		bd.Status.ProvisionPhase = phase
		bd.Status.DeviceStatus.DevPath = devPath
		bd.Status.DeviceStatus.Details.Vendor = "ACME"
		return bd
	}
	bds := []*diskv1.BlockDevice{
		newBd("provisioned", "node1", "/dev/sdb", true, diskv1.ProvisionPhaseProvisioned),
		newBd("unprovisioned", "node1", "/dev/sdc", false, diskv1.ProvisionPhaseUnprovisioned),
		newBd("other-node", "node2", "/dev/sdd", true, diskv1.ProvisionPhaseProvisioned),
	}
	validator := NewConfigMapValidator(fake.NewBlockDeviceCache(bds))

	tests := []struct {
		name     string
		oldYAML  string
		newYAML  string
		errorMsg string
	}{
		{
			name: "excluding an unprovisioned device is allowed",
			newYAML: `- hostname: "node1"
  excludeDevices: ["/dev/sdc"]`,
		},
		{
			name: "excluding a provisioned device is rejected",
			newYAML: `- hostname: "node1"
  excludeDevices: ["/dev/sdb"]`,
			errorMsg: "provisioned (/dev/sdb on node node1",
		},
		{
			name: "filters only apply to the matching node",
			newYAML: `- hostname: "node1"
  excludeDevices: ["/dev/sdd"]`,
		},
		{
			name: "global vendor filter reports devices of all nodes",
			newYAML: `- hostname: "*"
  excludeVendors: ["acme"]`,
			errorMsg: "other-node (/dev/sdd on node node2",
		},
		{
			name: "device already excluded before is not reported",
			oldYAML: `- hostname: "node1"
  excludeDevices: ["/dev/sdb"]`,
			newYAML: `- hostname: "node1"
  excludeDevices: ["/dev/sdb", "/dev/sdc"]`,
		},
		{
			name:    "invalid old config excludes nothing",
			oldYAML: `invalid: yaml: [[[`,
			newYAML: `- hostname: "node1"
  excludeDevices: ["/dev/sdb"]`,
			errorMsg: "unprovision them first",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validator.validateProvisionedDevicesNotExcluded(tt.oldYAML, tt.newYAML)
			if tt.errorMsg == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, tt.errorMsg)
		})
	}

	// The check is wired into the validation of the ConfigMap.
	cm := func(filters string) *corev1.ConfigMap {
		return &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "harvester-node-disk-manager", Namespace: "harvester-system"},
			Data:       map[string]string{filter.FiltersConfigKey: filters},
		}
	}
	excludeSdb := `- hostname: "node1"
  excludeDevices: ["/dev/sdb"]`
	assert.ErrorContains(t, validator.validateConfigMap(nil, cm(excludeSdb)), "invalid filters.yaml")
	assert.NoError(t, validator.validateConfigMap(cm(excludeSdb), cm(excludeSdb)))

	otherNamespaceCM := cm(excludeSdb)
	otherNamespaceCM.Namespace = "default"
	assert.NoError(t, validator.validateConfigMap(nil, otherNamespaceCM))
}

func TestValidateConfigMapRejectsLabelFilterForScannerProducedBlockDevice(t *testing.T) {
	bd := blockdevice.GetDiskBlockDevice(&block.Disk{
		Name:  "sdb",
		Label: "DATA",
	}, "node1", "longhorn-system")
	bd.Name = "labeled-provisioned"
	bd.Spec.Provision = true
	bd.Status.ProvisionPhase = diskv1.ProvisionPhaseProvisioned

	validator := NewConfigMapValidator(fake.NewBlockDeviceCache([]*diskv1.BlockDevice{bd}))
	cm := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      harvesterNodeDiskManagerConfigMap,
			Namespace: filter.DefaultConfigMapNamespace,
		},
		Data: map[string]string{
			filter.FiltersConfigKey: `- hostname: "node1"
  excludeLabels: ["DATA"]`,
		},
	}

	err := validator.validateConfigMap(nil, cm)
	assert.ErrorContains(t, err, "labeled-provisioned")
}
