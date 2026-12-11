package driver

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

var (
	anonymousTraversal = gremlingo.T__
	P                  = gremlingo.P
	Order              = gremlingo.Order
	Scope              = gremlingo.Scope
)

type GremlinOrder int

const (
	Asc GremlinOrder = iota
	Desc
)

// getStructName takes a generic type T, confirms it's a struct, and returns its name
func getStructName[T any]() (string, error) {
	var s T
	t := reflect.TypeOf(s)
	// Check if T is a struct type
	if t.Kind() != reflect.Struct {
		return "", fmt.Errorf("type %s is not a struct, it's a %s", t.Name(), t.Kind())
	}
	return t.Name(), nil
}

// NarrowedProperty records a gremlin property that arrived with several values
// for a field that holds one. The first value was kept and Discarded counts
// the rest.
type NarrowedProperty struct {
	Property  string
	Field     string
	Discarded int
}

// UnloadGremlinResultIntoStruct unloads a gremlin result into a struct
// it will recursively unload the result into the struct
// v any must be a pointer to a struct
// result *gremlingo.Result is the gremlin result to unload which must be a map
// note the struct must have gremlin tags on the fields to be unloaded
func UnloadGremlinResultIntoStruct(
	v any,
	result *gremlingo.Result,
) error {
	_, err := unloadGremlinResultReporting(v, result)
	return err
}

// UnloadGremlinResultIntoStructReportingNarrowed is UnloadGremlinResultIntoStruct
// and additionally reports the properties whose extra values were discarded to
// fit a single-valued field, so callers holding a logger can surface them.
func UnloadGremlinResultIntoStructReportingNarrowed(
	v any,
	result *gremlingo.Result,
) ([]NarrowedProperty, error) {
	report, err := unloadGremlinResultReporting(v, result)
	if err != nil {
		return nil, err
	}
	return report.narrowed, nil
}

// unloadGremlinResultReporting unloads a gremlin result into v and returns
// the full report. The Query read paths log this report.
func unloadGremlinResultReporting(v any, result *gremlingo.Result) (unloadReport, error) {
	if result == nil {
		return unloadReport{}, errors.New("gremlin result is nil")
	}
	mapResult, ok := result.GetInterface().(map[any]any)
	if !ok {
		return unloadReport{}, errors.New("result is not a map")
	}
	return unloadGremlinMapIntoStruct(v, mapResult)
}

// unloadGremlinMapIntoStruct unloads a gremlin result map into a struct.
// v must be a non-nil pointer to a struct with gremlin tags on the fields.
func unloadGremlinMapIntoStruct(v any, mapResult map[any]any) (unloadReport, error) {
	// make string map
	stringMap := make(map[string]any, len(mapResult))
	for key, value := range mapResult {
		keyStr, keyOk := key.(string)
		if !keyOk {
			return unloadReport{}, errors.New("gremlin key is not a string")
		}
		stringMap[keyStr] = value
	}
	rv := reflect.ValueOf(v)

	if rv.Kind() != reflect.Pointer {
		return unloadReport{}, errors.New("v must be a pointer")
	}

	if rv.IsNil() {
		return unloadReport{}, errors.New("v must be a non-nil pointer")
	}

	elem := rv.Elem()
	if elem.Kind() != reflect.Struct {
		return unloadReport{}, errors.New("v must point to a struct")
	}

	unmappedCollector, collectUnmapped := v.(gsmtypes.UnmappedPropertiesType)
	var usedKeys map[string]struct{}
	if collectUnmapped {
		usedKeys = make(map[string]struct{}, len(stringMap))
	}

	report, err := unloadSchemaFields(elem, stringMap, usedKeys)
	if err != nil {
		return unloadReport{}, err
	}

	if collectUnmapped {
		extras := make(map[string]any, len(stringMap))
		for key, value := range stringMap {
			if _, ok := usedKeys[key]; ok {
				continue
			}
			extras[key] = value
		}
		unmappedCollector.SetUnmappedProperties(extras)
	}
	return report, nil
}

