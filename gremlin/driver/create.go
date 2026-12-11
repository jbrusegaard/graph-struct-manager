package driver

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/google/uuid"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

func Create[T any](db *GremlinDriver, value *T) error {
	return createVertex(db, value)
}

// tracksLastModified reports whether the driver should automatically stamp
// the value's last-modified timestamp. Models opt out (or rename the tracked
// property) via gsmtypes.LastModifiedPropertyType.
func tracksLastModified(value any) bool {
	return schemaFor(reflect.TypeOf(value)).lastModifiedProperty != ""
}

func getSlicePropertyNames(propertyMap map[string]any) []any {
	var slicePropertyNames []any
	for k, v := range propertyMap {
		if reflect.ValueOf(v).Kind() == reflect.Slice {
			slicePropertyNames = append(slicePropertyNames, k)
		}
	}
	return slicePropertyNames
}

func updateVertex[T any](db *GremlinDriver, value *T) error {
	vertex, ok := any(value).(gsmtypes.VertexType)
	if !ok {
		return errors.New("value does not implement VertexType")
	}
	if tracksLastModified(value) {
		vertex.SetVertexLastModified(time.Now().UTC())
	}
	err := runBeforeUpdateHook(db, value)
	if err != nil {
		return err
	}
	mapValue, err := structToMap(value)
	if err != nil {
		return err
	}
	if mapValue["id"] == nil {
		return errors.New(
			"invalid update operation value does not contain id field or id was not set",
		)
	}
	id := mapValue["id"]
	delete(mapValue, "id")
	label := getLabelFromValue(value)
	query := db.g.V(id).HasLabel(label)
	if slicePropertyNames := getSlicePropertyNames(mapValue); len(slicePropertyNames) > 0 {
		// Drop existing multi-valued properties in the same traversal so
		// stale elements don't survive the update. This only targets slice
		// properties: Properties() with no arguments would match (and drop)
		// every property on the vertex.
		query = query.SideEffect(anonymousTraversal.Properties(slicePropertyNames...).Drop())
	}
	query = handlePropertyUpdate(db, mapValue, query)
	db.logTraversal(query)
	_, err = query.Next()
	if err != nil {
		return fmt.Errorf("update vertex %v: %w", id, err)
	}
	return runAfterUpdateHook(db, value)
}

func createVertex[T any](db *GremlinDriver, value *T) error {
	vertex, ok := any(value).(gsmtypes.VertexType)
	if !ok {
		return errors.New("value does not implement VertexType")
	}
	now := time.Now().UTC()
	vertex.SetVertexCreatedAt(now)
	if tracksLastModified(value) {
		vertex.SetVertexLastModified(now)
	}
	err := runBeforeCreateHook(db, value)
	if err != nil {
		return err
	}
	mapValue, err := structToMap(value)
	if err != nil {
		return err
	}
	delete(mapValue, "id")
	var hasID bool
	var id any
	if db.idGenerator != nil {
		id = db.idGenerator()
		if id != nil {
			hasID = true
		}
	}

	label := getLabelFromValue(value)
	query := db.g.AddV(label)
	query = handlePropertyUpdate(db, mapValue, query)
	if hasID {
		query = query.Property(gremlingo.T.Id, id)
	}
	query = query.Id()
	db.logTraversal(query)
	vertexID, err := query.Next()
	if err != nil {
		return fmt.Errorf("create vertex: %w", err)
	}
	vertex.SetVertexID(vertexID.GetInterface())
	return runAfterCreateHook(db, value)
}

// handlePropertyUpdate appends the Property steps for every value of a vertex
// property map. The keys are sorted, so the traversal is the same for each call.
func handlePropertyUpdate(
	db *GremlinDriver, properties map[string]any, query *gremlingo.GraphTraversal,
) *gremlingo.GraphTraversal {
	keys := make([]string, 0, len(properties))
	for k := range properties {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		query = appendVertexProperty(db.dbDriver, query, k, properties[k])
	}
	return query
}

// appendVertexProperty appends the Property steps that write one value to a
// vertex property. Save, Create, and Query.Updates all use this function, so
// that the stored shape of a value does not depend on the API that wrote it.
//
// A non-empty slice is written as one property per element. Thus
// Where(key, EQ, x) matches a vertex when one element is equal to x. The
// cardinality is list, or set for Neptune.
//
// In the default mode, an empty or nil slice is written as one
// single-cardinality property, as before. A change there would change stored
// data for existing users. Neptune writes no property for an empty slice, as
// before.
//
// A byte slice is binary data, not a set of items. In the default mode it is
// written as one single-cardinality property, as Save did before. One property
// per byte would cost one vertex property for each byte. For Neptune, each
// byte is written with set cardinality, as before.
//
// In the default mode, a slice that has a slice or an array as an element is
// written as one single-cardinality property, as before. Find unfolds a
// property that has one value, so a per-element write of one nested list would
// load back without the outer list.
func appendVertexProperty(
	dbDriver DatabaseDriver, query *gremlingo.GraphTraversal, key string, value any,
) *gremlingo.GraphTraversal {
	rv := reflect.ValueOf(value)
	if !writesPerElement(dbDriver, rv) {
		return query.Property(gremlingo.Cardinality.Single, key, value)
	}
	elementCardinality := gremlingo.Cardinality.List
	if dbDriver == Neptune {
		// Neptune supports only set cardinality for multi-valued properties.
		elementCardinality = gremlingo.Cardinality.Set
	}
	for i := range rv.Len() {
		query = query.Property(elementCardinality, key, rv.Index(i).Interface())
	}
	return query
}

// writesPerElement reports whether appendVertexProperty writes rv as one
// property per element.
func writesPerElement(dbDriver DatabaseDriver, rv reflect.Value) bool {
	if rv.Kind() != reflect.Slice {
		return false
	}
	if dbDriver == Neptune {
		return true
	}
	return rv.Len() > 0 && rv.Type().Elem().Kind() != reflect.Uint8 && !hasListElement(rv)
}

// hasListElement reports whether an element of the slice rv is a slice or an
// array. Interface elements are unwrapped first, so []any{[]any{1, 2}} counts.
// A uuid.UUID is a [16]byte, but gremlin-go writes it as one UUID value, not
// as a list. It is the only array or slice type that gremlin-go writes as a
// scalar, so a []uuid.UUID is still written per element.
func hasListElement(rv reflect.Value) bool {
	for i := range rv.Len() {
		elem := rv.Index(i)
		for elem.Kind() == reflect.Interface && !elem.IsNil() {
			elem = elem.Elem()
		}
		if elem.Type() == reflect.TypeFor[uuid.UUID]() {
			continue
		}
		if kind := elem.Kind(); kind == reflect.Slice || kind == reflect.Array {
			return true
		}
	}
	return false
}
