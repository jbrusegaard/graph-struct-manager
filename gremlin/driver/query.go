package driver

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/comparator"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

var errGremlinNotFound = errors.New("E0903: there are no results left")

func isGremlinNotFoundErr(err error) bool {
	return err.Error() == errGremlinNotFound.Error()
}

type RangeCondition struct {
	lower int
	upper int
}

var cardinality = gremlingo.Cardinality

// Query represents a chainable query builder
type Query[T any] struct {
	conditions     []*QueryCondition
	db             *GremlinDriver
	dedup          bool
	err            error
	fromVertexID   any
	ids            []any
	isEdgeQuery    bool
	labels         []any
	toVertexID     any
	limit          *int
	offset         *int
	orderBy        *OrderCondition
	preloads       map[string]*preloadNode
	preTraversal   *gremlingo.GraphTraversal
	rangeCondition *RangeCondition
	selectedFields []any
	subTraversals  map[string]*gremlingo.GraphTraversal
}

type QueryCondition struct {
	field string
	// predicate is the second argument of the has step. Where computes it
	// with conditionPredicate, so an unsupported operator never gets here.
	predicate any
	// idLookup is true for an equality condition on "id". Such a condition
	// uses hasId, because "id" is not a property.
	idLookup  bool
	traversal *gremlingo.GraphTraversal
}

var (
	errUnsupportedOperator = errors.New("unsupported operator")
	errContainsNotString   = errors.New("value must be a string")
	errNilTraversal        = errors.New("traversal is nil")
	errNilPointerValue     = errors.New("value must not be a nil pointer")
)

// containsText returns the text for a CONTAINS condition. It accepts a string,
// a named string type, and a non-nil pointer to one of these.
func containsText(value any) (string, error) {
	rv, err := derefNonNil(value, errContainsNotString)
	if err != nil {
		return "", err
	}
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		// A common mistake is CONTAINS to find an element of a slice field.
		// GSM stores a slice field as a multi-valued property. A has step
		// with EQ matches the element if one of the values is equal.
		return "", fmt.Errorf(
			"%w, got %T; to match an element of a slice field, use comparator.EQ",
			errContainsNotString, value,
		)
	}
	if rv.Kind() != reflect.String {
		return "", fmt.Errorf("%w, got %T", errContainsNotString, value)
	}
	return rv.String(), nil
}

// derefNonNil follows the non-nil pointers in value, because gremlin-go cannot
// serialize a pointer. A nil pointer gives nilErr with the type of value.
func derefNonNil(value any, nilErr error) (reflect.Value, error) {
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return reflect.Value{}, fmt.Errorf("%w, got a nil %T", nilErr, value)
		}
		rv = rv.Elem()
	}
	return rv, nil
}

// setErr records a builder error. It keeps the first error, because the first
// error identifies the call that broke the query. A later error is often only
// a result of the first one.
func (q *Query[T]) setErr(err error) {
	if q.err == nil {
		q.err = err
	}
}

// conditionPredicate is the only place that knows the operators that Where
// supports. Where calls it before it stores a condition. If Where kept an
// unsupported condition, the build step would have to drop it. The query
// would then match more elements than the caller asked for.
// The results are the predicate for the has step, and a flag that is true
// for the EQ operator and its alias.
func conditionPredicate(operator comparator.Comparator, value any) (any, bool, error) {
	switch operator {
	case comparator.EQ, "eq":
		return value, true, nil
	case comparator.NEQ, "neq":
		return gremlingo.P.Neq(value), false, nil
	case comparator.GT, "gt":
		return gremlingo.P.Gt(value), false, nil
	case comparator.GTE, "gte":
		return gremlingo.P.Gte(value), false, nil
	case comparator.LT, "lt":
		return gremlingo.P.Lt(value), false, nil
	case comparator.LTE, "lte":
		return gremlingo.P.Lte(value), false, nil
	case comparator.CONTAINS:
		text, err := containsText(value)
		if err != nil {
			return nil, false, err
		}
		return gremlingo.TextP.Containing(text), false, nil
	case comparator.IN, comparator.WITHOUT:
		values, err := conditionValues(value)
		if err != nil {
			return nil, false, err
		}
		if operator == comparator.WITHOUT {
			return gremlingo.P.Without(values), false, nil
		}
		return gremlingo.P.Within(values), false, nil
	default:
		return nil, false, errUnsupportedOperator
	}
}