// unloadEdgeField loads a gremlinEdge field from the preloaded value keyed by
// the Go field name, recording the key as used when a used-keys set is being
// tracked. Missing keys leave the field untouched.
func unloadEdgeField(
	fieldSchema *fieldSchema,
	field reflect.Value,
	stringMap map[string]any,
	usedKeys map[string]struct{},
	report *unloadReport,
) {
	value, ok := stringMap[fieldSchema.goName]
	if !ok {
		return
	}
	if usedKeys != nil {
		usedKeys[fieldSchema.goName] = struct{}{}
	}
	setEdgeFieldFromValue(field, fieldSchema.goName, value, report)
}

// unloadSchemaFields sets struct fields from the gremlin result map using
// the cached field plan. Keys consumed by mapped fields are recorded in
// usedKeys when it is non-nil. The returned report lists the properties
// that were narrowed or skipped.
func unloadSchemaFields(
	elem reflect.Value,
	stringMap map[string]any,
	usedKeys map[string]struct{},
) (unloadReport, error) {
	var report unloadReport

	schema := schemaFor(elem.Type())
	for i := range schema.unloadFields {
		fieldSchema := &schema.unloadFields[i]
		field := elem.FieldByIndex(fieldSchema.index)
		if !field.CanInterface() || !field.CanSet() {
			continue
		}

		// gremlinEdge fields are loaded via Preload and keyed by the Go field name.
		if fieldSchema.isEdge {
			unloadEdgeField(fieldSchema, field, stringMap, usedKeys, &report)
			continue
		}

		selectedKey, ok := selectGremlinKey(
			fieldSchema.tagName,
			fieldSchema.subTraversalTag,
			stringMap,
		)
		if !ok {
			continue
		}
		if usedKeys != nil {
			usedKeys[selectedKey] = struct{}{}
		}
		if fieldSchema.isDeserializer {
			if err := deserializeGremlinValue(field, stringMap[selectedKey]); err != nil {
				return unloadReport{}, fmt.Errorf(
					"deserialize property %q into field %s: %w",
					selectedKey, fieldSchema.goName, err,
				)
			}
			continue
		}
		discarded, skipErr := setFieldFromValue(field, stringMap[selectedKey])
		report.recordNarrowed(selectedKey, fieldSchema.goName, discarded)
		if skipErr != nil {
			report.recordSkipped(
				selectedKey, fieldSchema.goName, skipErr, leftOutOfSave(fieldSchema, field),
			)
		}
	}
	return report, nil
}

// serializeGremlinValue converts a field value whose type implements
// gsmtypes.SerializerType into its string gremlin representation.
// Non-addressable values with pointer-receiver implementations are copied so
// the method can be invoked.
func serializeGremlinValue(rv reflect.Value) (string, error) {
	serializer, ok := reflect.TypeAssert[gsmtypes.SerializerType](rv)
	if !ok && rv.CanAddr() {
		serializer, ok = reflect.TypeAssert[gsmtypes.SerializerType](rv.Addr())
	}
	if !ok {
		ptr := reflect.New(rv.Type())
		ptr.Elem().Set(rv)
		serializer, ok = reflect.TypeAssert[gsmtypes.SerializerType](ptr)
		if !ok {
			return "", fmt.Errorf("type %s does not implement gsmtypes.SerializerType", rv.Type())
		}
	}
	serialized, err := serializer.SerializeGremlinValue()
	if err != nil {
		return "", fmt.Errorf("serialize %s: %w", rv.Type(), err)
	}
	return serialized, nil
}

