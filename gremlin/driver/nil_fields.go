package driver

import (
	"reflect"
	"slices"
)

// propertiesToClear returns the sorted, unique names in nilFields that an
// update can drop. The id and the tracked last-modified property are never
// cleared. Two fields can share a tag (for example an embedded field and an
// outer field), so a property that another field writes is not cleared.
func propertiesToClear(
	schema *typeSchema, nilFields []string, mapValue map[string]any,
) []string {
	nilFields = slices.DeleteFunc(nilFields, func(name string) bool {
		_, written := mapValue[name]
		return written || name == "id" || name == schema.lastModifiedProperty
	})
	slices.Sort(nilFields)
	return slices.Compact(nilFields)
}

// propertyNamesToDrop returns the sorted names of the properties that a
// vertex update drops before it writes: every slice property, so that stale
// elements do not stay, and every property of a nil pointer field, so that
// the stored value is cleared. The sort makes the traversal deterministic.
func propertyNamesToDrop(propertyMap map[string]any, nilFields []string) []any {
	names := slices.Clone(nilFields)
	for k, v := range propertyMap {
		if reflect.ValueOf(v).Kind() == reflect.Slice {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	return anyNames(names)
}

// anyNames converts property names to the []any that Properties() takes.
func anyNames(names []string) []any {
	result := make([]any, len(names))
	for i, name := range names {
		result[i] = name
	}
	return result
}
