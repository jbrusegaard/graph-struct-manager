package driver

import (
	"errors"
	"fmt"
	"reflect"
	"time"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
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
	_, err = nextResult(query)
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
	vertexID, err := nextResult(query)
	if err != nil {
		return fmt.Errorf("create vertex: %w", err)
	}
	vertex.SetVertexID(vertexID.GetInterface())
	return runAfterCreateHook(db, value)
}

func handlePropertyUpdate(
	db *GremlinDriver, properties map[string]any, query *gremlingo.GraphTraversal,
) *gremlingo.GraphTraversal {
	for k, v := range properties {
		// check if v is a slice and Neptune is being used
		if db.dbDriver == Neptune &&
			reflect.ValueOf(v).Kind() == reflect.Slice {
			for i := range reflect.ValueOf(v).Len() {
				query = query.Property(
					gremlingo.Cardinality.Set,
					k,
					reflect.ValueOf(v).Index(i).Interface(),
				)
			}
		} else {
			query = query.Property(gremlingo.Cardinality.Single, k, v)
		}
	}
	return query
}