// maybeSerializeValue serializes value when it implements
// gsmtypes.SerializerType, directly or through its pointer method set. The
// second return reports whether serialization happened; values that do not
// implement the interface pass through unchanged.
func maybeSerializeValue(value any) (any, bool, error) {
	if value == nil {
		return value, false, nil
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.Pointer && rv.IsNil() {
		return value, false, nil
	}
	if serializer, ok := value.(gsmtypes.SerializerType); ok {
		serialized, err := serializer.SerializeGremlinValue()
		if err != nil {
			return nil, true, fmt.Errorf("serialize %T: %w", value, err)
		}
		return serialized, true, nil
	}
	if rv.Kind() == reflect.Pointer ||
		!reflect.PointerTo(rv.Type()).Implements(serializerInterfaceType) {
		return value, false, nil
	}
	serialized, err := serializeGremlinValue(rv)
	return serialized, true, err
}

// deserializeGremlinValue loads a raw gremlin property value into a field
// whose type implements gsmtypes.DeserializerType. Pointer fields are
// allocated before delegating to the implementation.
func deserializeGremlinValue(field reflect.Value, value any) error {
	target := field
	if field.Kind() == reflect.Pointer {
		target = reflect.New(field.Type().Elem()).Elem()
	}
	deserializer, ok := reflect.TypeAssert[gsmtypes.DeserializerType](target.Addr())
	if !ok {
		return fmt.Errorf("type %s does not implement gsmtypes.DeserializerType", field.Type())
	}
	if err := deserializer.DeserializeGremlinValue(value); err != nil {
		return fmt.Errorf("deserialize into %s: %w", field.Type(), err)
	}
	if field.Kind() == reflect.Pointer {
		field.Set(target.Addr())
	}
	return nil
}

var unmappedPropertiesType = reflect.TypeFor[gsmtypes.UnmappedPropertiesType]()

func typeImplementsUnmappedProperties(rt reflect.Type) bool {
	if rt == nil {
		return false
	}
	if rt.Implements(unmappedPropertiesType) {
		return true
	}
	if rt.Kind() != reflect.Pointer && reflect.PointerTo(rt).Implements(unmappedPropertiesType) {
		return true
	}
	return false
}

func selectGremlinKey(tagName, subTraversalTag string, stringMap map[string]any) (string, bool) {
	// Pick the key to use (subtraversal wins if present in the result).
	if subTraversalTag != "" && subTraversalTag != "-" {
		if _, ok := stringMap[subTraversalTag]; ok {
			return subTraversalTag, true
		}
	}
	if tagName != "" && tagName != "-" {
		if _, ok := stringMap[tagName]; ok {
			return tagName, true
		}
	}
	return "", false
}

// setFieldFromValue assigns a gremlin property value to a struct field. The
// returned count is the number of values that were discarded to fit a
// multi-valued property into a single-valued field, and is zero in every
// other case. The returned error is a *notFitError when the value, or some
// elements of a list value, did not fit and were skipped.
func setFieldFromValue(field reflect.Value, value any) (int, error) {
	// Gremlin results are external data: nil, or a typed-nil pointer, carries
	// no value to assign and is skipped instead of converted. Unconvertible
	// values are likewise skipped rather than panicked on. The caller reports
	// them, because the next Save writes the zero value back.
	src := concreteValue(reflect.ValueOf(value))
	if !src.IsValid() {
		return 0, nil
	}

	// Nullable properties are modelled as pointer fields: convert to the
	// element type and allocate, otherwise the value is silently dropped.
	fieldType := field.Type()
	isPointer := fieldType.Kind() == reflect.Pointer
	targetType := fieldType
	if isPointer {
		targetType = fieldType.Elem()
	}

	converted, discarded, skipErr := convertFieldValue(targetType, src)
	if !converted.IsValid() {
		return discarded, skipErr
	}
	if isPointer {
		field.Set(allocatePointer(targetType, converted))

		return discarded, skipErr
	}
	field.Set(converted)

	return discarded, skipErr
}

// allocatePointer wraps converted in a new pointer to elemType, which must be
// converted's type.
func allocatePointer(elemType reflect.Type, converted reflect.Value) reflect.Value {
	pointer := reflect.New(elemType)
	pointer.Elem().Set(converted)
	return pointer
}

// concreteValue unwraps interfaces and non-nil pointers down to the value
// beneath them. Nil at any level yields an invalid value, which callers skip.
func concreteValue(v reflect.Value) reflect.Value {
	for v.IsValid() {
		switch v.Kind() { //nolint:exhaustive // only wrappers are unwrapped
		case reflect.Interface, reflect.Pointer:
			if v.IsNil() {
				return reflect.Value{}
			}
			v = v.Elem()
		default:
			return v
		}
	}
	return v
}

// safeConvertible reports whether a value of type from may be silently
// converted to type t. Go classifies string <-> []rune (which is []int32) as
// convertible, but that conversion is a code-point mapping, not a parse:
// "80" would load into []int32 as {56, 48}. Only that case is blocked;
// everything else ConvertibleTo allows — numeric widening/narrowing,
// []byte <-> string, boxing into any — stays through.
// Integer -> string is handled with decimal formatting by convertValue.
func safeConvertible(from, t reflect.Type) bool {
	if !from.ConvertibleTo(t) {
		return false
	}
	if from.Kind() == reflect.String && t.Kind() == reflect.Slice ||
		from.Kind() == reflect.Slice && t.Kind() == reflect.String {
		other := t
		if from.Kind() == reflect.Slice {
			other = from
		}
		return other.Elem().Kind() == reflect.Uint8
	}
	return true
}

// convertValue converts src to type t, rendering numeric sources (signed,
// unsigned, and floating point) as decimal text when the target is a string —
// reflect's own conversion is a rune mapping, so int32(42) would become "*"
// and int64(2026) would become "ߪ". Formatting the digits keeps the load ->
// save round trip lossless: a skipped field would save its zero value back
// over the stored number. fmt.Sprint's %v is the shortest representation
// that reads back as the same value (8.0 renders "8", 3.5 renders "3.5").
// byte (uint8) is the exception: Go's byte-to-string conversion yields the
// character (byte('A') is "A"), which is the intended semantics and keeps a
// []byte element-wise into a []string field loading as characters, so it
// stays on the plain Convert path.
// A numeric conversion that would load a number with no relation to the
// stored value is refused (see checkNumericFit), because reflect wraps it
// without an error. A refused conversion returns a *notFitError.
func convertValue(src reflect.Value, t reflect.Type) (reflect.Value, error) {
	if !src.IsValid() {
		return reflect.Value{}, newNotFitError(nil, fitNoValue, "no value for %s", t)
	}
	if src.Kind() == reflect.Slice && t.Kind() == reflect.Array && src.Len() != t.Len() {
		// Slice-to-array conversion panics on a length mismatch; leave the
		// field untouched instead. Covers slice elements as well as fields.
		return reflect.Value{}, newNotFitError(
			src.Type(), fitLength, "%d values do not fit %s", src.Len(), t,
		)
	}
	if t.Kind() == reflect.String && src.Kind() != reflect.Uint8 &&
		(src.CanInt() || src.CanUint() || src.CanFloat()) {
		text := fmt.Sprint(src.Interface())
		return reflect.ValueOf(text).Convert(t), nil
	}
	if !safeConvertible(src.Type(), t) {
		return reflect.Value{}, newNotFitError(
			src.Type(), fitCannotConvert, "cannot convert %s to %s", storedDescription(src), t,
		)
	}
	if err := checkNumericFit(src, t); err != nil {
		return reflect.Value{}, err
	}
	return src.Convert(t), nil
}

// convertFieldValue converts src into a value of t. Slices are converted
// element-wise, keeping the zero value for elements that cannot convert and
// allocating a pointer for elements that convert to a pointer element's base
// type, and a single value is wrapped in a one-element slice when the target
// is a slice. A multi-valued property arriving at a single-valued field keeps
// the first value, matching how Gremlin itself narrows a property reference to
// one value.
//
// It returns the converted value (invalid when src does not fit t at all), the
// number of values discarded to fit a single-valued field, and a *notFitError
// that describes the values that were skipped.
func convertFieldValue(t reflect.Type, src reflect.Value) (reflect.Value, int, error) {
	srcType := src.Type()
	srcIsSlice := srcType.Kind() == reflect.Slice
	targetIsSlice := t.Kind() == reflect.Slice

	if !srcIsSlice && !targetIsSlice {
		converted, err := convertValue(src, t)
		return converted, 0, err
	}
	// Gremlin returns a list as []any, which never converts directly to a
	// typed slice field. Try the direct conversion only when Go allows it, so
	// that a usual list property builds no notFitError that is then discarded.
	if srcType.ConvertibleTo(t) {
		if converted, err := convertValue(src, t); err == nil {
			return converted, 0, nil
		}
	}
	switch {
	case srcIsSlice && targetIsSlice:
		elements, skipErr := convertSliceElements(t, src)
		return elements, 0, skipErr
	case targetIsSlice:
		// Handle case where field is a slice but gremlin result is a single value
		return wrapSingleValueIntoSlice(t, src)
	case src.Len() > 0:
		return narrowToFirstValue(t, src)
	}
	// An empty list holds no value, so the field keeps its value.
	return reflect.Value{}, 0, nil
}

// convertElement converts v to elemType, allocating a pointer when the
// element type is one. Shared by the slice-element loop and the
// single-value wrap so the pointer branch lives in exactly one place.
func convertElement(elemType reflect.Type, v reflect.Value) (reflect.Value, error) {
	if elemType.Kind() != reflect.Pointer {
		return convertValue(v, elemType)
	}
	converted, err := convertValue(v, elemType.Elem())
	if err != nil {
		return reflect.Value{}, err
	}
	return allocatePointer(elemType.Elem(), converted), nil
}

// convertSliceElements builds a []t-shaped slice from src converting each
// element, keeping the zero value for elements that cannot convert and
// allocating a pointer for elements that convert to a pointer element's base
// type. A nil element holds no value and is not reported. The other skipped
// elements are collected into one *notFitError, so that the caller logs one
// warning for the property.
func convertSliceElements(t reflect.Type, src reflect.Value) (reflect.Value, error) {
	slice := reflect.MakeSlice(t, src.Len(), src.Len())
	elemType := t.Elem()
	var skipped []string
	for i := range src.Len() {
		elem := concreteValue(src.Index(i))
		if !elem.IsValid() {
			continue
		}
		converted, err := convertElement(elemType, elem)
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("element %d: %v", i, err))
			continue
		}
		slice.Index(i).Set(converted)
	}
	if len(skipped) > 0 {
		return slice, newNotFitError(
			src.Type(), fitElements, "%s", strings.Join(skipped, "; "),
		)
	}
	return slice, nil
}

