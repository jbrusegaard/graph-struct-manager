package driver

import (
	"reflect"
	"slices"
)

// propertiesToClear returns the sorted, unique property names that an
// update drops. A name is dropped only when all of these are true:
//   - A nil field with the name has dropnil, or dropAllNil is true. Only
//     pointer fields reach this function without dropnil.
//   - No field with the name wrote a value.
//   - No field with the name was skipped by omitempty. Two fields can share a
//     tag (an embedded field and an outer field), and omitempty keeps the
//     stored value.
//   - The name is not the tracked last-modified property.
//
// The id needs no check: an update with a nil id fails before it uses the names.
func propertiesToClear(
	schema *typeSchema,
	nilFields []*fieldSchema,
	omittedFields []string,
	mapValue map[string]any,
	dropAllNil bool,
) []string {
	names := make([]string, 0, len(nilFields))
	for _, field := range nilFields {
		if !field.dropNil && !dropAllNil {
			continue
		}
		_, written := mapValue[field.tagName]
		if written || slices.Contains(omittedFields, field.tagName) ||
			field.tagName == schema.lastModifiedProperty {
			continue
		}
		names = append(names, field.tagName)
	}
	slices.Sort(names)
	// Two nil fields with dropnil can share a tag.
	return slices.Compact(names)
}

// isNilDropNilCollection reports whether the field is a nil slice or a nil
// map with the dropnil tag option. Such a field is not written and acts like
// a nil pointer: without the check, an update writes an empty list or a null
// value instead of a drop. An empty non-nil slice or map is not nil, so it is
// written. Config.DropNilPointers does not apply here: it covers pointers only.
func isNilDropNilCollection(field *fieldSchema, value reflect.Value) bool {
	if !field.dropNil {
		return false
	}
	kind := value.Kind()
	return (kind == reflect.Slice || kind == reflect.Map) && value.IsNil()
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