// conditionValues converts a slice value to []any for P.Within and
// P.Without. A value that is not a slice becomes a list with one item.
// A non-nil pointer is followed. A nil pointer is an error.
func conditionValues(value any) ([]any, error) {
	rv, err := derefNonNil(value, errNilPointerValue)
	if err != nil {
		return nil, err
	}
	var sliceValue []any
	switch {
	case rv.Kind() == reflect.Slice:
		for i := range rv.Len() {
			sliceValue = append(sliceValue, rv.Index(i).Interface())
		}
	case rv.IsValid():
		sliceValue = append(sliceValue, rv.Interface())
	default:
		// An untyped nil stays a list with one nil item, as before.
		sliceValue = append(sliceValue, value)
	}
	return sliceValue, nil
}

type OrderCondition struct {
	field string
	desc  bool
}

func GetLabel[T any]() string {
	var v T
	// Use getLabelFromValue to support both pointer and value receivers
	label := getLabelFromValue(v)
	return label
}

// NewQuery creates a new query builder for type T.
// Types embedding gsmtypes.Edge query edges (g.E()) instead of vertices.
func NewQuery[T any](db *GremlinDriver) *Query[T] {
	label := GetLabel[T]()
	schema := schemaFor(reflect.TypeFor[T]())
	ids := make([]any, 0)
	labels := []any{label}
	return &Query[T]{
		conditions:     make([]*QueryCondition, 0),
		db:             db,
		ids:            ids,
		isEdgeQuery:    schema.isEdge,
		labels:         labels,
		orderBy:        nil,
		selectedFields: schema.selectedFields,
		subTraversals:  make(map[string]*gremlingo.GraphTraversal),
	}
}

// AddSubTraversals adds multiple subtraversals to the query
// This is useful when you need to fetch related data or perform complex traversals that should populate specific fields in your struct.
// You will need to signal this in your struct tags with the gremlinSubTraversal tag.
func (q *Query[T]) AddSubTraversals(subTraversals map[string]*gremlingo.GraphTraversal) *Query[T] {
	maps.Copy(q.subTraversals, subTraversals)
	return q
}

// AddSubTraversal adds a single subtraversal to the query
// This is useful when you need to fetch related data or perform complex traversals that should populate a specific field in your struct.
// You will need to signal this in your struct tags with the gremlinSubTraversal tag.
func (q *Query[T]) AddSubTraversal(
	gremlinTag string,
	traversal *gremlingo.GraphTraversal,
) *Query[T] {
	q.subTraversals[gremlinTag] = traversal
	return q
}

// Where adds a condition to the query.
// Values implementing gsmtypes.SerializerType are serialized first so
// conditions match the stored representation of custom-serialized properties.
// An unsupported operator, or a CONTAINS value that is not a string after
// serialization, sets the query error. The terminal methods then return that
// error and do not run a traversal.
func (q *Query[T]) Where(field string, operator comparator.Comparator, value any) *Query[T] {
	// The query already has an error, so do not do more work.
	if q.err != nil {
		return q
	}
	serialized, _, err := maybeSerializeValue(value)
	if err != nil {
		q.setErr(fmt.Errorf("where %s: serialize value: %w", field, err))
		return q
	}
	predicate, isEquality, err := conditionPredicate(operator, serialized)
	if err != nil {
		q.setErr(fmt.Errorf("where %s: operator %q: %w", field, operator, err))
		return q
	}

	queryCondition := QueryCondition{
		field:     field,
		predicate: predicate,
		idLookup:  isEquality && field == "id",
	}

	q.conditions = append(
		q.conditions, &queryCondition,
	)
	return q
}

// WhereTraversal adds a custom Gremlin traversal condition.
// A nil traversal sets the query error. If the query ignored the nil filter,
// it would match more elements than the caller asked for.
func (q *Query[T]) WhereTraversal(traversal *gremlingo.GraphTraversal) *Query[T] {
	if traversal == nil {
		q.setErr(fmt.Errorf("where traversal: %w", errNilTraversal))
		return q
	}
	queryCondition := QueryCondition{
		traversal: traversal,
	}
	q.conditions = append(
		q.conditions, &queryCondition,
	)
	return q
}

// QueryScope is a reusable piece of query logic, inspired by GORM scopes.
// A scope receives the query, applies one or more chainable steps, and
// returns the (mutated) query so scopes can be composed and reused across
// queries.
type QueryScope[T any] func(*Query[T]) *Query[T]