// wrapSingleValueIntoSlice puts a single value into a one-element slice field,
// allocating a pointer when the element type is one.
func wrapSingleValueIntoSlice(t reflect.Type, src reflect.Value) (reflect.Value, int, error) {
	converted, err := convertElement(t.Elem(), src)
	if err != nil {
		return reflect.Value{}, 0, err
	}
	slice := reflect.MakeSlice(t, 1, 1)
	slice.Index(0).Set(converted)
	return slice, 0, nil
}

// narrowToFirstValue fits a multi-valued property into a single-valued field.
// Every Neptune vertex property is set-cardinality, so a property that models a
// single value still arrives as a list once it holds more than one; keeping the
// first value loses less than dropping the property, which would load the field
// as its zero value.
func narrowToFirstValue(t reflect.Type, src reflect.Value) (reflect.Value, int, error) {
	first := concreteValue(src.Index(0))
	if !first.IsValid() {
		// A nil first value holds no value, so there is nothing to report.
		return reflect.Value{}, 0, nil
	}
	// The extra values are discarded whether or not the first value fits, so
	// they are counted in both cases, as before the fit report existed.
	converted, err := convertValue(first, t)
	if err != nil {
		return reflect.Value{}, src.Len() - 1, err
	}
	return converted, src.Len() - 1, nil
}

