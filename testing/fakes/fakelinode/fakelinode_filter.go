package fakelinode

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net"
	"strings"

	"github.com/linode/linodego/v3"
)

func compareResourceFields[T any](left, right T, field string) int {
	leftData, leftErr := json.Marshal(left)
	rightData, rightErr := json.Marshal(right)
	if leftErr != nil || rightErr != nil {
		return 0
	}
	var leftFields, rightFields map[string]any
	if json.Unmarshal(leftData, &leftFields) != nil || json.Unmarshal(rightData, &rightFields) != nil {
		return 0
	}
	leftValue, _ := filterField(leftFields, field)
	rightValue, _ := filterField(rightFields, field)
	if leftNumber, ok := leftValue.(float64); ok {
		if rightNumber, ok := rightValue.(float64); ok {
			return cmp.Compare(leftNumber, rightNumber)
		}
	}
	return cmp.Compare(fmt.Sprint(leftValue), fmt.Sprint(rightValue))
}

// FilterRegions applies the fake's list filtering rules to regions.
func FilterRegions(regions []linodego.Region, filter string) ([]linodego.Region, error) {
	filtered, _, _, err := filterResources(regions, filter)
	return filtered, err
}

// filterResources applies the API's JSON filtering and ordering to a snapshot.
func filterResources[T any](resources []T, raw string) (result []T, orderBy string, descending bool, err error) {
	if raw == "" {
		return resources, "", false, nil
	}
	var filter map[string]any
	if err := json.Unmarshal([]byte(raw), &filter); err != nil || filter == nil {
		return nil, "", false, invalidVolume("invalid filter")
	}
	schema, err := filterSchema[T]()
	if err != nil {
		return nil, "", false, err
	}
	if err := validateFilter(schema, filter); err != nil {
		return nil, "", false, err
	}
	orderBy, descending, err = filterOrder(filter)
	if err != nil {
		return nil, "", false, err
	}
	result = make([]T, 0, len(resources))
	for _, resource := range resources {
		data, err := json.Marshal(resource)
		if err != nil {
			return nil, "", false, err
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			return nil, "", false, err
		}
		match, err := matchFilter(fields, filter)
		if err != nil {
			return nil, "", false, err
		}
		if match {
			result = append(result, resource)
		}
	}
	return result, orderBy, descending, nil
}

// validateFilter checks every branch before matching any resources.
func validateFilter(schema, filter map[string]any) error {
	orderBy, _, err := filterOrder(filter)
	if err != nil {
		return err
	}
	if orderBy != "" {
		if _, ok := filterField(schema, orderBy); !ok {
			return invalidVolume("unknown sort field")
		}
	}
	for key, expected := range filter {
		switch key {
		case "+order", "+order_by":
			continue
		case "+and", "+or":
			if err := validateFilterConditions(schema, expected); err != nil {
				return err
			}
		default:
			if err := validateFilterField(schema, key, expected); err != nil {
				return err
			}
		}
	}
	return nil
}

func validateFilterConditions(schema map[string]any, expected any) error {
	conditions, ok := expected.([]any)
	if !ok {
		return invalidVolume("invalid filter conditions")
	}
	for _, condition := range conditions {
		nested, ok := condition.(map[string]any)
		if !ok {
			return invalidVolume("invalid filter condition")
		}
		if err := validateFilter(schema, nested); err != nil {
			return err
		}
	}
	return nil
}

func validateFilterField(schema map[string]any, field string, expected any) error {
	fieldType, ok := filterField(schema, field)
	if !ok {
		return invalidVolume("unknown filter field")
	}
	ops, ok := expected.(map[string]any)
	if !ok {
		return nil
	}
	for op, value := range ops {
		if err := validateFilterOperator(fieldType, op, value); err != nil {
			return err
		}
	}
	return nil
}

func validateFilterOperator(fieldValue any, op string, expected any) error {
	switch op {
	case "+eq", "+neq":
		return nil
	case "+contains":
		if _, ok := fieldValue.([]any); ok {
			return nil
		}
		_, fieldOK := fieldValue.(string)
		_, operandOK := expected.(string)
		if !fieldOK || !operandOK {
			return invalidVolume("invalid contains filter")
		}
		return nil
	case "+gt", "+gte", "+lt", "+lte":
		_, fieldOK := fieldValue.(float64)
		_, operandOK := expected.(float64)
		if !fieldOK || !operandOK {
			return invalidVolume("invalid numeric filter")
		}
		return nil
	default:
		return invalidVolume("unsupported filter operator")
	}
}