// Scopes applies one or more reusable QueryScope functions to the query, in
// order. This lets you package commonly used logic (filters, ordering,
// pagination) and reuse it across queries, similar to GORM's Scopes.
//
// Example:
//
//	func ActiveUsers(q *driver.Query[User]) *driver.Query[User] {
//	    return q.Where("status", comparator.EQ, "active")
//	}
//
//	func OlderThan(age int) driver.QueryScope[User] {
//	    return func(q *driver.Query[User]) *driver.Query[User] {
//	        return q.Where("age", comparator.GT, age)
//	    }
//	}
//
//	users, err := driver.Model[User](db).
//	    Scopes(ActiveUsers, OlderThan(21)).
//	    Find()
//
// Nil scopes and scopes that return nil are ignored so a single bad scope
// can't drop the rest of the chain.
func (q *Query[T]) Scopes(scopes ...QueryScope[T]) *Query[T] {
	for _, scope := range scopes {
		if scope == nil {
			continue
		}
		if next := scope(q); next != nil {
			q = next
		}
	}
	return q
}

// Dedup removes duplicate results from the query
func (q *Query[T]) Dedup() *Query[T] {
	q.dedup = true
	return q
}

// PreQuery sets a traversal to run before applying query conditions.
// When set, it replaces the default V() start for the query.
// A nil traversal sets the query error. For example, BuildQuery returns nil
// for an invalid query. If PreQuery ignored the nil start, the query would
// start at all elements and match more than the caller asked for.
func (q *Query[T]) PreQuery(traversal *gremlingo.GraphTraversal) *Query[T] {
	if traversal == nil {
		q.setErr(fmt.Errorf("prequery: %w", errNilTraversal))
		return q
	}
	if q.fromVertexID != nil || q.toVertexID != nil {
		q.setErr(errors.New("prequery: cannot be combined with From/To"))
		return q
	}
	q.preTraversal = traversal
	return q
}

// IDs adds the ids to the query
// You can use this to speed up the query by using the graph index
func (q *Query[T]) IDs(id ...any) *Query[T] {
	q.ids = append(q.ids, id...)
	return q
}

// From constrains an edge query to edges leaving the given vertex. The
// vertex may be a GSM vertex struct (its ID is used) or a raw vertex ID.
// The traversal starts at the vertex (g.V(id).OutE()) instead of scanning
// all edges, so this is also the fast way to query a vertex's edges.
// Only supported on edge queries and cannot be combined with PreQuery.
//
//	subs, err := driver.Edge[SubscribesTo](db).From(&person).Find()
func (q *Query[T]) From(vertex any) *Query[T] {
	return q.setEndpoint(vertex, &q.fromVertexID, "From")
}

// To constrains an edge query to edges arriving at the given vertex. The
// vertex may be a GSM vertex struct (its ID is used) or a raw vertex ID.
// The traversal starts at the vertex (g.V(id).InE()) instead of scanning
// all edges, so this is also the fast way to query a vertex's edges.
// Combine with From to match edges between a specific pair of vertices.
// Only supported on edge queries and cannot be combined with PreQuery.
//
//	subs, err := driver.Edge[SubscribesTo](db).From(&person).To(&topic).Find()
func (q *Query[T]) To(vertex any) *Query[T] {
	return q.setEndpoint(vertex, &q.toVertexID, "To")
}

// setEndpoint validates and stores a From/To endpoint constraint.
func (q *Query[T]) setEndpoint(vertex any, target *any, step string) *Query[T] {
	if !q.isEdgeQuery {
		q.setErr(fmt.Errorf("%s: only supported on edge queries", strings.ToLower(step)))
		return q
	}
	if q.preTraversal != nil {
		q.setErr(fmt.Errorf("%s: cannot be combined with PreQuery", strings.ToLower(step)))
		return q
	}
	id, err := resolveEndpointID(vertex)
	if err != nil {
		q.setErr(fmt.Errorf("%s vertex: %w", strings.ToLower(step), err))
		return q
	}
	*target = id
	return q
}

// Limit sets the maximum number of results
func (q *Query[T]) Limit(limit int) *Query[T] {
	q.limit = &limit
	return q
}

// Offset sets the number of results to skip
func (q *Query[T]) Offset(offset int) *Query[T] {
	q.offset = &offset
	return q
}

// Labels adds labels to the query
// This is useful when you need to filter by multiple labels
// You can use this to speed up the query by using the graph index
// Note this will override any label set via the Label() method or pre computed label
func (q *Query[T]) Labels(labels ...string) *Query[T] {
	q.labels = SliceToAnySlice(labels)
	return q
}

