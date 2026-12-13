package driver_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/google/uuid"
	"github.com/jbrusegaard/graph-struct-manager/comparator"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

// sliceCardinalityBase implements gsmtypes.VertexType without the created_at
// and last_modified tags, and it turns off last-modified tracking. Thus the
// generated traversals contain no timestamps and the expected strings are
// exact.
type sliceCardinalityBase struct {
	ID any `gremlin:"id"`
}

func (v *sliceCardinalityBase) GetVertexID() any                 { return v.ID }
func (v *sliceCardinalityBase) GetVertexLastModified() time.Time { return time.Time{} }
func (v *sliceCardinalityBase) GetVertexCreatedAt() time.Time    { return time.Time{} }
func (v *sliceCardinalityBase) SetVertexID(id any)               { v.ID = id }
func (v *sliceCardinalityBase) SetVertexLastModified(time.Time)  {}
func (v *sliceCardinalityBase) SetVertexCreatedAt(time.Time)     {}
func (v *sliceCardinalityBase) LastModifiedProperty() string     { return "" }

// Each model has exactly one property. Thus the property order and the order
// of the Save drop list cannot change the expected strings.
type sliceCardinalityTags struct {
	sliceCardinalityBase
	Tags []string `gremlin:"tags"`
}

func (v *sliceCardinalityTags) Label() string { return "slice_tags" }

type sliceCardinalityPtrTags struct {
	sliceCardinalityBase
	Tags *[]string `gremlin:"tags,omitempty"`
}

func (v *sliceCardinalityPtrTags) Label() string { return "slice_ptr" }

type sliceCardinalityBytes struct {
	sliceCardinalityBase
	Data []byte `gremlin:"data"`
}

func (v *sliceCardinalityBytes) Label() string { return "slice_bytes" }

// sliceCardinalityAny has a field with the declared type any. A slice in it
// is written like any other slice (a known limitation, see the README).
type sliceCardinalityAny struct {
	sliceCardinalityBase
	Value any `gremlin:"value"`
}

func (v *sliceCardinalityAny) Label() string { return "slice_any" }

type sliceCardinalityNested struct {
	sliceCardinalityBase
	Items []any `gremlin:"items"`
}

func (v *sliceCardinalityNested) Label() string { return "slice_nested" }

// sliceCardinalityUUIDs has a slice of UUIDs. A uuid.UUID is an array, but
// gremlin-go writes it as one value, so the slice is written per element.
type sliceCardinalityUUIDs struct {
	sliceCardinalityBase
	IDs []uuid.UUID `gremlin:"ids"`
}

func (v *sliceCardinalityUUIDs) Label() string { return "slice_uuids" }

type sliceCardinalityPtrElems struct {
	sliceCardinalityBase
	Tags []*string `gremlin:"tags"`
}

func (v *sliceCardinalityPtrElems) Label() string { return "slice_ptr_elems" }

// sliceCardinalityLoadVertex is the target of the load test.
type sliceCardinalityLoadVertex struct {
	Tags  []string `gremlin:"tags"`
	Data  []byte   `gremlin:"data"`
	Value any      `gremlin:"value"`
}

type sliceCardinalityWrite func(db *driver.GremlinDriver) error

// sliceCardinalityCreateOf calls the public driver.Create with a copy of v.
func sliceCardinalityCreateOf[T any](v T) sliceCardinalityWrite {
	return func(db *driver.GremlinDriver) error { return driver.Create(db, &v) }
}

// sliceCardinalitySaveOf calls the public driver.Save for v with the id v1,
// so that Save takes the path for an existing vertex.
func sliceCardinalitySaveOf[T any](v T) sliceCardinalityWrite {
	return func(db *driver.GremlinDriver) error {
		vertex, ok := any(&v).(gsmtypes.VertexType)
		if !ok {
			panic("model does not implement VertexType")
		}
		vertex.SetVertexID("v1")
		return driver.Save(db, &v)
	}
}

