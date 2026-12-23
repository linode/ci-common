package fakelinode

import (
	"encoding/json"

	"github.com/linode/linodego/v3"
)

// FilterRegions applies the fake's list filtering rules to regions.
func FilterRegions(regions []linodego.Region, filter string) ([]linodego.Region, error) {
	return filterResources(regions, filter)
}

// filterResources validates a filter before applying it to a snapshot.
func filterResources[T any](resources []T, raw string) ([]T, error) {
	if raw == "" {
		return resources, nil
	}
	var filter map[string]any
	if err := json.Unmarshal([]byte(raw), &filter); err != nil || filter == nil {
		return nil, invalidVolume("invalid filter")
	}
	schema, err := filterSchema[T]()
	if err != nil {
		return nil, err
	}
	if err := validateFilter(schema, filter); err != nil {
		return nil, err
	}
	result := make([]T, 0, len(resources))
	for _, resource := range resources {
		fields, err := filterFields(resource)
		if err != nil {
			return nil, err
		}
		if matchFilter(fields, filter) {
			result = append(result, resource)
		}
	}
	return result, nil
}

func validateFilter(schema, filter map[string]any) error {
	for key, condition := range filter {
		field, ok := schema[key]
		if !ok {
			return invalidVolume("unsupported filter field")
		}
		if _, object := field.(map[string]any); object {
			return invalidVolume("unsupported filter field")
		}
		if err := validateCondition(field, condition); err != nil {
			return err
		}
	}
	return nil
}

func validateCondition(field, condition any) error {
	operators, ok := condition.(map[string]any)
	if !ok {
		if !filterScalar(condition) {
			return invalidVolume("invalid filter value")
		}
		return nil
	}
	if len(operators) != 1 {
		return invalidVolume("invalid filter operator")
	}
	for operator, value := range operators {
		if !filterScalar(value) {
			return invalidVolume("invalid filter value")
		}
		switch operator {
		case "+eq", "+neq":
		case "+contains":
			if _, ok := field.([]any); !ok {
				return invalidVolume("contains requires an array field")
			}
		default:
			return invalidVolume("unsupported filter operator")
		}
	}
	return nil
}

func filterScalar(value any) bool {
	switch value.(type) {
	case nil, string, float64, bool:
		return true
	default:
		return false
	}
}

// filterSchema lists the top-level fields supported for each resource type.
func filterSchema[T any]() (map[string]any, error) {
	var value T
	switch any(value).(type) {
	case linodego.Volume:
		return map[string]any{
			"id": float64(0), "label": "", "status": "", "region": "", "size": float64(0),
			"linode_id": float64(0), "filesystem_path": "", "tags": []any{}, "hardware_type": "",
			"linode_label": "", "io_ready": false, "encryption": "", "locks": []any{},
		}, nil
	case linodego.Instance:
		return map[string]any{
			"id": float64(0), "region": "", "image": "", "group": "", "ipv4": []any{}, "ipv6": "",
			"label": "", "type": "", "status": "", "has_user_data": false, "hypervisor": "", "host_uuid": "",
			"watchdog_enabled": false, "tags": []any{}, "disk_encryption": "", "lke_cluster_id": float64(0),
			"capabilities": []any{}, "interface_generation": "", "maintenance_policy": "", "locks": []any{},
		}, nil
	case linodego.Region:
		return map[string]any{
			"id": "", "country": "", "capabilities": []any{}, "status": "", "label": "", "site_type": "",
		}, nil
	case linodego.InstanceDisk:
		return map[string]any{
			"id": float64(0), "label": "", "status": "", "size": float64(0), "filesystem": "", "disk_encryption": "",
		}, nil
	default:
		return nil, invalidVolume("unsupported filter resource")
	}
}

func filterFields(value any) (map[string]any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	return fields, nil
}

func matchFilter(fields, filter map[string]any) bool {
	for key, condition := range filter {
		actual := fields[key]
		if operators, ok := condition.(map[string]any); ok {
			for operator, value := range operators {
				matched := equalFilterValues(actual, value)
				if (operator == "+neq" && matched) || (operator != "+neq" && !matched) {
					return false
				}
			}
		} else if !equalFilterValues(actual, condition) {
			return false
		}
	}
	return true
}

func equalFilterValues(actual, expected any) bool {
	if values, ok := actual.([]any); ok {
		for _, value := range values {
			if equalFilterValues(value, expected) {
				return true
			}
		}
		return false
	}
	return actual == expected
}