// Range sets the range of the query
// This is useful when you need to get a range of results
// It will be ignored if offset is set
// Note the range is inclusive of lower bound and exclusive of upper bound
// Examples:
//   - Range(0, 10) will return results 0-9
//   - Range(10, 20) will return results 10-19
//   - Range(0, 20) will return results 0-19
func (q *Query[T]) Range(lower int, upper int) *Query[T] {
	if q.offset != nil {
		q.db.logger.Warnf(
			"Range should not be used with offset! It will be ignored.",
		)
		return q
	}
	q.rangeCondition = &RangeCondition{lower: lower, upper: upper}
	return q
}

// Select adds selected fields to the query
func (q *Query[T]) Select(fields ...string) *Query[T] {
	if len(q.selectedFields) == 0 {
		q.db.logger.Warnf(
			"Select was already defined secondary select will override original select!",
		)
	}
	q.selectedFields = []any{true}
	for _, field := range fields {
		q.selectedFields = append(q.selectedFields, field)
	}
	return q
}

// OrderBy adds ordering to the query
func (q *Query[T]) OrderBy(field string, order GremlinOrder) *Query[T] {
	if q.orderBy != nil {
		q.db.logger.Warnf(
			"Order by was already defined secondary order by will override original order",
		)
	}
	desc := order != 0
	q.orderBy = &OrderCondition{field: field, desc: desc}
	return q
}

// Find executes the query and returns all matching results
func (q *Query[T]) Find() ([]T, error) {
	if err := q.Err(); err != nil {
		return nil, err
	}
	// Order and limit the elements before the step that reads their
	// properties. If the order step came after it, the step would see only
	// the selected properties, and the order field can be absent from them.
	query := q.BuildQuery()
	if len(q.selectedFields) > 0 {
		query = ToMapTraversal(query, q.subTraversals, q.selectedFields...)
	} else {
		query = ToMapTraversal(query, q.subTraversals, true)
	}
	q.db.logTraversal(query)
	queryResults, err := query.ToList()
	if err != nil {
		return nil, fmt.Errorf("query find: %w", err)
	}

	results := make([]T, 0, len(queryResults))
	for _, result := range queryResults {
		var v T
		narrowed, unloadErr := UnloadGremlinResultIntoStructReportingNarrowed(&v, result)
		if unloadErr != nil {
			return nil, unloadErr
		}
		q.logNarrowedProperties(narrowed)
		if findHookErr := runAfterFindHook(q.db, &v); findHookErr != nil {
			return nil, findHookErr
		}
		results = append(results, v)
	}
	return results, nil
}

// Take executes the query and returns the first result
func (q *Query[T]) Take() (T, error) {
	var v T
	if err := q.Err(); err != nil {
		return v, err
	}
	// Order and limit the elements before the step that reads their
	// properties. If the order step came after it, the step would see only
	// the selected properties, and the order field can be absent from them.
	query := q.BuildQuery()
	if len(q.selectedFields) > 0 {
		query = ToMapTraversal(query, q.subTraversals, q.selectedFields...)
	} else {
		query = ToMapTraversal(query, q.subTraversals, true)
	}
	q.db.logTraversal(query)
	result, err := query.Next()
	if err != nil {
		if isGremlinNotFoundErr(err) {
			return v, gsmtypes.ErrNotFound
		}
		return v, fmt.Errorf("query take: %w", err)
	}

	narrowed, unloadErr := UnloadGremlinResultIntoStructReportingNarrowed(&v, result)
	if unloadErr != nil {
		return v, unloadErr
	}
	q.logNarrowedProperties(narrowed)

	if findHookErr := runAfterFindHook(q.db, &v); findHookErr != nil {
		return v, findHookErr
	}
	return v, nil
}

// Count returns the number of matching results
func (q *Query[T]) Count() (int, error) {
	if err := q.Err(); err != nil {
		return 0, err
	}
	query := q.BuildQuery().Count()
	q.db.logTraversal(query)
	result, defaultVal, err := nextWithDefaultValue(query, 0)
	if err != nil {
		return 0, err
	}
	if result == nil {
		return defaultVal, nil
	}
	num, err := result.GetInt()
	if err != nil {
		return 0, fmt.Errorf("query count: %w", err)
	}
	return num, nil
}

// Delete deletes all matching results
func (q *Query[T]) Delete() error {
	if err := q.Err(); err != nil {
		return err
	}
	query := q.BuildQuery().Drop()
	q.db.logTraversal(query)
	errChan := query.Iterate()
	return <-errChan
}

