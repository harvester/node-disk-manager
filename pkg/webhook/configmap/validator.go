package configmap

import (
	"fmt"
	"sort"
	"strings"

	werror "github.com/harvester/webhook/pkg/error"
	"github.com/harvester/webhook/pkg/server/admission"
	admissionregv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"

	diskv1 "github.com/harvester/node-disk-manager/pkg/apis/harvesterhci.io/v1beta1"
	"github.com/harvester/node-disk-manager/pkg/filter"
	ctldiskv1 "github.com/harvester/node-disk-manager/pkg/generated/controllers/harvesterhci.io/v1beta1"
)

const (
	harvesterNodeDiskManagerConfigMap = "harvester-node-disk-manager"
)

type Validator struct {
	admission.DefaultValidator

	loader  *filter.ConfigMapLoader
	bdCache ctldiskv1.BlockDeviceCache
}

func NewConfigMapValidator(bdCache ctldiskv1.BlockDeviceCache) *Validator {
	// Create a loader instance for parsing YAML
	// The nil configMapClient and empty strings are fine since we only use the parse methods
	loader := filter.NewConfigMapLoader(nil, "", "", "", "", "")
	return &Validator{
		loader:  loader,
		bdCache: bdCache,
	}
}

func (v *Validator) Create(_ *admission.Request, newObj runtime.Object) error {
	cm := newObj.(*corev1.ConfigMap)
	return v.validateConfigMap(nil, cm)
}

func (v *Validator) Update(_ *admission.Request, oldObj runtime.Object, newObj runtime.Object) error {
	oldCm := oldObj.(*corev1.ConfigMap)
	cm := newObj.(*corev1.ConfigMap)
	return v.validateConfigMap(oldCm, cm)
}

func (v *Validator) validateConfigMap(oldCm, cm *corev1.ConfigMap) error {
	// Only validate the ConfigMap used by the filter loader.
	if cm.Name != harvesterNodeDiskManagerConfigMap || cm.Namespace != filter.DefaultConfigMapNamespace {
		return nil
	}

	// Validate filters.yaml if present
	if filtersYAML, exists := cm.Data[filter.FiltersConfigKey]; exists && filtersYAML != "" {
		if err := v.validateFiltersYAML(filtersYAML); err != nil {
			return werror.NewBadRequest(fmt.Sprintf("invalid %s: %v", filter.FiltersConfigKey, err))
		}
		oldFiltersYAML := ""
		if oldCm != nil {
			oldFiltersYAML = oldCm.Data[filter.FiltersConfigKey]
		}
		if err := v.validateProvisionedDevicesNotExcluded(oldFiltersYAML, filtersYAML); err != nil {
			return werror.NewBadRequest(fmt.Sprintf("invalid %s: %v", filter.FiltersConfigKey, err))
		}
	}

	// Validate autoprovision.yaml if present
	if autoProvYAML, exists := cm.Data[filter.AutoProvisionConfigKey]; exists && autoProvYAML != "" {
		if err := v.validateAutoProvisionYAML(autoProvYAML); err != nil {
			return werror.NewBadRequest(fmt.Sprintf("invalid %s: %v", filter.AutoProvisionConfigKey, err))
		}
	}

	return nil
}

// validateFiltersYAML validates the filters.yaml content
// First pass: ensure it can be parsed
// Second pass: ensure no hostname is empty string
func (v *Validator) validateFiltersYAML(yamlContent string) error {
	// First pass: try to parse the YAML
	configs, err := v.loader.ParseFilterConfigs(yamlContent)
	if err != nil {
		return fmt.Errorf("failed to parse YAML: %w", err)
	}

	// Second pass: validate no empty hostname
	for i, config := range configs {
		if config.Hostname == "" {
			return fmt.Errorf("filter config at index %d has empty hostname, which is not allowed", i)
		}
	}

	return nil
}

// validateProvisionedDevicesNotExcluded rejects filters which newly exclude a
// block device that is provisioned or about to be provisioned. The scanner
// would otherwise treat the device as gone and mark it inactive, while it
// stays mounted and in use, and it would not be mounted again after a reboot.
// Such a device has to be unprovisioned before it can be excluded.
//
// Devices that are already excluded by the old filters are not reported, so
// that unrelated changes are still possible in that case.
//
// The check relies on the BD status, so it is best effort.
func (v *Validator) validateProvisionedDevicesNotExcluded(oldYAML, newYAML string) error {
	if v.bdCache == nil {
		return nil
	}

	newConfigs, err := v.loader.ParseFilterConfigs(newYAML)
	if err != nil {
		return fmt.Errorf("failed to parse YAML: %w", err)
	}
	var oldConfigs []filter.FilterConfig
	if oldYAML != "" {
		// An invalid old config excludes nothing.
		if oldConfigs, err = v.loader.ParseFilterConfigs(oldYAML); err != nil {
			oldConfigs = nil
		}
	}

	bds, err := v.bdCache.List(corev1.NamespaceAll, labels.Everything())
	if err != nil {
		return fmt.Errorf("failed to list block devices: %w", err)
	}

	var conflicts []string
	for _, bd := range bds {
		if !filter.IsExcludeProtected(bd) {
			continue
		}
		filterName, rules, matched := v.matchFilters(bd, newConfigs)
		if !matched {
			continue
		}
		if _, _, matchedBefore := v.matchFilters(bd, oldConfigs); matchedBefore {
			continue
		}
		conflicts = append(conflicts, fmt.Sprintf("%s (%s on node %s, matched by %s with %s)",
			bd.Name, bd.Status.DeviceStatus.DevPath, bd.Spec.NodeName, filterName, rules))
	}
	if len(conflicts) == 0 {
		return nil
	}
	sort.Strings(conflicts)
	return fmt.Errorf("the filters exclude provisioned block devices, unprovision them first: %s", strings.Join(conflicts, "; "))
}

func (v *Validator) matchFilters(bd *diskv1.BlockDevice, configs []filter.FilterConfig) (string, string, bool) {
	if len(configs) == 0 {
		return "", "", false
	}
	deviceFilter, vendorFilter, pathFilter, labelFilter := v.loader.MergeFilterConfigsForNode(configs, bd.Spec.NodeName)
	return filter.MatchUserExcludeFilters(bd, deviceFilter, vendorFilter, pathFilter, labelFilter)
}

// validateAutoProvisionYAML validates the autoprovision.yaml content
// First pass: ensure it can be parsed
// Second pass: ensure no hostname is empty string
func (v *Validator) validateAutoProvisionYAML(yamlContent string) error {
	// First pass: try to parse the YAML
	configs, err := v.loader.ParseAutoProvisionConfigs(yamlContent)
	if err != nil {
		return fmt.Errorf("failed to parse YAML: %w", err)
	}

	// Second pass: validate no empty hostname
	for i, config := range configs {
		if config.Hostname == "" {
			return fmt.Errorf("autoprovision config at index %d has empty hostname, which is not allowed", i)
		}
	}

	return nil
}

func (v *Validator) Resource() admission.Resource {
	return admission.Resource{
		Names:      []string{"configmaps"},
		Scope:      admissionregv1.NamespacedScope,
		APIGroup:   corev1.SchemeGroupVersion.Group,
		APIVersion: corev1.SchemeGroupVersion.Version,
		ObjectType: &corev1.ConfigMap{},
		OperationTypes: []admissionregv1.OperationType{
			admissionregv1.Create,
			admissionregv1.Update,
		},
	}
}