// setEdgeFieldFromValue assigns preloaded related vertices into a gremlinEdge
// tagged field. The gremlin value is a folded list of vertex value maps. For
// slice fields all related vertices are loaded, otherwise the first one is.
// Problems inside a related vertex go into report under the path of fieldName.
// A value that is not a list is ignored without a report, as before.
func setEdgeFieldFromValue(field reflect.Value, fieldName string, value any, report *unloadReport) {
	relatedMaps, ok := value.([]any)
	if !ok {
		return
	}
	fieldType := field.Type()
	switch fieldType.Kind() { //nolint:exhaustive // only struct-like edge field types are supported
	case reflect.Slice:
		slice := reflect.MakeSlice(fieldType, 0, len(relatedMaps))
		for i, relatedMap := range relatedMaps {
			related, relatedOk := newStructFromGremlinMap(
				fieldType.Elem(), relatedMap, fmt.Sprintf("%s[%d]", fieldName, i), report,
			)
			if !relatedOk {
				continue
			}
			slice = reflect.Append(slice, related)
		}
		field.Set(slice)
	case reflect.Pointer, reflect.Struct:
		if len(relatedMaps) == 0 {
			return
		}
		related, relatedOk := newStructFromGremlinMap(fieldType, relatedMaps[0], fieldName, report)
		if relatedOk {
			field.Set(related)
		}
	}
}