// ID finds a vertex (or edge, for edge models) by id in a more optimized way
// than using where
func (q *Query[T]) ID(id any) (T, error) {
	var v T
	if err := q.Err(); err != nil {
		return v, err
	}
	query := q.startTraversal(id)
	if len(q.labels) > 0 {
		query = query.HasLabel(q.labels...)
	}
	query = ToMapTraversal(query, q.subTraversals, true)
	q.db.logTraversal(query)
	result, err := query.Next()
	if err != nil {
		if isGremlinNotFoundErr(err) {
			return v, gsmtypes.ErrNotFound
		}
		return v, fmt.Errorf("query id lookup: %w", err)
	}
	narrowed, unloadErr := UnloadGremlinResultIntoStructReportingNarrowed(&v, result)
	if unloadErr != nil {
		return v, unloadErr
	}
	q.logNarrowedProperties(narrowed)
	if findHookErr := runAfterFindHook(q.db, &v); findHookErr != nil {
		return v, findHookErr
	}
	return v, nil
}

// Update updates a property of the struct
// NOTE: Slices will be updated as Cardinality.Set
// NOTE: Maps will be updated as Cardinality.Set with keys as the value of the property
func (q *Query[T]) Update(propertyName string, value any) error {
	return q.Updates(map[string]any{propertyName: value})
}

