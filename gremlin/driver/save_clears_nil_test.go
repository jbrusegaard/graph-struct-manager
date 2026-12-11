package driver_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
)

// saveClearsNilVertexBase implements gsmtypes.VertexType without tagged
// timestamp fields. Each test model then writes one property only, so the
// translated traversal does not depend on map iteration order.
type saveClearsNilVertexBase struct {
	ID any `gremlin:"id"`
}

func (v *saveClearsNilVertexBase) GetVertexID() any                 { return v.ID }
func (v *saveClearsNilVertexBase) GetVertexLastModified() time.Time { return time.Time{} }
func (v *saveClearsNilVertexBase) GetVertexCreatedAt() time.Time    { return time.Time{} }
func (v *saveClearsNilVertexBase) SetVertexID(id any)               { v.ID = id }
func (v *saveClearsNilVertexBase) SetVertexLastModified(time.Time)  {}
func (v *saveClearsNilVertexBase) SetVertexCreatedAt(time.Time)     {}

// saveClearsNilEdgeBase is the edge version of saveClearsNilVertexBase.
type saveClearsNilEdgeBase struct {
	ID any `gremlin:"id"`
}

func (e *saveClearsNilEdgeBase) GetEdgeID() any                 { return e.ID }
func (e *saveClearsNilEdgeBase) GetEdgeLastModified() time.Time { return time.Time{} }
func (e *saveClearsNilEdgeBase) GetEdgeCreatedAt() time.Time    { return time.Time{} }
func (e *saveClearsNilEdgeBase) SetEdgeID(id any)               { e.ID = id }
func (e *saveClearsNilEdgeBase) SetEdgeLastModified(time.Time)  {}
func (e *saveClearsNilEdgeBase) SetEdgeCreatedAt(time.Time)     {}

type saveClearsNilPlain struct {
	saveClearsNilVertexBase

	Name string  `gremlin:"name"`
	Nick *string `gremlin:"nick"`
}

type saveClearsNilOmitEmpty struct {
	saveClearsNilVertexBase

	Name string  `gremlin:"name"`
	Nick *string `gremlin:"nick,omitempty"`
}

type saveClearsNilPointerOnly struct {
	saveClearsNilVertexBase

	Nick *string `gremlin:"nick"`
}

type saveClearsNilWithSlice struct {
	saveClearsNilVertexBase

	Tags []string `gremlin:"tags"`
	Nick *string  `gremlin:"nick"`
	Bio  *string  `gremlin:"bio"`
}

type saveClearsNilNoPointers struct {
	saveClearsNilVertexBase

	Name string `gremlin:"name"`
}

type saveClearsNilSerializer struct{ value string }

func (s saveClearsNilSerializer) SerializeGremlinValue() (string, error) {
	if s.value == "" {
		return "", errors.New("the serializer must not get a zero value in this test")
	}
	return s.value, nil
}

type saveClearsNilWithSerializer struct {
	saveClearsNilVertexBase

	Name  string                   `gremlin:"name"`
	Attrs *saveClearsNilSerializer `gremlin:"attrs"`
}

// saveClearsNilTracked renames the tracked last-modified property to a
// pointer field. Its setter does nothing, so the field stays nil.
type saveClearsNilTracked struct {
	saveClearsNilVertexBase

	Name    string     `gremlin:"name"`
	Updated *time.Time `gremlin:"updated"`
}

func (*saveClearsNilTracked) LastModifiedProperty() string { return "updated" }

type saveClearsNilWithRelations struct {
	saveClearsNilVertexBase

	Name   string                  `gremlin:"name"`
	Friend *saveClearsNilPlain     `gremlinEdge:"friend,out"`
	Count  *int                    `gremlinSubTraversal:"count"`
	Others *[]saveClearsNilPlain   `gremlinEdge:"others"`
	Empty  *saveClearsNilOmitEmpty `gremlin:"-"`
}

type saveClearsNilShadowed struct {
	Nick *string `gremlin:"nick"`
}

// saveClearsNilSharedTag has two fields with the tag "nick". The outer field
// writes the property, so the nil embedded field must not drop it.
type saveClearsNilSharedTag struct {
	saveClearsNilVertexBase
	saveClearsNilShadowed

	Nick string `gremlin:"nick"`
}

type saveClearsNilEdge struct {
	saveClearsNilEdgeBase

	Name   string   `gremlin:"name"`
	Weight *float64 `gremlin:"weight"`
}

type saveClearsNilEdgePointerOnly struct {
	saveClearsNilEdgeBase

	Weight *float64 `gremlin:"weight"`
}

type saveClearsNilEdgeOmitEmpty struct {
	saveClearsNilEdgeBase

	Name   string   `gremlin:"name"`
	Weight *float64 `gremlin:"weight,omitempty"`
}

func saveClearsNilSaveVertex[T any](v *T) func(db *driver.GremlinDriver) error {
	return func(db *driver.GremlinDriver) error { return driver.Save(db, v) }
}

func saveClearsNilSaveEdge[E any](e *E) func(db *driver.GremlinDriver) error {
	return func(db *driver.GremlinDriver) error { return driver.SaveEdge(db, e, "a", "b") }
}