// sliceCardinalityUpdatesOf calls Model[T](db).IDs("v1").Updates(properties).
func sliceCardinalityUpdatesOf[T any](properties map[string]any) sliceCardinalityWrite {
	return func(db *driver.GremlinDriver) error {
		return driver.Model[T](db).IDs("v1").Updates(properties)
	}
}

// TestSliceCardinalityWritePaths checks the exact traversal that Create,
// Save, and Updates send for a vertex slice in each driver mode. For a
// non-empty slice, Save and Updates write the same property steps. Empty and
// nil slices keep the traversal from main.
func TestSliceCardinalityWritePaths(t *testing.T) {
	tags := []string{"x", "y"}
	oneTag := []string{"x"}
	data := []byte{1, 2}
	nested := []any{[]any{1, 2}}
	uuid1 := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	uuid2 := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	uuids := []uuid.UUID{uuid1, uuid2}
	oneUUID := []uuid.UUID{uuid1}
	elemA := "a"
	ptrElems := []*string{&elemA, nil}
	tests := []struct {
		name  string
		mode  driver.DatabaseDriver
		op    string
		write sliceCardinalityWrite
		want  string
	}{
		// Default mode: a non-empty slice is one list property per element.
		{
			name:  "slice",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityTags{Tags: tags}),
			want: "g.addV('slice_tags').property(list,'tags','x')" +
				".property(list,'tags','y').id()",
		},
		{
			name:  "slice",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityTags{Tags: tags}),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())" +
				".property(list,'tags','x').property(list,'tags','y')",
		},
		{
			name:  "slice",
			mode:  driver.Gremlin,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityTags](map[string]any{"tags": tags}),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())" +
				".property(list,'tags','x').property(list,'tags','y')",
		},
		// Default mode: an empty or nil slice is unchanged from main. Create and Save write one single property with the empty slice (the translator shows no value). Updates only drops.
		{
			name:  "empty slice",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityTags{Tags: []string{}}),
			want:  "g.addV('slice_tags').property(single,'tags',).id()",
		},
		{
			name:  "empty slice",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityTags{Tags: []string{}}),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())" +
				".property(single,'tags',)",
		},
		{
			name:  "nil slice",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityTags{Tags: nil}),
			want:  "g.addV('slice_tags').property(single,'tags',).id()",
		},
		{
			name:  "nil slice",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityTags{Tags: nil}),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())" +
				".property(single,'tags',)",
		},
		{
			name: "empty slice",
			mode: driver.Gremlin,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityTags](
				map[string]any{"tags": []string{}},
			),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())",
		},
		{
			name: "nil slice",
			mode: driver.Gremlin,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityTags](
				map[string]any{"tags": []string(nil)},
			),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())",
		},
		{
			name:  "untyped nil",
			mode:  driver.Gremlin,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityTags](map[string]any{"tags": nil}),
			want:  "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())",
		},
		// Default mode: a pointer to a slice is written as the slice.
		{
			name:  "pointer to slice",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityPtrTags{Tags: &tags}),
			want: "g.addV('slice_ptr').property(list,'tags','x')" +
				".property(list,'tags','y').id()",
		},
		{
			name:  "pointer to slice",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityPtrTags{Tags: &tags}),
			want: "g.V('v1').hasLabel('slice_ptr').sideEffect(properties('tags').drop())" +
				".property(list,'tags','x').property(list,'tags','y')",
		},
		{
			name: "pointer to slice",
			mode: driver.Gremlin,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityPtrTags](
				map[string]any{"tags": &tags},
			),
			want: "g.V('v1').hasLabel('slice_ptr').sideEffect(properties('tags').drop())" +
				".property(list,'tags','x').property(list,'tags','y')",
		},
		{
			name: "nil pointer",
			mode: driver.Gremlin,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityPtrTags](
				map[string]any{"tags": (*[]string)(nil)},
			),
			want: "g.V('v1').hasLabel('slice_ptr').sideEffect(properties('tags').drop())",
		},
		// Default mode: a byte slice is one single property.
		{
			name:  "byte slice",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityBytes{Data: data}),
			want:  "g.addV('slice_bytes').property(single,'data',[1,2]).id()",
		},
		{
			name:  "byte slice",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityBytes{Data: data}),
			want: "g.V('v1').hasLabel('slice_bytes').sideEffect(properties('data').drop())" +
				".property(single,'data',[1,2])",
		},
		{
			name:  "byte slice",
			mode:  driver.Gremlin,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityBytes](map[string]any{"data": data}),
			want: "g.V('v1').hasLabel('slice_bytes').sideEffect(properties('data').drop())" +
				".property(single,'data',[1,2])",
		},
		{
			name:  "empty byte slice",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityBytes{Data: []byte{}}),
			want:  "g.addV('slice_bytes').property(single,'data',).id()",
		},
		{
			name: "empty byte slice",
			mode: driver.Gremlin,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityBytes](
				map[string]any{"data": []byte{}},
			),
			want: "g.V('v1').hasLabel('slice_bytes').sideEffect(properties('data').drop())",
		},
		// Neptune: a non-empty slice is one set property per element.
		{
			name:  "slice",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityTags{Tags: tags}),
			want: "g.addV('slice_tags').property(set,'tags','x')" +
				".property(set,'tags','y').id()",
		},
		{
			name:  "slice",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityTags{Tags: tags}),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())" +
				".property(set,'tags','x').property(set,'tags','y')",
		},
		{
			name:  "slice",
			mode:  driver.Neptune,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityTags](map[string]any{"tags": tags}),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())" +
				".property(set,'tags','x').property(set,'tags','y')",
		},
		// Neptune: an empty or nil slice is unchanged from main. No property is written.
		{
			name:  "empty slice",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityTags{Tags: []string{}}),
			want:  "g.addV('slice_tags').id()",
		},
		{
			name:  "empty slice",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityTags{Tags: []string{}}),
			want:  "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())",
		},
		{
			name:  "nil slice",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityTags{Tags: nil}),
			want:  "g.addV('slice_tags').id()",
		},
		{
			name:  "nil slice",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityTags{Tags: nil}),
			want:  "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())",
		},
		{
			name: "empty slice",
			mode: driver.Neptune,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityTags](
				map[string]any{"tags": []string{}},
			),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())",
		},
		{
			name: "nil slice",
			mode: driver.Neptune,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityTags](
				map[string]any{"tags": []string(nil)},
			),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())",
		},
		{
			name:  "untyped nil",
			mode:  driver.Neptune,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityTags](map[string]any{"tags": nil}),
			want:  "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())",
		},
		// Neptune: a pointer to a slice is written as the slice.
		{
			name:  "pointer to slice",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityPtrTags{Tags: &tags}),
			want: "g.addV('slice_ptr').property(set,'tags','x')" +
				".property(set,'tags','y').id()",
		},
		{
			name:  "pointer to slice",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityPtrTags{Tags: &tags}),
			want: "g.V('v1').hasLabel('slice_ptr').sideEffect(properties('tags').drop())" +
				".property(set,'tags','x').property(set,'tags','y')",
		},
		{
			name: "pointer to slice",
			mode: driver.Neptune,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityPtrTags](
				map[string]any{"tags": &tags},
			),
			want: "g.V('v1').hasLabel('slice_ptr').sideEffect(properties('tags').drop())" +
				".property(set,'tags','x').property(set,'tags','y')",
		},
		{
			name: "nil pointer",
			mode: driver.Neptune,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityPtrTags](
				map[string]any{"tags": (*[]string)(nil)},
			),
			want: "g.V('v1').hasLabel('slice_ptr').sideEffect(properties('tags').drop())",
		},
		// Neptune: a byte slice is one set property per byte, as on main.
		{
			name:  "byte slice",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityBytes{Data: data}),
			want:  "g.addV('slice_bytes').property(set,'data',1).property(set,'data',2).id()",
		},
		{
			name:  "byte slice",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityBytes{Data: data}),
			want: "g.V('v1').hasLabel('slice_bytes').sideEffect(properties('data').drop())" +
				".property(set,'data',1).property(set,'data',2)",
		},
		{
			name:  "byte slice",
			mode:  driver.Neptune,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityBytes](map[string]any{"data": data}),
			want: "g.V('v1').hasLabel('slice_bytes').sideEffect(properties('data').drop())" +
				".property(set,'data',1).property(set,'data',2)",
		},
		{
			name:  "empty byte slice",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityBytes{Data: []byte{}}),
			want:  "g.addV('slice_bytes').id()",
		},
		{
			name: "empty byte slice",
			mode: driver.Neptune,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityBytes](
				map[string]any{"data": []byte{}},
			),
			want: "g.V('v1').hasLabel('slice_bytes').sideEffect(properties('data').drop())",
		},
		// Default mode: a one-element slice in a slice field is one list property.
		{
			name:  "one-element slice",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityTags{Tags: oneTag}),
			want:  "g.addV('slice_tags').property(list,'tags','x').id()",
		},
		{
			name:  "one-element slice",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityTags{Tags: oneTag}),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())" +
				".property(list,'tags','x')",
		},
		{
			name:  "one-element slice",
			mode:  driver.Gremlin,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityTags](map[string]any{"tags": oneTag}),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())" +
				".property(list,'tags','x')",
		},
		// Default mode: known limitation. A slice in an any field is written per element. One element then loads back as a single value.
		{
			name:  "slice in any field",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityAny{Value: oneTag}),
			want:  "g.addV('slice_any').property(list,'value','x').id()",
		},
		{
			name:  "slice in any field",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityAny{Value: oneTag}),
			want: "g.V('v1').hasLabel('slice_any').sideEffect(properties('value').drop())" +
				".property(list,'value','x')",
		},
		{
			name:  "slice in any field",
			mode:  driver.Gremlin,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityAny](map[string]any{"value": oneTag}),
			want: "g.V('v1').hasLabel('slice_any').sideEffect(properties('value').drop())" +
				".property(list,'value','x')",
		},
		// Default mode: a slice of lists is one single property, as main wrote on Create and Save. Updates now writes the same (main wrote one list property per element).
		{
			name:  "nested slice",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityNested{Items: nested}),
			want:  "g.addV('slice_nested').property(single,'items',[[1,2]]).id()",
		},
		{
			name:  "nested slice",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityNested{Items: nested}),
			want: "g.V('v1').hasLabel('slice_nested').sideEffect(properties('items').drop())" +
				".property(single,'items',[[1,2]])",
		},
		{
			name: "nested slice",
			mode: driver.Gremlin,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityNested](
				map[string]any{"items": nested},
			),
			want: "g.V('v1').hasLabel('slice_nested').sideEffect(properties('items').drop())" +
				".property(single,'items',[[1,2]])",
		},
		// Neptune: a one-element slice in a slice field is one set property.
		{
			name:  "one-element slice",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityTags{Tags: oneTag}),
			want:  "g.addV('slice_tags').property(set,'tags','x').id()",
		},
		{
			name:  "one-element slice",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityTags{Tags: oneTag}),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())" +
				".property(set,'tags','x')",
		},
		{
			name:  "one-element slice",
			mode:  driver.Neptune,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityTags](map[string]any{"tags": oneTag}),
			want: "g.V('v1').hasLabel('slice_tags').sideEffect(properties('tags').drop())" +
				".property(set,'tags','x')",
		},
		// Neptune: known limitation. A slice in an any field is written per element. One element then loads back as a single value.
		{
			name:  "slice in any field",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityAny{Value: oneTag}),
			want:  "g.addV('slice_any').property(set,'value','x').id()",
		},
		{
			name:  "slice in any field",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityAny{Value: oneTag}),
			want: "g.V('v1').hasLabel('slice_any').sideEffect(properties('value').drop())" +
				".property(set,'value','x')",
		},
		{
			name:  "slice in any field",
			mode:  driver.Neptune,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityAny](map[string]any{"value": oneTag}),
			want: "g.V('v1').hasLabel('slice_any').sideEffect(properties('value').drop())" +
				".property(set,'value','x')",
		},
		// Neptune: a slice of lists is one set property per element, as on main.
		{
			name:  "nested slice",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityNested{Items: nested}),
			want:  "g.addV('slice_nested').property(set,'items',[1,2]).id()",
		},
		{
			name:  "nested slice",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityNested{Items: nested}),
			want: "g.V('v1').hasLabel('slice_nested').sideEffect(properties('items').drop())" +
				".property(set,'items',[1,2])",
		},
		{
			name: "nested slice",
			mode: driver.Neptune,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityNested](
				map[string]any{"items": nested},
			),
			want: "g.V('v1').hasLabel('slice_nested').sideEffect(properties('items').drop())" +
				".property(set,'items',[1,2])",
		},
		// Default mode: a slice of UUIDs is one list property per UUID. gremlin-go writes a UUID as one value.
		{
			name:  "uuid slice",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityUUIDs{IDs: uuids}),
			want: "g.addV('slice_uuids').property(list,'ids',00000000-0000-0000-0000-000000000001)" +
				".property(list,'ids',00000000-0000-0000-0000-000000000002).id()",
		},
		{
			name:  "uuid slice",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityUUIDs{IDs: uuids}),
			want: "g.V('v1').hasLabel('slice_uuids').sideEffect(properties('ids').drop())" +
				".property(list,'ids',00000000-0000-0000-0000-000000000001).property(list,'ids',00000000-0000-0000-0000-000000000002)",
		},
		{
			name:  "uuid slice",
			mode:  driver.Gremlin,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityUUIDs](map[string]any{"ids": uuids}),
			want: "g.V('v1').hasLabel('slice_uuids').sideEffect(properties('ids').drop())" +
				".property(list,'ids',00000000-0000-0000-0000-000000000001).property(list,'ids',00000000-0000-0000-0000-000000000002)",
		},
		{
			name:  "one-element uuid slice",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityUUIDs{IDs: oneUUID}),
			want:  "g.addV('slice_uuids').property(list,'ids',00000000-0000-0000-0000-000000000001).id()",
		},
		{
			name:  "one-element uuid slice",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityUUIDs{IDs: oneUUID}),
			want: "g.V('v1').hasLabel('slice_uuids').sideEffect(properties('ids').drop())" +
				".property(list,'ids',00000000-0000-0000-0000-000000000001)",
		},
		{
			name:  "one-element uuid slice",
			mode:  driver.Gremlin,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityUUIDs](map[string]any{"ids": oneUUID}),
			want: "g.V('v1').hasLabel('slice_uuids').sideEffect(properties('ids').drop())" +
				".property(list,'ids',00000000-0000-0000-0000-000000000001)",
		},
		// Neptune: a slice of UUIDs is one set property per UUID. gremlin-go writes a UUID as one value.
		{
			name:  "uuid slice",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityUUIDs{IDs: uuids}),
			want: "g.addV('slice_uuids').property(set,'ids',00000000-0000-0000-0000-000000000001)" +
				".property(set,'ids',00000000-0000-0000-0000-000000000002).id()",
		},
		{
			name:  "uuid slice",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityUUIDs{IDs: uuids}),
			want: "g.V('v1').hasLabel('slice_uuids').sideEffect(properties('ids').drop())" +
				".property(set,'ids',00000000-0000-0000-0000-000000000001).property(set,'ids',00000000-0000-0000-0000-000000000002)",
		},
		{
			name:  "uuid slice",
			mode:  driver.Neptune,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityUUIDs](map[string]any{"ids": uuids}),
			want: "g.V('v1').hasLabel('slice_uuids').sideEffect(properties('ids').drop())" +
				".property(set,'ids',00000000-0000-0000-0000-000000000001).property(set,'ids',00000000-0000-0000-0000-000000000002)",
		},
		{
			name:  "one-element uuid slice",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityUUIDs{IDs: oneUUID}),
			want:  "g.addV('slice_uuids').property(set,'ids',00000000-0000-0000-0000-000000000001).id()",
		},
		{
			name:  "one-element uuid slice",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityUUIDs{IDs: oneUUID}),
			want: "g.V('v1').hasLabel('slice_uuids').sideEffect(properties('ids').drop())" +
				".property(set,'ids',00000000-0000-0000-0000-000000000001)",
		},
		{
			name:  "one-element uuid slice",
			mode:  driver.Neptune,
			op:    "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityUUIDs](map[string]any{"ids": oneUUID}),
			want: "g.V('v1').hasLabel('slice_uuids').sideEffect(properties('ids').drop())" +
				".property(set,'ids',00000000-0000-0000-0000-000000000001)",
		},
		// Default mode: a pointer element is written by value. A nil element is not written.
		{
			name:  "pointer elements",
			mode:  driver.Gremlin,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityPtrElems{Tags: ptrElems}),
			want:  "g.addV('slice_ptr_elems').property(list,'tags','a').id()",
		},
		{
			name:  "pointer elements",
			mode:  driver.Gremlin,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityPtrElems{Tags: ptrElems}),
			want:  "g.V('v1').hasLabel('slice_ptr_elems').sideEffect(properties('tags').drop()).property(list,'tags','a')",
		},
		{
			name: "pointer elements",
			mode: driver.Gremlin,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityPtrElems](
				map[string]any{"tags": ptrElems},
			),
			want: "g.V('v1').hasLabel('slice_ptr_elems').sideEffect(properties('tags').drop()).property(list,'tags','a')",
		},
		// Neptune: a pointer element is written by value. A nil element is not written.
		{
			name:  "pointer elements",
			mode:  driver.Neptune,
			op:    "create",
			write: sliceCardinalityCreateOf(sliceCardinalityPtrElems{Tags: ptrElems}),
			want:  "g.addV('slice_ptr_elems').property(set,'tags','a').id()",
		},
		{
			name:  "pointer elements",
			mode:  driver.Neptune,
			op:    "save",
			write: sliceCardinalitySaveOf(sliceCardinalityPtrElems{Tags: ptrElems}),
			want:  "g.V('v1').hasLabel('slice_ptr_elems').sideEffect(properties('tags').drop()).property(set,'tags','a')",
		},
		{
			name: "pointer elements",
			mode: driver.Neptune,
			op:   "updates",
			write: sliceCardinalityUpdatesOf[sliceCardinalityPtrElems](
				map[string]any{"tags": ptrElems},
			),
			want: "g.V('v1').hasLabel('slice_ptr_elems').sideEffect(properties('tags').drop()).property(set,'tags','a')",
		},
	}

	for _, test := range tests {
		t.Run(string(test.mode)+"/"+test.op+"/"+test.name, func(t *testing.T) {
			db := driver.NewOfflineDriverSliceCardinality(test.mode)
			got, err := driver.CaptureTraversalSliceCardinality(
				db, func() error { return test.write(db) },
			)
			if err != nil {
				t.Fatalf("capture traversal: %v", err)
			}
			if got != test.want {
				t.Errorf("traversal mismatch\n got: %s\nwant: %s", got, test.want)
			}
		})
	}
}