// Updates performs a targeted update of multiple properties on all matching
// vertices in a single traversal. Only the supplied properties are written;
// every other property on the vertex is left untouched. Map keys must match
// the gremlin struct tags on T.
// NOTE: Slices will be updated as Cardinality.Set
// NOTE: values implementing gsmtypes.SerializerType are serialized before
// being written
// NOTE: the model's last-modified property (last_modified by default) is
// refreshed as part of the update; models can rename or disable this via
// gsmtypes.LastModifiedPropertyType
func (q *Query[T]) Updates(properties map[string]any) error {
	if err := q.Err(); err != nil {
		return err
	}
	if len(properties) == 0 {
		return nil
	}
	rt := reflect.TypeFor[T]()
	if rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	schema := schemaFor(rt)

	// Sort keys so the generated traversal and debug output are deterministic.
	keys := make([]string, 0, len(properties))
	for key := range properties {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	// Validate every property before touching the database so a bad key
	// can't leave a partial update behind. Values implementing
	// gsmtypes.SerializerType are serialized here, and cardinality follows
	// the serialized value (e.g. a map serialized to a string is written as
	// a single-valued property) rather than the declared field type.
	fieldTypes := make(map[string]reflect.Type, len(properties))
	values := make(map[string]any, len(properties))
	for _, key := range keys {
		if key == "id" {
			return errors.New("cannot update vertex id")
		}
		field, ok := schema.mapFieldByTag(key)
		if !ok {
			return fmt.Errorf("propertyName not found in gremlin struct tags: %s", key)
		}
		value, serialized, err := maybeSerializeValue(properties[key])
		if err != nil {
			return fmt.Errorf("serialize property %q: %w", key, err)
		}
		values[key] = value
		if serialized {
			// Serialized values are always strings (SerializerType contract).
			fieldTypes[key] = reflect.TypeFor[string]()
		} else {
			fieldTypes[key] = rt.FieldByIndex(field.index).Type
		}
	}

	query := q.BuildQuery()
	if lastModifiedProperty := schema.lastModifiedProperty; lastModifiedProperty != "" {
		query = q.stampLastModified(query, lastModifiedProperty)
	}
	for _, key := range keys {
		query = q.applyPropertyUpdate(query, key, fieldTypes[key], values[key])
	}
	q.db.logTraversal(query)
	errChan := query.Iterate()
	return <-errChan
}

// RemoveProperty removes a single property from all matching vertices.
// NOTE: this differs from Update(propertyName, nil), which would write a
// null/zero value: RemoveProperty drops the property key entirely.
func (q *Query[T]) RemoveProperty(propertyName string) error {
	return q.RemoveProperties(propertyName)
}

// RemoveProperties removes one or more properties from all matching vertices
// in a single traversal. Every other property on the vertex is left
// untouched. Names must match the gremlin struct tags on T.
// NOTE: the model's last-modified property (last_modified by default) is
// refreshed as part of the removal; models can rename or disable this via
// gsmtypes.LastModifiedPropertyType
func (q *Query[T]) RemoveProperties(propertyNames ...string) error {
	if err := q.Err(); err != nil {
		return err
	}
	if len(propertyNames) == 0 {
		return nil
	}
	rt := reflect.TypeFor[T]()
	if rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	schema := schemaFor(rt)

	// De-duplicate and sort so the generated traversal and debug output are
	// deterministic regardless of caller-supplied ordering/duplicates.
	keySet := make(map[string]struct{}, len(propertyNames))
	for _, name := range propertyNames {
		keySet[name] = struct{}{}
	}
	keys := make([]string, 0, len(keySet))
	for key := range keySet {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	// Validate every property before touching the database so a bad key
	// can't leave a partial removal behind.
	for _, key := range keys {
		if key == "id" {
			return errors.New("cannot remove vertex id")
		}
		if _, ok := schema.mapFieldByTag(key); !ok {
			return fmt.Errorf("propertyName not found in gremlin struct tags: %s", key)
		}
	}

	query := q.BuildQuery()
	if lastModifiedProperty := schema.lastModifiedProperty; lastModifiedProperty != "" {
		query = q.stampLastModified(query, lastModifiedProperty)
	}
	keyArgs := make([]any, len(keys))
	for i, key := range keys {
		keyArgs[i] = key
	}
	query = query.SideEffect(anonymousTraversal.Properties(keyArgs...).Drop())
	q.db.logTraversal(query)
	errChan := query.Iterate()
	return <-errChan
}

// stampLastModified refreshes the model's last-modified property as part of
// the traversal. Edge properties are single-valued and reject cardinality
// arguments, so edge queries write the property without one.
func (q *Query[T]) stampLastModified(
	query *gremlingo.GraphTraversal, lastModifiedProperty string,
) *gremlingo.GraphTraversal {
	if q.isEdgeQuery {
		return query.Property(lastModifiedProperty, time.Now().UTC())
	}
	return query.Property(cardinality.Single, lastModifiedProperty, time.Now().UTC())
}

// applyPropertyUpdate appends the Property steps for a single property to the
// traversal. Multi-valued (slice) properties are dropped first so stale
// elements don't survive the update.
// Pointer values carry the value behind the pointer, matching the save path
// (structToMap dereferences pointer fields the same way): otherwise a
// *[]string value would be written as one single-cardinality property holding
// the whole list instead of the per-element list properties the save path
// writes. The runtime value is unwrapped, so a plain value for a pointer
// field (and a pointer value for a plain field) both work. A nil pointer
// carries no value: a nil pointer to a slice drops the existing property,
// like updating a plain nil slice does, and a nil pointer to a scalar writes
// a single null value.
// Edge properties are single-valued in Gremlin, so edge queries write every
// property (slices included) without a cardinality argument; slice values
// become a single list-valued property, which is backend-dependent.
func (q *Query[T]) applyPropertyUpdate(
	query *gremlingo.GraphTraversal,
	propertyName string,
	fieldType reflect.Type,
	value any,
) *gremlingo.GraphTraversal {
	if q.isEdgeQuery {
		return query.Property(propertyName, value)
	}
	if deref := concreteValue(reflect.ValueOf(value)); deref.IsValid() {
		fieldType = deref.Type()
		value = deref.Interface()
	} else {
		// Nil or untyped nil: the declared field type decides between dropping
		// a slice property and writing a single null value.
		elemType := fieldType
		if elemType.Kind() == reflect.Pointer {
			elemType = elemType.Elem()
		}
		if elemType.Kind() == reflect.Slice {
			return query.SideEffect(anonymousTraversal.Properties(propertyName).Drop())
		}
		return query.Property(gremlingo.Cardinality.Single, propertyName, nil)
	}
	switch fieldType.Kind() { //nolint: exhaustive // We are only handling slices and maps otherwise regular cardinality
	case reflect.Slice:
		// Drop the existing property in the same traversal so stale slice
		// elements don't survive the update.
		query = query.SideEffect(anonymousTraversal.Properties(propertyName).Drop())
		cardinality := gremlingo.Cardinality.List
		if q.db.dbDriver == Neptune {
			cardinality = gremlingo.Cardinality.Set
		}
		rv := reflect.ValueOf(value)
		sliceValue := make([]any, rv.Len())
		for i := range rv.Len() {
			sliceValue[i] = rv.Index(i).Interface()
		}
		for _, v := range sliceValue {
			query = query.Property(cardinality, propertyName, v)
		}
	default:
		query = query.Property(gremlingo.Cardinality.Single, propertyName, value)
	}
	return query
}

// logNarrowedProperties warns about properties that held several values for a
// single-valued field. Keeping the first value matches Gremlin's own narrowing,
// but it is silent data loss, so it is surfaced rather than left to be found by
// noticing a field is unexpectedly blank or stale.
func (q *Query[T]) logNarrowedProperties(narrowed []NarrowedProperty) {
	for _, property := range narrowed {
		q.db.logger.Warnf(
			"gremlin property %q holds %d values for single-valued field %s.%s; "+
				"kept the first and discarded %d",
			property.Property,
			property.Discarded+1,
			reflect.TypeFor[T]().Name(),
			property.Field,
			property.Discarded,
		)
	}
}

// Err returns the query error, or nil when the query is valid. Where and the
// other builder methods set this error. Call Err before BuildQuery when you
// run the traversal yourself. The terminal methods check Err for you.
func (q *Query[T]) Err() error {
	return q.err
}

// BuildQuery constructs the Gremlin traversal from the query conditions.
// BuildQuery returns nil if Err() is not nil. Check Err() first.
func (q *Query[T]) BuildQuery() *gremlingo.GraphTraversal {
	// A builder call that fails adds no condition to the query. If BuildQuery
	// built the traversal anyway, the traversal would not have that filter.
	// Example: Where("age", "bad-op", 5) on a query for users would give
	// g.V().hasLabel('user'), which matches all users. A caller who runs that
	// traversal, for example with Drop(), changes elements that the query
	// did not select. A nil result cannot be run by mistake.
	if q.err != nil {
		return nil
	}
	query := q.buildBaseQuery()
	return q.doOrderSkipRange(query)
}

func (q *Query[T]) buildBaseQuery() *gremlingo.GraphTraversal {
	var query *gremlingo.GraphTraversal

	switch {
	case q.preTraversal != nil:
		query = q.preTraversal.Clone()
		if len(q.ids) > 0 {
			query = query.HasId(q.ids...)
		}
	case q.fromVertexID != nil || q.toVertexID != nil:
		query = q.startEndpointTraversal()
		if len(q.ids) > 0 {
			query = query.HasId(q.ids...)
		}
	case len(q.ids) > 0:
		query = q.startTraversal(q.ids...)
	default:
		query = q.startTraversal()
	}

	if len(q.labels) > 0 {
		query = query.HasLabel(q.labels...)
	}

	q.addQueryConditions(query)

	if q.dedup {
		query = query.Dedup()
	}
	return query
}

// startTraversal begins a traversal at the query's element source: g.E() for
// edge models, g.V() otherwise.
func (q *Query[T]) startTraversal(ids ...any) *gremlingo.GraphTraversal {
	if q.isEdgeQuery {
		return q.db.g.E(ids...)
	}
	return q.db.g.V(ids...)
}

// startEndpointTraversal begins an edge traversal at a From/To endpoint
// vertex so the query walks the vertex's adjacency list instead of scanning
// every edge. With both endpoints set, edges leaving the From vertex are
// filtered to those arriving at the To vertex.
func (q *Query[T]) startEndpointTraversal() *gremlingo.GraphTraversal {
	switch {
	case q.fromVertexID != nil && q.toVertexID != nil:
		return q.db.g.V(q.fromVertexID).
			OutE().
			Where(anonymousTraversal.InV().HasId(q.toVertexID))
	case q.fromVertexID != nil:
		return q.db.g.V(q.fromVertexID).OutE()
	default:
		return q.db.g.V(q.toVertexID).InE()
	}
}

// applyOrder adds the order step for OrderBy.
//
// The field "id" is the element ID, not a property, so it uses T.id.
//
// For a property, order().by('rank') removes each element that does not
// have the property "rank". Count, Delete, Updates and RemoveProperties
// would then not see those elements. Thus, for a field that can be absent,
// the step has two keys, and each key has a value for every element:
//  1. 1 if the element has the property, 0 if not;
//  2. the value of the property, or 0 if the element does not have it.
//
// Both keys use the direction of OrderBy. Elements without the property are
// first for Asc and last for Desc. The second key compares only elements
// with the same first key, so it does not compare a value with the 0.
//
// A field that Save always writes keeps the plain step order().by('name').
// A server can use an index for the plain step, and possibly not for a key
// that is a traversal.
func (q *Query[T]) applyOrder(query *gremlingo.GraphTraversal) *gremlingo.GraphTraversal {
	direction := Order.Asc
	if q.orderBy.desc {
		direction = Order.Desc
	}
	field := q.orderBy.field
	if field == "id" {
		return query.Order().By(gremlingo.T.Id, direction)
	}
	if !orderFieldCanBeAbsent[T](field) {
		return query.Order().By(field, direction)
	}
	hasProperty := anonymousTraversal.Choose(
		anonymousTraversal.Has(field),
		anonymousTraversal.Constant(1),
		anonymousTraversal.Constant(0),
	)
	value := anonymousTraversal.Coalesce(
		anonymousTraversal.Values(field),
		anonymousTraversal.Constant(0),
	)
	return query.Order().By(hasProperty, direction).By(value, direction)
}

// orderFieldCanBeAbsent returns false only if structToMap writes the
// property for every value of T. It returns true for:
//   - a property that is not in the struct tags of T;
//   - an omitempty field;
//   - a pointer field (a nil pointer is not written);
//   - a slice or map field (an empty one can have no property);
//   - the embedded last_modified field of a model that does not use it.
func orderFieldCanBeAbsent[T any](field string) bool {
	rt := reflect.TypeFor[T]()
	if rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	schema := schemaFor(rt)
	fieldSchema, ok := schema.mapFieldByTag(field)
	if !ok || fieldSchema.omitEmpty {
		return true
	}
	if field == gsmtypes.LastModified && field != schema.lastModifiedProperty {
		return true
	}
	kind := rt.FieldByIndex(fieldSchema.index).Type.Kind()
	return kind == reflect.Pointer || kind == reflect.Slice || kind == reflect.Map
}

func (q *Query[T]) doOrderSkipRange(query *gremlingo.GraphTraversal) *gremlingo.GraphTraversal {
	if q.orderBy != nil {
		query = q.applyOrder(query)
	}

	// Apply offset
	if q.offset != nil {
		query = query.Skip(*q.offset)
	}

	// Apply limit
	if q.limit != nil {
		query = query.Limit(*q.limit)
	}

	// Apply range
	if q.rangeCondition != nil {
		query = query.Range(q.rangeCondition.lower, q.rangeCondition.upper)
	}
	return query
}

func (q *Query[T]) addQueryConditions(query *gremlingo.GraphTraversal) {
	for _, condition := range q.conditions {
		switch {
		case condition.traversal != nil:
			query = query.Where(condition.traversal)
		case condition.idLookup:
			query = query.HasId(condition.predicate)
		default:
			query = query.Has(condition.field, condition.predicate)
		}
	}
}

// ToMapTraversal converts a Gremlin traversal to a map traversal using valuemap and projecting the subtraversals
// if there are no subtraversals, it will return the query.ValueMap(args...).By(
//
//		anonymousTraversal.Choose(
//			anonymousTraversal.Count(Scope.Local).Is(P.Eq(1)),
//			anonymousTraversal.Unfold(),
//			anonymousTraversal.Identity(),
//		),
//	)
func ToMapTraversal(
	query *gremlingo.GraphTraversal,
	subtraversals map[string]*gremlingo.GraphTraversal,
	args ...any,
) *gremlingo.GraphTraversal {
	if len(subtraversals) == 0 {
		return query.ValueMap(args...).By(unfoldSingleValueTraversal())
	}
	return query.Local(mergedValueMapTraversal(subtraversals, args...))
}

// unfoldSingleValueTraversal is the ValueMap by-modulator that unfolds
// single-cardinality property lists into plain values.
func unfoldSingleValueTraversal() *gremlingo.GraphTraversal {
	return anonymousTraversal.Choose(
		anonymousTraversal.Count(Scope.Local).Is(P.Eq(1)),
		anonymousTraversal.Unfold(),
		anonymousTraversal.Identity(),
	)
}

// mergedValueMapTraversal builds an anonymous traversal that merges a vertex's
// value map with projected subtraversal results into a single flat map keyed
// by property names and subtraversal aliases. It is used for the root query
// and recursively for nested preloads.
func mergedValueMapTraversal(
	subtraversals map[string]*gremlingo.GraphTraversal,
	args ...any,
) *gremlingo.GraphTraversal {
	subtraversalsKeys := make([]any, 0, len(subtraversals))
	for key := range subtraversals {
		subtraversalsKeys = append(subtraversalsKeys, key)
	}
	projectQuery := anonymousTraversal.Project(subtraversalsKeys...)
	for _, key := range subtraversalsKeys {
		keyString := key.(string) //nolint:errcheck //we already know this is a string
		projectQuery = projectQuery.By(subtraversals[keyString])
	}
	return anonymousTraversal.Union(
		anonymousTraversal.ValueMap(args...).By(unfoldSingleValueTraversal()),
		projectQuery,
	).Unfold().Group().By(gremlingo.Column.Keys).By(anonymousTraversal.Select(gremlingo.Column.Values))
}