// filterSchema provides non-nil nested values so validation does not depend on stored resources.
func filterSchema[T any]() (map[string]any, error) {
	var value T
	var sample any = value
	switch any(value).(type) {
	case linodego.Volume:
		sample = linodego.Volume{LinodeID: new(int), Tags: []string{}, Locks: []linodego.LockType{}}
	case linodego.Instance:
		backups := &linodego.InstanceBackup{Available: true, Enabled: true}
		backups.Schedule.Day = "day"
		backups.Schedule.Window = "window"
		sample = linodego.Instance{
			Alerts:         &linodego.InstanceAlert{SystemAlerts: []int{0}, UserAlerts: []int{0}},
			Backups:        backups,
			IPv4:           []net.IP{},
			Specs:          &linodego.InstanceSpec{},
			PlacementGroup: &linodego.InstancePlacementGroup{MigratingTo: new(int)},
			Tags:           []string{},
			Capabilities:   []string{},
			Locks:          []linodego.LockType{},
		}
	case linodego.Region:
		sample = linodego.Region{
			Capabilities: []string{},
			Monitors: linodego.RegionMonitors{
				Alerts:  []string{},
				Metrics: []string{},
			},
			PlacementGroupLimits: &linodego.RegionPlacementGroupLimits{},
		}
	}
	data, err := json.Marshal(sample)
	if err != nil {
		return nil, err
	}
	var schema map[string]any
	if err := json.Unmarshal(data, &schema); err != nil {
		return nil, err
	}
	return schema, nil
}

func filterOrder(filter map[string]any) (orderBy string, descending bool, err error) {
	order := ""
	if value, exists := filter["+order_by"]; exists {
		var ok bool
		orderBy, ok = value.(string)
		if !ok {
			return "", false, invalidVolume("invalid sort field")
		}
	}
	if value, exists := filter["+order"]; exists {
		var ok bool
		order, ok = value.(string)
		if !ok {
			return "", false, invalidVolume("invalid sort order")
		}
	}
	if order != "" && order != "asc" && order != "desc" {
		return "", false, invalidVolume("invalid sort order")
	}
	return orderBy, order == "desc", nil
}

func matchFilter(fields, filter map[string]any) (bool, error) {
	for key, expected := range filter {
		var matched bool
		var err error
		switch key {
		case "+order", "+order_by":
			continue
		case "+and", "+or":
			matched, err = matchFilterConditions(fields, expected, key == "+and")
		default:
			matched, err = matchFilterField(fields, key, expected)
		}
		if err != nil || !matched {
			return false, err
		}
	}
	return true, nil
}

func matchFilterConditions(fields map[string]any, expected any, and bool) (bool, error) {
	conditions, ok := expected.([]any)
	if !ok {
		return false, invalidVolume("invalid filter conditions")
	}
	matched := and
	for _, condition := range conditions {
		nested, ok := condition.(map[string]any)
		if !ok {
			return false, invalidVolume("invalid filter condition")
		}
		yes, err := matchFilter(fields, nested)
		if err != nil {
			return false, err
		}
		if and {
			matched = matched && yes
		} else {
			matched = matched || yes
		}
	}
	return matched, nil
}

func matchFilterField(fields map[string]any, key string, expected any) (bool, error) {
	actual, ok := filterField(fields, key)
	if !ok {
		return false, invalidVolume("unknown filter field")
	}
	ops, ok := expected.(map[string]any)
	if !ok {
		return compareFilter(actual, expected, "+eq")
	}
	for op, value := range ops {
		yes, err := compareFilter(actual, value, op)
		if err != nil || !yes {
			return false, err
		}
	}
	return true, nil
}

func filterField(fields map[string]any, path string) (any, bool) {
	var value any = fields
	for _, name := range strings.Split(path, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = object[name]
		if !ok {
			return nil, false
		}
	}
	return value, true
}

func compareFilter(actual, expected any, operator string) (bool, error) {
	if values, ok := actual.([]any); ok && (operator == "+eq" || operator == "+contains") {
		return compareFilterArray(values, expected)
	}
	switch operator {
	case "+eq":
		return equalFilterValues(actual, expected), nil
	case "+neq":
		matched, err := compareFilter(actual, expected, "+eq")
		return !matched, err
	case "+contains":
		if actual == nil {
			return false, nil
		}
		value, ok := actual.(string)
		needle, valid := expected.(string)
		if !ok || !valid {
			return false, invalidVolume("invalid contains filter")
		}
		return strings.Contains(value, needle), nil
	case "+gt", "+gte", "+lt", "+lte":
		return compareFilterNumber(actual, expected, operator)
	default:
		return false, invalidVolume("unsupported filter operator")
	}
}

func compareFilterNumber(actual, expected any, operator string) (bool, error) {
	value, ok := actual.(float64)
	bound, valid := expected.(float64)
	if !ok || !valid {
		return false, invalidVolume("invalid numeric filter")
	}
	switch operator {
	case "+gt":
		return value > bound, nil
	case "+gte":
		return value >= bound, nil
	case "+lt":
		return value < bound, nil
	default:
		return value <= bound, nil
	}
}

func compareFilterArray(values []any, expected any) (bool, error) {
	for _, value := range values {
		matched, err := compareFilter(value, expected, "+eq")
		if err != nil || matched {
			return matched, err
		}
	}
	return false, nil
}

func equalFilterValues(actual, expected any) bool {
	switch value := actual.(type) {
	case nil:
		return expected == nil
	case string:
		other, ok := expected.(string)
		return ok && value == other
	case float64:
		other, ok := expected.(float64)
		return ok && value == other
	case bool:
		other, ok := expected.(bool)
		return ok && value == other
	default:
		return false
	}
}