// newStructFromGremlinMap builds a value of elemType (a struct or pointer to
// struct) from a gremlin value map result. The narrowed and skipped properties
// of the related vertex, and its unload error, go into report under path.
// A related value that is not a map is reported as an unload error.
// An unload error drops the related vertex but does not fail the parent
// unload, because a broken related vertex was dropped before this report too.
func newStructFromGremlinMap(
	elemType reflect.Type,
	value any,
	path string,
	report *unloadReport,
) (reflect.Value, bool) {
	mapValue, ok := value.(map[any]any)
	if !ok {
		report.recordRelatedError(path, fmt.Errorf("related vertex is %T, not a map", value))
		return reflect.Value{}, false
	}
	isPointer := elemType.Kind() == reflect.Pointer
	structType := elemType
	if isPointer {
		structType = elemType.Elem()
	}
	if structType.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	structPointer := reflect.New(structType)
	related, err := unloadGremlinMapIntoStruct(structPointer.Interface(), mapValue)
	if err != nil {
		report.recordRelatedError(path, err)
		return reflect.Value{}, false
	}
	report.addRelated(path, related)
	if isPointer {
		return structPointer, true
	}
	return structPointer.Elem(), true
}

// getLabelFromValue resolves the label for a vertex or edge model value,
// preferring a custom Label() implementation over the snake-cased struct name.
func getLabelFromValue(value any) string {
	if value == nil {
		return ""
	}
	// Calling Label() on the actual value preserves instance-specific labels.
	if labeler, ok := value.(gsmtypes.CustomLabelType); ok {
		if label := labeler.Label(); label != "" {
			return label
		}
		return schemaFor(reflect.TypeOf(value)).snakeName
	}
	// The value itself does not implement CustomLabelType; the cached label
	// covers the pointer-receiver case and the snake-case fallback.
	return schemaFor(reflect.TypeOf(value)).zeroLabel
}