// TestSliceCardinalityLoadsBothShapes checks that the read path loads a slice
// from each stored shape. Find reads properties with
// valueMap().by(choose(count(local).is(1), unfold(), identity())), so:
//   - per-element properties arrive as a list of values, or as one plain
//     value when the slice has one element;
//   - one list-valued property (the old default-mode Save shape) arrives as
//     its list, because the by() step unfolds the one-entry outer list.
func TestSliceCardinalityLoadsBothShapes(t *testing.T) {
	tests := []struct {
		name      string
		data      map[any]any
		wantTags  []string
		wantData  []byte
		wantValue any
	}{
		{
			name:     "per-element properties or old list-valued property",
			data:     map[any]any{"tags": []any{"x", "y"}},
			wantTags: []string{"x", "y"},
		},
		{
			name:     "one per-element property in a slice field",
			data:     map[any]any{"tags": "x"},
			wantTags: []string{"x"},
		},
		{
			// Known limitation: the any field cannot restore the slice.
			name:      "one per-element property in an any field",
			data:      map[any]any{"value": "x"},
			wantValue: "x",
		},
		{
			name:     "byte slice as a list of bytes",
			data:     map[any]any{"data": []any{byte(1), byte(2)}},
			wantData: []byte{1, 2},
		},
		{
			name:     "byte slice with one byte",
			data:     map[any]any{"data": byte(1)},
			wantData: []byte{1},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var v sliceCardinalityLoadVertex
			err := driver.UnloadGremlinResultIntoStruct(&v, &gremlingo.Result{Data: test.data})
			if err != nil {
				t.Fatalf("unload: %v", err)
			}
			if !reflect.DeepEqual(v.Tags, test.wantTags) {
				t.Errorf("Tags = %#v, want %#v", v.Tags, test.wantTags)
			}
			if !reflect.DeepEqual(v.Data, test.wantData) {
				t.Errorf("Data = %#v, want %#v", v.Data, test.wantData)
			}
			if !reflect.DeepEqual(v.Value, test.wantValue) {
				t.Errorf("Value = %#v, want %#v", v.Value, test.wantValue)
			}
		})
	}
}

