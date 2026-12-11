package driver_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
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

type saveClearsNilDropNil struct {
	saveClearsNilVertexBase

	Name string  `gremlin:"name"`
	Nick *string `gremlin:"nick,dropnil"`
}

type saveClearsNilOmitEmpty struct {
	saveClearsNilVertexBase

	Name string  `gremlin:"name"`
	Nick *string `gremlin:"nick,omitempty"`
}

type saveClearsNilOmitEmptyDropNil struct {
	saveClearsNilVertexBase

	Name string  `gremlin:"name"`
	Nick *string `gremlin:"nick,omitempty,dropnil"`
}

type saveClearsNilPointerOnly struct {
	saveClearsNilVertexBase

	Nick *string `gremlin:"nick,dropnil"`
}

// saveClearsNilWithSlice has a slice name ("tags") that sorts between the
// nil names ("bio" and "zeta"). Only a sorted list gives the expected order.
type saveClearsNilWithSlice struct {
	saveClearsNilVertexBase

	Zeta *string  `gremlin:"zeta,dropnil"`
	Tags []string `gremlin:"tags"`
	Bio  *string  `gremlin:"bio,dropnil"`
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
	Attrs *saveClearsNilSerializer `gremlin:"attrs,dropnil"`
}

// saveClearsNilTracked renames the tracked last-modified property to a
// pointer field. Its setter does nothing, so the field stays nil.
type saveClearsNilTracked struct {
	saveClearsNilVertexBase

	Name    string     `gremlin:"name"`
	Updated *time.Time `gremlin:"updated,dropnil"`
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

type saveClearsNilEmbeddedNick struct {
	Nick *string `gremlin:"nick,dropnil"`
}

// saveClearsNilSharedWritten: the outer field writes "nick", so the nil
// embedded dropnil field must not drop it.
type saveClearsNilSharedWritten struct {
	saveClearsNilVertexBase
	saveClearsNilEmbeddedNick

	Nick string `gremlin:"nick"`
}

// saveClearsNilSharedOmitted: the outer field has omitempty and is nil, so
// the stored "nick" stays, even though the embedded field has dropnil.
type saveClearsNilSharedOmitted struct {
	saveClearsNilVertexBase
	saveClearsNilEmbeddedNick

	Name string  `gremlin:"name"`
	Nick *string `gremlin:"nick,omitempty"`
}

// saveClearsNilSharedBothNil: two nil dropnil fields share "nick". The
// drop step must name "nick" one time.
type saveClearsNilSharedBothNil struct {
	saveClearsNilVertexBase
	saveClearsNilEmbeddedNick

	Name string  `gremlin:"name"`
	Nick *string `gremlin:"nick,dropnil"`
}

type saveClearsNilSlicePointer struct {
	saveClearsNilVertexBase

	Name string    `gremlin:"name"`
	Tags *[]string `gremlin:"tags,dropnil"`
}

type saveClearsNilSlicePointerDefault struct {
	saveClearsNilVertexBase

	Name string    `gremlin:"name"`
	Tags *[]string `gremlin:"tags"`
}

type saveClearsNilDoublePointer struct {
	saveClearsNilVertexBase

	Name  string   `gremlin:"name"`
	Alias **string `gremlin:"alias,dropnil"`
}

type saveClearsNilEdge struct {
	saveClearsNilEdgeBase

	Name   string   `gremlin:"name"`
	Weight *float64 `gremlin:"weight"`
}

type saveClearsNilEdgeDropNil struct {
	saveClearsNilEdgeBase

	Name   string   `gremlin:"name"`
	Weight *float64 `gremlin:"weight,dropnil"`
}

type saveClearsNilEdgeOmitEmptyDropNil struct {
	saveClearsNilEdgeBase

	Name   string   `gremlin:"name"`
	Weight *float64 `gremlin:"weight,omitempty,dropnil"`
}

type saveClearsNilSliceDropNil struct {
	saveClearsNilVertexBase

	Name string   `gremlin:"name"`
	Tags []string `gremlin:"tags,dropnil"`
}

type saveClearsNilSliceDefault struct {
	saveClearsNilVertexBase

	Name string   `gremlin:"name"`
	Tags []string `gremlin:"tags"`
}

type saveClearsNilMapDropNil struct {
	saveClearsNilVertexBase

	Name string            `gremlin:"name"`
	Meta map[string]string `gremlin:"meta,dropnil"`
}

type saveClearsNilEdgeSliceDropNil struct {
	saveClearsNilEdgeBase

	Name string   `gremlin:"name"`
	Tags []string `gremlin:"tags,dropnil"`
}

type saveClearsNilEdgeSliceOnly struct {
	saveClearsNilEdgeBase

	Tags []string `gremlin:"tags,dropnil"`
}

// saveClearsNilEdgeTwoNil declares "zeta" before "alpha", so only a sorted
// list gives the expected order.
type saveClearsNilEdgeTwoNil struct {
	saveClearsNilEdgeBase

	Name  string   `gremlin:"name"`
	Zeta  *float64 `gremlin:"zeta,dropnil"`
	Alpha *float64 `gremlin:"alpha,dropnil"`
}

type saveClearsNilEdgePointerOnly struct {
	saveClearsNilEdgeBase

	Weight *float64 `gremlin:"weight,dropnil"`
}

func saveClearsNilSaveVertex[T any](v *T) func(db *driver.GremlinDriver) error {
	return func(db *driver.GremlinDriver) error { return driver.Save(db, v) }
}

func saveClearsNilSaveEdge[E any](e *E) func(db *driver.GremlinDriver) error {
	return func(db *driver.GremlinDriver) error { return driver.SaveEdge(db, e, "a", "b") }
}

type saveClearsNilRow struct {
	name string
	// dbDriver is empty for most rows. The slice row uses Neptune mode,
	// because Neptune writes one set-cardinality step per element. Other
	// branches change the default-mode slice write, and the Neptune write
	// does not depend on that change.
	dbDriver driver.DatabaseDriver
	// dropNil has the same effect as Config.DropNilPointers.
	dropNil bool
	save    func(db *driver.GremlinDriver) error
	want    string
}

func saveClearsNilVertexRows() []saveClearsNilRow {
	empty := ""
	var nilString *string
	base := saveClearsNilVertexBase{ID: "v1"}
	const nameBob = ".property(single,'name','bob')"

	return []saveClearsNilRow{
		{
			name: "nil pointer without dropnil keeps the stored value",
			save: saveClearsNilSaveVertex(&saveClearsNilPlain{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_plain')" + nameBob,
		},
		{
			name: "nil pointer with dropnil is dropped",
			save: saveClearsNilSaveVertex(&saveClearsNilDropNil{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_drop_nil')" +
				".sideEffect(properties('nick').drop())" + nameBob,
		},
		{
			name: "nil pointer with omitempty and dropnil keeps the stored value",
			save: saveClearsNilSaveVertex(&saveClearsNilOmitEmptyDropNil{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_omit_empty_drop_nil')" + nameBob,
		},
		{
			name: "pointer to zero value with dropnil is written",
			save: saveClearsNilSaveVertex(&saveClearsNilPointerOnly{
				saveClearsNilVertexBase: base, Nick: &empty,
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_pointer_only')" +
				".property(single,'nick','')",
		},
		{
			name:     "slice and dropnil names share one sorted drop",
			dbDriver: driver.Neptune,
			save: saveClearsNilSaveVertex(&saveClearsNilWithSlice{
				saveClearsNilVertexBase: base, Tags: []string{"go"},
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_with_slice')" +
				".sideEffect(properties('bio','tags','zeta').drop())" +
				".property(set,'tags','go')",
		},
		{
			name: "model without nil pointers is unchanged",
			save: saveClearsNilSaveVertex(&saveClearsNilNoPointers{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_no_pointers')" + nameBob,
		},
		{
			name: "nil serializer pointer with dropnil is dropped and not serialized",
			save: saveClearsNilSaveVertex(&saveClearsNilWithSerializer{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_with_serializer')" +
				".sideEffect(properties('attrs').drop())" + nameBob,
		},
		{
			name: "nil tracked last-modified pointer with dropnil is not dropped",
			save: saveClearsNilSaveVertex(&saveClearsNilTracked{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_tracked')" + nameBob,
		},
		{
			name: "nil edge, sub-traversal and ignored fields are not dropped",
			save: saveClearsNilSaveVertex(&saveClearsNilWithRelations{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_with_relations')" + nameBob,
		},
		{
			name: "shared tag: a written field keeps the property",
			save: saveClearsNilSaveVertex(&saveClearsNilSharedWritten{
				saveClearsNilVertexBase: base, Nick: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_shared_written')" +
				".property(single,'nick','bob')",
		},
		{
			name: "shared tag: an omitempty field keeps the property",
			save: saveClearsNilSaveVertex(&saveClearsNilSharedOmitted{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_shared_omitted')" + nameBob,
		},
		{
			name: "shared tag: two nil dropnil fields drop the property one time",
			save: saveClearsNilSaveVertex(&saveClearsNilSharedBothNil{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_shared_both_nil')" +
				".sideEffect(properties('nick').drop())" + nameBob,
		},
		{
			name: "nil slice pointer with dropnil is dropped",
			save: saveClearsNilSaveVertex(&saveClearsNilSlicePointer{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_slice_pointer')" +
				".sideEffect(properties('tags').drop())" + nameBob,
		},
		{
			name: "nil slice pointer without dropnil keeps the stored value",
			save: saveClearsNilSaveVertex(&saveClearsNilSlicePointerDefault{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_slice_pointer_default')" + nameBob,
		},
		{
			name: "nil double pointer with dropnil is dropped",
			save: saveClearsNilSaveVertex(&saveClearsNilDoublePointer{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_double_pointer')" +
				".sideEffect(properties('alias').drop())" + nameBob,
		},
		{
			name: "double pointer to a nil pointer with dropnil is dropped",
			save: saveClearsNilSaveVertex(&saveClearsNilDoublePointer{
				saveClearsNilVertexBase: base, Name: "bob", Alias: &nilString,
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_double_pointer')" +
				".sideEffect(properties('alias').drop())" + nameBob,
		},
		{
			name:    "driver setting drops a nil pointer without dropnil",
			dropNil: true,
			save: saveClearsNilSaveVertex(&saveClearsNilPlain{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_plain')" +
				".sideEffect(properties('nick').drop())" + nameBob,
		},
		{
			name:    "driver setting keeps a nil pointer with omitempty",
			dropNil: true,
			save: saveClearsNilSaveVertex(&saveClearsNilOmitEmpty{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_omit_empty')" + nameBob,
		},
		{
			name: "nil slice with dropnil is dropped and not written",
			save: saveClearsNilSaveVertex(&saveClearsNilSliceDropNil{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_slice_drop_nil')" +
				".sideEffect(properties('tags').drop())" + nameBob,
		},
		{
			name:     "nil slice with dropnil is dropped and not written in Neptune mode",
			dbDriver: driver.Neptune,
			save: saveClearsNilSaveVertex(&saveClearsNilSliceDropNil{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_slice_drop_nil')" +
				".sideEffect(properties('tags').drop())" + nameBob,
		},
		{
			// Neptune mode already drops a nil slice on main: it is a slice
			// property, and its zero elements write nothing.
			name:     "nil slice without dropnil is unchanged",
			dbDriver: driver.Neptune,
			save: saveClearsNilSaveVertex(&saveClearsNilSliceDefault{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_slice_default')" +
				".sideEffect(properties('tags').drop())" + nameBob,
		},
		{
			name:     "driver setting does not change a nil slice",
			dbDriver: driver.Neptune,
			dropNil:  true,
			save: saveClearsNilSaveVertex(&saveClearsNilSliceDefault{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_slice_default')" +
				".sideEffect(properties('tags').drop())" + nameBob,
		},
		{
			name: "nil map with dropnil is dropped and not written",
			save: saveClearsNilSaveVertex(&saveClearsNilMapDropNil{
				saveClearsNilVertexBase: base, Name: "bob",
			}),
			want: "g.V('v1').hasLabel('save_clears_nil_map_drop_nil')" +
				".sideEffect(properties('meta').drop())" + nameBob,
		},
	}
}

func saveClearsNilEdgeRows() []saveClearsNilRow {
	zeroWeight := 0.0
	base := saveClearsNilEdgeBase{ID: "e1"}
	const nameKnows = ".property('name','knows')"

	return []saveClearsNilRow{
		{
			name: "edge nil pointer without dropnil keeps the stored value",
			save: saveClearsNilSaveEdge(&saveClearsNilEdge{
				saveClearsNilEdgeBase: base, Name: "knows",
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge')" + nameKnows,
		},
		{
			name: "edge nil pointer with dropnil is dropped",
			save: saveClearsNilSaveEdge(&saveClearsNilEdgeDropNil{
				saveClearsNilEdgeBase: base, Name: "knows",
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge_drop_nil')" +
				".sideEffect(properties('weight').drop())" + nameKnows,
		},
		{
			name: "edge nil pointer with omitempty and dropnil keeps the stored value",
			save: saveClearsNilSaveEdge(&saveClearsNilEdgeOmitEmptyDropNil{
				saveClearsNilEdgeBase: base, Name: "knows",
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge_omit_empty_drop_nil')" + nameKnows,
		},
		{
			name: "edge dropnil names are sorted",
			save: saveClearsNilSaveEdge(&saveClearsNilEdgeTwoNil{
				saveClearsNilEdgeBase: base, Name: "knows",
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge_two_nil')" +
				".sideEffect(properties('alpha','zeta').drop())" + nameKnows,
		},
		{
			name: "edge pointer to zero value with dropnil is written",
			save: saveClearsNilSaveEdge(&saveClearsNilEdgePointerOnly{
				saveClearsNilEdgeBase: base, Weight: &zeroWeight,
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge_pointer_only')" +
				".property('weight',0)",
		},
		{
			name:    "edge driver setting drops a nil pointer without dropnil",
			dropNil: true,
			save: saveClearsNilSaveEdge(&saveClearsNilEdge{
				saveClearsNilEdgeBase: base, Name: "knows",
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge')" +
				".sideEffect(properties('weight').drop())" + nameKnows,
		},
		{
			name: "edge nil slice with dropnil is dropped and not written",
			save: saveClearsNilSaveEdge(&saveClearsNilEdgeSliceDropNil{
				saveClearsNilEdgeBase: base, Name: "knows",
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge_slice_drop_nil')" +
				".sideEffect(properties('tags').drop())" + nameKnows,
		},
		{
			// The gremlin-go translator prints an empty list as nothing, so
			// the string has "'tags',)". The bytecode has the empty slice:
			// TestSaveClearsNilStructToMapEmptyCollections checks the value.
			name: "edge empty non-nil slice with dropnil is written",
			save: saveClearsNilSaveEdge(&saveClearsNilEdgeSliceOnly{
				saveClearsNilEdgeBase: base, Tags: []string{},
			}),
			want: "g.E('e1').hasLabel('save_clears_nil_edge_slice_only')" +
				".property('tags',)",
		},
	}
}

func TestSaveClearsNilUpdateTraversal(t *testing.T) {
	t.Parallel()
	rows := append(saveClearsNilVertexRows(), saveClearsNilEdgeRows()...)
	for _, tt := range rows {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := driver.SaveClearsNilCaptureTraversal(tt.dbDriver, tt.dropNil, tt.save)
			if err != nil {
				t.Fatalf("capture traversal: %v", err)
			}
			if got != tt.want {
				t.Errorf("update traversal mismatch\n got: %s\nwant: %s", got, tt.want)
			}
		})
	}
}

func TestSaveClearsNilParseTag(t *testing.T) {
	t.Parallel()
	tests := []struct {
		tag  string
		want bool
	}{
		{tag: "nick", want: false},
		{tag: "nick,dropnil", want: true},
		{tag: "nick,omitempty,dropnil", want: true},
		{tag: "nick,dropnil,omitempty", want: true},
		{tag: "nick,omitempty", want: false},
		{tag: "nick,dropnils", want: false},
	}
	for _, tt := range tests {
		if got := driver.SaveClearsNilParseDropNilForTest(tt.tag); got != tt.want {
			t.Errorf("dropnil for tag %q = %v, want %v", tt.tag, got, tt.want)
		}
	}
}

// TestSaveClearsNilStructToMapUnchanged checks that structToMap still skips
// nil pointer fields: the nil fields are reported only to the update path.
func TestSaveClearsNilStructToMapUnchanged(t *testing.T) {
	t.Parallel()
	got, err := driver.StructToMapForTest(&saveClearsNilDropNil{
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

// TestSaveClearsNilStructToMapEmptyCollections checks that an empty non-nil
// slice or map with dropnil is written, and a nil one is not.
func TestSaveClearsNilStructToMapEmptyCollections(t *testing.T) {
	t.Parallel()
	empty, err := driver.StructToMapForTest(&saveClearsNilSliceDropNil{Tags: []string{}})
	if err != nil {
		t.Fatalf("structToMap: %v", err)
	}
	if tags, ok := empty["tags"].([]string); !ok || tags == nil || len(tags) != 0 {
		t.Errorf("empty non-nil slice must be written as an empty slice: %v", empty)
	}
	emptyMap, err := driver.StructToMapForTest(&saveClearsNilMapDropNil{Meta: map[string]string{}})
	if err != nil {
		t.Fatalf("structToMap: %v", err)
	}
	if meta, ok := emptyMap["meta"].(map[string]string); !ok || meta == nil {
		t.Errorf("empty non-nil map must be written: %v", emptyMap)
	}
	nilSlice, err := driver.StructToMapForTest(&saveClearsNilSliceDropNil{})
	if err != nil {
		t.Fatalf("structToMap: %v", err)
	}
	if _, ok := nilSlice["tags"]; ok {
		t.Errorf("nil slice with dropnil must not be written: %v", nilSlice)
	}
}

// The tests below need a Gremlin server, like the other integration tests.

type saveClearsNilUser struct {
	gsmtypes.Vertex

	Name     string   `gremlin:"name"`
	Nickname *string  `gremlin:"nickname,dropnil"`
	Bio      *string  `gremlin:"bio"`
	Motto    *string  `gremlin:"motto,omitempty"`
	Tags     []string `gremlin:"tags,dropnil"`
	Labels   []string `gremlin:"labels"`
}

func TestSaveClearsNilVertexIntegration(t *testing.T) {
	db := openEdgeTestDB(t)
	t.Cleanup(func() { cleanDB(t) })

	user := saveClearsNilUser{
		Name:     "bob",
		Nickname: new("bobby"),
		Bio:      new("likes graphs"),
		Motto:    new("ship it"),
		Tags:     []string{"go", "graphs"},
		Labels:   []string{"admin"},
	}
	if err := driver.Create(db, &user); err != nil {
		t.Fatal(err)
	}
	user.Nickname = nil
	user.Bio = nil
	user.Motto = nil
	user.Tags = nil
	if err := driver.Save(db, &user); err != nil {
		t.Fatal(err)
	}

	loaded, err := driver.Model[saveClearsNilUser](db).ID(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Nickname != nil {
		t.Errorf("dropnil field nickname should be cleared, got %q", *loaded.Nickname)
	}
	if loaded.Bio == nil || *loaded.Bio != "likes graphs" {
		t.Errorf("field bio without dropnil should keep its value, got %v", loaded.Bio)
	}
	if loaded.Motto == nil || *loaded.Motto != "ship it" {
		t.Errorf("omitempty field motto should keep its value, got %v", loaded.Motto)
	}
	if loaded.Tags != nil {
		t.Errorf("dropnil slice field tags should be cleared, got %v", loaded.Tags)
	}
	if len(loaded.Labels) != 1 || loaded.Labels[0] != "admin" {
		t.Errorf("slice field labels should keep its value, got %v", loaded.Labels)
	}
	if loaded.Name != "bob" {
		t.Errorf("name should be bob, got %q", loaded.Name)
	}
}

type saveClearsNilRates struct {
	gsmtypes.Edge

	Weight *float64 `gremlin:"weight,dropnil"`
	Note   *string  `gremlin:"note"`
	Tag    *string  `gremlin:"tag,omitempty"`
}

func TestSaveClearsNilEdgeIntegration(t *testing.T) {
	db := openEdgeTestDB(t)
	t.Cleanup(func() { cleanDB(t) })
	person, topic := seedEdgeEndpoints(t, db)

	rates := saveClearsNilRates{
		Weight: new(2.5),
		Note:   new("good"),
		Tag:    new("weekly"),
	}
	if err := driver.CreateEdge(db, &rates, &person, &topic); err != nil {
		t.Fatal(err)
	}
	rates.Weight = nil
	rates.Note = nil
	rates.Tag = nil
	if err := driver.SaveEdge(db, &rates, &person, &topic); err != nil {
		t.Fatal(err)
	}

	loaded, err := driver.Edge[saveClearsNilRates](db).ID(rates.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Weight != nil {
		t.Errorf("dropnil field weight should be cleared, got %v", *loaded.Weight)
	}
	if loaded.Note == nil || *loaded.Note != "good" {
		t.Errorf("field note without dropnil should keep its value, got %v", loaded.Note)
	}
	if loaded.Tag == nil || *loaded.Tag != "weekly" {
		t.Errorf("omitempty field tag should keep its value, got %v", loaded.Tag)
	}
}
