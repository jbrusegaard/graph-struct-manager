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

// handlePropertyUpdate appends the Property steps for a vertex property map.
// The keys are sorted, so the traversal is the same for each call.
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

// appendVertexProperty appends the Property steps for one vertex property.
// Create, Save and Updates all use it, so each API stores the same shape.
// A slice is written as one property per element (see writesPerElement).
// All other values are written as one single-cardinality property.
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
		elem := rv.Index(i)
		// gremlin-go cannot write a pointer, so write the value behind it.
		// A nil element has no value and is not written.
		if elem.Kind() == reflect.Pointer {
			if elem.IsNil() {
				continue
			}
			elem = elem.Elem()
		}
		query = query.Property(elementCardinality, key, elem.Interface())
	}
	return query
}

// writesPerElement reports whether rv is written as one property per element.
// Neptune: every slice. An empty slice writes no property.
// Default mode: a non-empty slice, with two exceptions.
//   - A slice with uint8 elements is binary data and stays one value. This
//     includes []byte and named types such as json.RawMessage.
//   - A slice of lists stays one value. Find unfolds a property that has one
//     value, so one nested list would load without the outer list.
func writesPerElement(dbDriver DatabaseDriver, rv reflect.Value) bool {
	if rv.Kind() != reflect.Slice {
		return false
	}
	if dbDriver == Neptune {
		return true
	}
	return rv.Len() > 0 && rv.Type().Elem().Kind() != reflect.Uint8 && !hasListElement(rv)
}

// hasListElement reports whether an element of rv is a slice or an array.
// A uuid.UUID does not count: gremlin-go writes it as one value.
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