// TestSliceCardinalityWhereMatchesElementIntegration needs a Gremlin server.
// It opens the driver in the default mode, also when the suite runs as
// Neptune. It checks the stored shape after Create, Save, and Updates, and
// the query rules in the README "Slice storage" section.
func TestSliceCardinalityWhereMatchesElementIntegration(t *testing.T) {
	t.Cleanup(func() { cleanDB(t) })
	db, err := driver.Open(DbURL, driver.Config{Driver: driver.Gremlin})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	count := func(t *testing.T, query *driver.Query[testVertexForUtils]) int {
		t.Helper()
		found, findErr := query.Find()
		if findErr != nil {
			t.Fatalf("find: %v", findErr)
		}
		return len(found)
	}
	where := func(op comparator.Comparator, value any) *driver.Query[testVertexForUtils] {
		return driver.Model[testVertexForUtils](db).Where("listTest", op, value)
	}

	// load reads the vertex back into the struct.
	load := func(t *testing.T, id any) testVertexForUtils {
		t.Helper()
		loaded, loadErr := driver.Model[testVertexForUtils](db).ID(id)
		if loadErr != nil {
			t.Fatalf("load vertex %v: %v", id, loadErr)
		}
		return loaded
	}
	// sorted removes the element order from the check.
	sorted := func(values []string) []string {
		return slices.Sorted(slices.Values(values))
	}

	model := &testVertexForUtils{Name: "slice-card", ListTest: []string{"a", "b"}}
	if err = driver.Create(db, model); err != nil {
		t.Fatal(err)
	}
	if got := sorted(load(t, model.ID).ListTest); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("after Create: loaded listTest %v, want [a b]", got)
	}

	// Query rules for a slice field.
	if got := count(t, where(comparator.EQ, "a")); got != 1 {
		t.Errorf("EQ a: %d vertices, want 1", got)
	}
	if got := count(t, where(comparator.EQ, []string{"a", "b"})); got != 0 {
		t.Errorf("EQ [a b]: %d vertices, want 0 (a whole slice does not match)", got)
	}
	if got := count(t, where(comparator.IN, []string{"a", "z"})); got != 1 {
		t.Errorf("IN [a z]: %d vertices, want 1", got)
	}
	if got := count(t, where(comparator.NEQ, "a")); got != 1 {
		t.Errorf("NEQ a: %d vertices, want 1 (element b matches)", got)
	}
	if got := count(t, where(comparator.WITHOUT, []string{"a"})); got != 1 {
		t.Errorf("WITHOUT [a]: %d vertices, want 1 (element b matches)", got)
	}
	notA := driver.Model[testVertexForUtils](db).
		WhereTraversal(gremlingo.T__.Not(gremlingo.T__.Has("listTest", "a")))
	if got := count(t, notA); got != 0 {
		t.Errorf("not(has(listTest, a)): %d vertices, want 0", got)
	}
	label := driver.GetLabelFromVertexForTest(model)
	raw, err := db.Label(label).Has("name", "slice-card").Next()
	if err != nil {
		t.Fatal(err)
	}
	rawMap, ok := raw.GetInterface().(map[any]any)
	if !ok {
		t.Fatalf("RawQuery.Next result %T, want a map", raw.GetInterface())
	}
	if element, isString := rawMap["listTest"].(string); !isString ||
		(element != "a" && element != "b") {
		t.Errorf("RawQuery.Next listTest = %#v, want one element", rawMap["listTest"])
	}

	// One element checks that the unfold on load still gives a slice.
	model.ListTest = []string{"c"}
	if err = driver.Save(db, model); err != nil {
		t.Fatal(err)
	}
	if got := load(t, model.ID).ListTest; !slices.Equal(got, []string{"c"}) {
		t.Errorf("after Save: loaded listTest %v, want [c]", got)
	}
	if got := count(t, where(comparator.EQ, "c")); got != 1 {
		t.Errorf("after Save: %d vertices with listTest=c, want 1", got)
	}
	if got := count(t, where(comparator.EQ, "a")); got != 0 {
		t.Errorf("after Save: %d vertices with stale listTest=a, want 0", got)
	}

	err = driver.Model[testVertexForUtils](db).
		IDs(model.ID).
		Updates(map[string]any{"listTest": []string{"e"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := count(t, where(comparator.EQ, "e")); got != 1 {
		t.Errorf("after Updates: %d vertices with listTest=e, want 1", got)
	}

	// Save writes an empty slice as one empty list: it loads as an empty slice.
	model.ListTest = []string{}
	if err = driver.Save(db, model); err != nil {
		t.Fatal(err)
	}
	if got := load(t, model.ID).ListTest; got == nil || len(got) != 0 {
		t.Errorf("after Save of an empty slice: loaded listTest %#v, want []string{}", got)
	}

	// Updates with an empty slice removes the property: it loads as nil.
	err = driver.Model[testVertexForUtils](db).
		IDs(model.ID).
		Updates(map[string]any{"listTest": []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if got := load(t, model.ID).ListTest; got != nil {
		t.Errorf("after Updates with an empty slice: loaded listTest %#v, want nil", got)
	}
}

// TestSliceCardinalityOldShapeIntegration needs a Gremlin server. It writes
// a slice in the shape of earlier releases (one property that holds the whole
// list) and checks the README statements about that data.
func TestSliceCardinalityOldShapeIntegration(t *testing.T) {
	t.Cleanup(func() { cleanDB(t) })
	db, err := driver.Open(DbURL, driver.Config{Driver: driver.Gremlin})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	label := driver.GetLabelFromVertexForTest(&testVertexForUtils{})
	id, err := db.G().AddV(label).
		Property(gremlingo.Cardinality.Single, "name", "old-shape").
		Property(gremlingo.Cardinality.Single, "listTest", []string{"a", "b"}).
		Id().
		Next()
	if err != nil {
		t.Fatal(err)
	}

	loaded, err := driver.Model[testVertexForUtils](db).ID(id.GetInterface())
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(
		slices.Values(loaded.ListTest),
	); !slices.Equal(
		got,
		[]string{"a", "b"},
	) {
		t.Errorf("old shape: loaded listTest %v, want [a b]", got)
	}
	countA := func(t *testing.T) int {
		t.Helper()
		found, findErr := driver.Model[testVertexForUtils](db).
			Where("listTest", comparator.EQ, "a").
			Find()
		if findErr != nil {
			t.Fatalf("find: %v", findErr)
		}
		return len(found)
	}
	if got := countA(t); got != 0 {
		t.Errorf("old shape: %d vertices with listTest=a, want 0", got)
	}

	if err = driver.Save(db, &loaded); err != nil {
		t.Fatal(err)
	}
	if got := countA(t); got != 1 {
		t.Errorf("after Save: %d vertices with listTest=a, want 1", got)
	}
}