// structToMap converts a struct to a map[string]any and returns the label and the map
// the label is determined by calling Label() method if available, otherwise the name of the struct converted to snake case
// the map is the map of the struct
// the error is the error if any
func structToMap(
	value any,
) (map[string]any, error) {
	// Get the reflection value
	rv := reflect.ValueOf(value)

	// Check if it's a pointer and get the underlying value
	if rv.Kind() == reflect.Pointer {
		rv = rv.Elem()
	}

	if rv.Kind() != reflect.Struct {
		return nil, errors.New("value is not a struct")
	}

	schema := schemaFor(rv.Type())
	mapValue := make(map[string]any, len(schema.mapFields))

	for i := range schema.mapFields {
		fieldSchema := &schema.mapFields[i]
		fieldValue := rv.FieldByIndex(fieldSchema.index)

		// omitempty is evaluated on the field itself: a pointer to a zero
		// value was set deliberately and is written; only nil pointers and
		// other zero values are skipped. Unlike encoding/json, struct fields
		// (e.g. a zero time.Time) are also omitted.
		if fieldSchema.omitEmpty && fieldValue.IsZero() {
			continue
		}

		// Check if field is a pointer: unset (nil) pointer fields are skipped,
		// otherwise dereference to get the actual value.
		if fieldValue.Kind() == reflect.Pointer {
			dereferenced := concreteValue(fieldValue)
			if !dereferenced.IsValid() {
				continue
			}
			fieldValue = dereferenced
		}

		// A zero last-modified field tagged "last_modified" is junk on the
		// wire whenever it is not the tracked property: either tracking is
		// disabled (LastModifiedPropertyType returns "") or the model
		// renamed tracking and redirected its setter to a custom field,
		// leaving this embedded gsmtypes.Vertex/Edge field zero forever.
		// Writing it would persist 0001-01-01T00:00:00Z on every save and
		// make tracking impossible to disable for embedded models; skipping
		// it keeps the documented contract that only explicitly set values
		// are written. SerializerType fields are exempt: for them the zero
		// value's serialization is the type's own contract (it may encode a
		// meaningful sentinel), so the value must reach the serializer.
		if !fieldSchema.isSerializer &&
			fieldSchema.tagName == gsmtypes.LastModified &&
			fieldSchema.tagName != schema.lastModifiedProperty &&
			fieldValue.IsZero() {
			continue
		}

		if fieldSchema.isSerializer {
			serialized, err := serializeGremlinValue(fieldValue)
			if err != nil {
				return nil, fmt.Errorf("serialize property %q: %w", fieldSchema.tagName, err)
			}
			mapValue[fieldSchema.tagName] = serialized
			continue
		}

		// Use the gremlin tag as the property name
		mapValue[fieldSchema.tagName] = fieldValue.Interface()
	}

	return mapValue, nil
}

func validateStructPointerWithAnonymousVertex(value any) error {
	rv := reflect.ValueOf(value)

	// Check if it's a pointer
	if rv.Kind() != reflect.Pointer {
		return errors.New("value must be a pointer")
	}

	// Check if it's a nil pointer
	if rv.IsNil() {
		return errors.New("value cannot be nil")
	}

	// Check if it points to a struct
	if rv.Elem().Kind() != reflect.Struct {
		return errors.New("value must point to a struct")
	}

	// Get the struct type
	rt := rv.Elem().Type()

	// Check for anonymous Vertex field
	for i := range rv.Elem().NumField() {
		field := rt.Field(i)

		if field.Anonymous && field.Type == reflect.TypeFor[gsmtypes.Vertex]() {
			return nil
		}
	}

	return errors.New("struct must contain anonymous types.Vertex field")
}

func nextWithDefaultValue[T any](
	query *gremlingo.GraphTraversal,
	defaultVal T,
) (*gremlingo.Result, T, error) {
	set, err := query.GetResultSet()
	if err != nil {
		return nil, defaultVal, fmt.Errorf("get result set: %w", err)
	}
	if set.IsEmpty() {
		return nil, defaultVal, nil
	}
	result, _, err := set.One()
	if err != nil {
		return nil, defaultVal, fmt.Errorf("read one result: %w", err)
	}
	return result, defaultVal, nil
}

func SliceToAnySlice[T any](slice []T) []any {
	anySlice := make([]any, len(slice))
	for i, v := range slice {
		anySlice[i] = v
	}
	return anySlice
}
