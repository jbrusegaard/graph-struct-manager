package driver

import (
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"time"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

// CreateEdge creates an edge of type E between the from and to vertices.
// The edge struct must embed gsmtypes.Edge anonymously. from and to may be
// GSM vertex structs (their IDs are used) or raw vertex IDs.
//
// The edge's created_at and last_modified properties are stamped
// automatically (models can rename or disable last-modified tracking via
// gsmtypes.LastModifiedPropertyType), BeforeCreate/AfterCreate hooks run,
// and the generated edge ID is written back to the struct.
//
//	person := ...            // existing Person vertex
//	topic := ...             // existing Topic vertex
//	sub := Subscribed{Since: 2024}
//	err := driver.CreateEdge(db, &sub, &person, &topic)
func CreateEdge[E any](db *GremlinDriver, edge *E, from any, to any) error {
	return createEdge(db, edge, from, to)
}

// SaveEdge creates the edge when its ID is unset, otherwise it updates the
// existing edge's properties. Gremlin cannot re-point an existing edge, so
// from and to are only used on create; updates match the edge by ID and
// label and leave its endpoints untouched.
func SaveEdge[E any](db *GremlinDriver, edge *E, from any, to any) error {
	edgeValue, ok := any(edge).(gsmtypes.EdgeType)
	if !ok {
		return errors.New("edge does not implement EdgeType")
	}
	if edgeValue.GetEdgeID() == nil {
		return createEdge(db, edge, from, to)
	}
	return updateEdge(db, edge)
}

func createEdge[E any](db *GremlinDriver, value *E, from any, to any) error {
	edge, ok := any(value).(gsmtypes.EdgeType)
	if !ok {
		return errors.New("value does not implement EdgeType")
	}
	fromID, err := resolveEndpointID(from)
	if err != nil {
		return fmt.Errorf("create edge from vertex: %w", err)
	}
	toID, err := resolveEndpointID(to)
	if err != nil {
		return fmt.Errorf("create edge to vertex: %w", err)
	}
	now := time.Now().UTC()
	edge.SetEdgeCreatedAt(now)
	if tracksLastModified(value) {
		edge.SetEdgeLastModified(now)
	}
	if hookErr := runBeforeCreateHook(db, value); hookErr != nil {
		return hookErr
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
	query := db.g.V(fromID).AddE(label).To(anonymousTraversal.V(toID))
	query = applyEdgeProperties(query, mapValue)
	if hasID {
		query = query.Property(gremlingo.T.Id, id)
	}
	query = query.Id()
	db.logTraversal(query)
	edgeID, err := query.Next()
	if err != nil {
		if isGremlinNotFoundErr(err) {
			// Gremlin reports empty-endpoint traversal failures identically
			// for either end, so name both candidates and keep the cause.
			return fmt.Errorf(
				"create edge %s: endpoint vertex %v or %v not found: %w",
				label, fromID, toID, err,
			)
		}
		return fmt.Errorf("create edge %s: %w", label, err)
	}
	edge.SetEdgeID(edgeID.GetInterface())
	return runAfterCreateHook(db, value)
}

func updateEdge[E any](db *GremlinDriver, value *E) error {
	edge, ok := any(value).(gsmtypes.EdgeType)
	if !ok {
		return errors.New("value does not implement EdgeType")
	}
	if tracksLastModified(value) {
		edge.SetEdgeLastModified(time.Now().UTC())
	}
	if err := runBeforeUpdateHook(db, value); err != nil {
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
	query := db.g.E(id).HasLabel(label)
	query = applyEdgeProperties(query, mapValue)
	db.logTraversal(query)
	if _, err = query.Next(); err != nil {
		return fmt.Errorf("update edge %v: %w", id, err)
	}
	return runAfterUpdateHook(db, value)
}

// resolveEndpointID resolves a CreateEdge/SaveEdge or From/To endpoint into a
// vertex ID. A GSM vertex struct, by pointer or by value, gives its ID. A
// struct that is not a vertex and a nil pointer give an error. Any other
// value is a raw vertex ID.
func resolveEndpointID(endpoint any) (any, error) {
	if endpoint == nil {
		return nil, errors.New("endpoint is nil")
	}
	vertex, isVertex, err := endpointVertex(endpoint)
	if err != nil {
		return nil, err
	}
	if !isVertex {
		return rawEndpointID(endpoint), nil
	}
	id := vertex.GetVertexID()
	if id == nil {
		return nil, errors.New("vertex has no id (was it created?)")
	}
	return id, nil
}

var vertexInterfaceType = reflect.TypeFor[gsmtypes.VertexType]()

// rawIDStructTypes holds the struct types that pass through as raw vertex IDs.
// Gremlin accepts a vertex object in place of its ID. gremlin-go writes
// *big.Int as a BigInteger and sends a Binding as a bytecode parameter.
// Other gremlin-go types, for example *Edge or *GraphTraversal, are not IDs.
var rawIDStructTypes = map[reflect.Type]bool{
	reflect.TypeFor[*gremlingo.Vertex]():  true,
	reflect.TypeFor[*big.Int]():           true,
	reflect.TypeFor[*gremlingo.Binding](): true,
	reflect.TypeFor[gremlingo.Binding]():  true,
}

// endpointVertex returns the GSM vertex in endpoint and true. It returns false
// when endpoint is a raw vertex ID, and an error for a value that is neither.
func endpointVertex(endpoint any) (gsmtypes.VertexType, bool, error) {
	value, err := dereferenceEndpoint(reflect.ValueOf(endpoint))
	if err != nil {
		return nil, false, err
	}
	switch {
	case value.Type().Implements(vertexInterfaceType):
	case reflect.PointerTo(value.Type()).Implements(vertexInterfaceType):
		// The gsmtypes.Vertex methods have pointer receivers, so a vertex
		// struct passed by value does not implement VertexType. Read its ID
		// through an addressable copy.
		addressable := reflect.New(value.Type())
		addressable.Elem().Set(value)
		value = addressable
	case value.Kind() == reflect.Struct && !rawIDStructTypes[reflect.TypeOf(endpoint)]:
		return nil, false, fmt.Errorf(
			"endpoint of type %T is not a GSM vertex and cannot be a vertex id;"+
				" pass a struct that embeds gsmtypes.Vertex, or its ID",
			endpoint,
		)
	default:
		return nil, false, nil
	}
	// A nil embedded vertex pointer makes the promoted GetVertexID panic. A
	// direct check finds it before the call, so no recover is necessary and
	// the error can name the field type.
	if embedded := nilEmbeddedVertex(value); embedded != nil {
		return nil, false, fmt.Errorf(
			"endpoint of type %T has a nil embedded %s;"+
				" set it, or embed gsmtypes.Vertex by value",
			endpoint, embedded,
		)
	}
	vertex, ok := reflect.TypeAssert[gsmtypes.VertexType](value)
	return vertex, ok, nil
}

// rawIDBaseTypes holds the string and integer base types. A named type of
// one of these kinds converts to the base type with the same kind.
var rawIDBaseTypes = []reflect.Type{
	reflect.TypeFor[string](),
	reflect.TypeFor[int](),
	reflect.TypeFor[int8](),
	reflect.TypeFor[int16](),
	reflect.TypeFor[int32](),
	reflect.TypeFor[int64](),
	reflect.TypeFor[uint](),
	reflect.TypeFor[uint8](),
	reflect.TypeFor[uint16](),
	reflect.TypeFor[uint32](),
	reflect.TypeFor[uint64](),
}

// rawEndpointID returns a raw vertex ID in a form that gremlin-go can send.
// The gremlin-go serializer selects the type by an exact type match, so it
// rejects pointers and named types such as `type PersonID string`. Thus
// this function follows pointers and converts a named string or integer to
// its base type. The allow-listed struct types stay unchanged. The caller
// rejects nil pointers before this function.
func rawEndpointID(endpoint any) any {
	if rawIDStructTypes[reflect.TypeOf(endpoint)] {
		return endpoint
	}
	value := reflect.ValueOf(endpoint)
	for value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	for _, baseType := range rawIDBaseTypes {
		if value.Kind() == baseType.Kind() {
			return value.Convert(baseType).Interface()
		}
	}
	return value.Interface()
}

// dereferenceEndpoint removes pointer levels from value. It stops at a pointer
// that implements VertexType, because the vertex methods need the pointer.
// A nil pointer at any level can never identify a vertex, so it is an error.
// The nil check also prevents a panic in the promoted GetVertexID.
func dereferenceEndpoint(value reflect.Value) (reflect.Value, error) {
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return value, fmt.Errorf("endpoint is a nil %s", value.Type())
		}
		if value.Type().Implements(vertexInterfaceType) {
			return value, nil
		}
		value = value.Elem()
	}
	return value, nil
}

// nilEmbeddedVertex returns the type of a nil embedded pointer or interface
// that supplies the VertexType methods of value, for example a nil
// *gsmtypes.Vertex. It returns nil when there is no such field.
func nilEmbeddedVertex(value reflect.Value) reflect.Type {
	for value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return nil
	}
	for i := range value.NumField() {
		if !value.Type().Field(i).Anonymous {
			continue
		}
		field := value.Field(i)
		nilable := field.Kind() == reflect.Pointer || field.Kind() == reflect.Interface
		if nilable && field.IsNil() {
			if field.Type().Implements(vertexInterfaceType) {
				return field.Type()
			}
			continue
		}
		if embedded := nilEmbeddedVertex(field); embedded != nil {
			return embedded
		}
	}
	return nil
}

// applyEdgeProperties appends Property steps for edge properties. Edge
// properties are single-valued in Gremlin, so no cardinality is passed
// (TinkerPop rejects cardinality arguments on edge properties). Slice values
// are written as a single list-valued property; support for list values on
// edges is backend-dependent.
func applyEdgeProperties(
	query *gremlingo.GraphTraversal, properties map[string]any,
) *gremlingo.GraphTraversal {
	for k, v := range properties {
		query = query.Property(k, v)
	}
	return query
}