func TestSaveClearsNilUpdateTraversal(t *testing.T) {
	empty := ""
	zeroWeight := 0.0
	vertexBase := saveClearsNilVertexBase{ID: "v1"}
	edgeBase := saveClearsNilEdgeBase{ID: "e1"}

	// dbDriver is empty for most rows. The slice row uses Neptune mode,
	// because Neptune writes one set-cardinality step per element. Other
	// branches change the default-mode slice write, and the Neptune write
	// does not depend on that change.
	tests := []struct {
		name     string
		dbDriver driver.DatabaseDriver
		save     func(db *driver.GremlinDriver) error
		want     string
	}{
		{
			name: "vertex nil pointer without omitempty is dropped",
			save: saveClearsNilSaveVertex(&saveClearsNilPlain{
				saveClearsNilVertexBase: vertexBase, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_plain')" +
				".sideEffect(properties('nick').drop())" +
				".property(single,'name','bob')",
		},
		{
			name: "vertex nil pointer with omitempty is not dropped",
			save: saveClearsNilSaveVertex(&saveClearsNilOmitEmpty{
				saveClearsNilVertexBase: vertexBase, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_omit_empty')" +
				".property(single,'name','bob')",
		},
		{
			name: "vertex pointer to zero value is written",
			save: saveClearsNilSaveVertex(&saveClearsNilPointerOnly{
				saveClearsNilVertexBase: vertexBase, Nick: &empty,
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_pointer_only')" +
				".property(single,'nick','')",
		},
		{
			name:     "vertex slice and nil pointers share one sorted drop",
			dbDriver: driver.Neptune,
			save: saveClearsNilSaveVertex(&saveClearsNilWithSlice{
				saveClearsNilVertexBase: vertexBase, Tags: []string{"go"},
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_with_slice')" +
				".sideEffect(properties('bio','nick','tags').drop())" +
				".property(set,'tags','go')",
		},
		{
			name: "vertex without nil pointers is unchanged",
			save: saveClearsNilSaveVertex(&saveClearsNilNoPointers{
				saveClearsNilVertexBase: vertexBase, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_no_pointers')" +
				".property(single,'name','bob')",
		},
		{
			name: "vertex nil serializer pointer is dropped and not serialized",
			save: saveClearsNilSaveVertex(&saveClearsNilWithSerializer{
				saveClearsNilVertexBase: vertexBase, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_with_serializer')" +
				".sideEffect(properties('attrs').drop())" +
				".property(single,'name','bob')",
		},
		{
			name: "vertex nil tracked last-modified pointer is not dropped",
			save: saveClearsNilSaveVertex(&saveClearsNilTracked{
				saveClearsNilVertexBase: vertexBase, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_tracked')" +
				".property(single,'name','bob')",
		},
		{
			name: "vertex nil edge, sub-traversal and ignored fields are not dropped",
			save: saveClearsNilSaveVertex(&saveClearsNilWithRelations{
				saveClearsNilVertexBase: vertexBase, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_with_relations')" +
				".property(single,'name','bob')",
		},
		{
			name: "vertex nil field is not dropped when another field writes its tag",
			save: saveClearsNilSaveVertex(&saveClearsNilSharedTag{
				saveClearsNilVertexBase: vertexBase, Nick: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_shared_tag')" +
				".property(single,'nick','bob')",
		},
		{
			name: "edge nil pointer without omitempty is dropped",
			save: saveClearsNilSaveEdge(&saveClearsNilEdge{
				saveClearsNilEdgeBase: edgeBase, Name: "knows",
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge')" +
				".sideEffect(properties('weight').drop())" +
				".property('name','knows')",
		},
		{
			name: "edge nil pointer with omitempty is not dropped",
			save: saveClearsNilSaveEdge(&saveClearsNilEdgeOmitEmpty{
				saveClearsNilEdgeBase: edgeBase, Name: "knows",
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge_omit_empty')" +
				".property('name','knows')",
		},
		{
			name: "edge pointer to zero value is written",
			save: saveClearsNilSaveEdge(&saveClearsNilEdgePointerOnly{
				saveClearsNilEdgeBase: edgeBase, Weight: &zeroWeight,
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge_pointer_only')" +
				".property('weight',0)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := driver.SaveClearsNilCaptureTraversal(tt.dbDriver, tt.save)
			if err != nil {
				t.Fatalf("capture traversal: %v", err)
			}
			if got != tt.want {
				t.Errorf("update traversal mismatch\n got: %s\nwant: %s", got, tt.want)
			}
		})
	}
}

// TestSaveClearsNilStructToMapUnchanged checks that structToMap still skips
// nil pointer fields: the nil fields are reported only to the update path.
func TestSaveClearsNilStructToMapUnchanged(t *testing.T) {
	got, err := driver.StructToMapForTest(&saveClearsNilPlain{
		ID: "v1", Name: "bob",
	})
	if err != nil {
		t.Fatalf("structToMap: %v", err)
	}
	if len(got) != 2 || got["id"] != "v1" || got["name"] != "bob" {
		t.Errorf("unexpected map: %v", got)
	}
	if _, ok := got["nick"]; ok {
		t.Errorf("nil pointer field must not be in the map: %v", got)
	}
}
