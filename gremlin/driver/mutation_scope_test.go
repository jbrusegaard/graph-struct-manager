package driver_test

import (
	"maps"
	"testing"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/comparator"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

// The types below are for TestMutationScopeVertices and
// TestMutationScopeEdges. The "other" types have the same properties and a
// different label. A query for one label must never change them.

type scopeItem struct {
	gsmtypes.Vertex

	Name  string `gremlin:"name"`
	Group string `gremlin:"group"`
	Sort  int    `gremlin:"sort"`
	Note  string `gremlin:"note"`
}

func (scopeItem) Label() string { return "scope_item" }

type scopeOtherItem struct {
	gsmtypes.Vertex

	Name  string `gremlin:"name"`
	Group string `gremlin:"group"`
	Sort  int    `gremlin:"sort"`
	Note  string `gremlin:"note"`
}

func (scopeOtherItem) Label() string { return "scope_other_item" }

type scopeLink struct {
	gsmtypes.Edge

	Name string `gremlin:"name"`
	Sort int    `gremlin:"sort"`
	Note string `gremlin:"note"`
}

func (scopeLink) Label() string { return "scope_link" }

type scopeOtherLink struct {
	gsmtypes.Edge

	Name string `gremlin:"name"`
	Sort int    `gremlin:"sort"`
	Note string `gremlin:"note"`
}

func (scopeOtherLink) Label() string { return "scope_other_link" }

const (
	scopeNoteStart   = "keep"
	scopeNoteUpdated = "changed"
)

// scopeOp is one method that changes all elements that a query selects.
type scopeOp[T any] struct {
	name string
	run  func(q *driver.Query[T]) error
	// deletes is true if the method removes the selected elements.
	deletes bool
	// note is the value of the note property of a selected element after
	// the method. It applies only if deletes is false.
	note string
}

func scopeOps[T any]() []scopeOp[T] {
	return []scopeOp[T]{
		{
			name:    "Delete",
			run:     func(q *driver.Query[T]) error { return q.Delete() },
			deletes: true,
		},
		{
			name: "Updates",
			run: func(q *driver.Query[T]) error {
				return q.Updates(map[string]any{"note": scopeNoteUpdated})
			},
			note: scopeNoteUpdated,
		},
		{
			name: "RemoveProperties",
			run:  func(q *driver.Query[T]) error { return q.RemoveProperties("note") },
			note: "",
		},
	}
}

// scopeWantNotes returns the expected note of each element after op, when
// the query selected the elements in selected. A deleted element is absent.
func scopeWantNotes[T any](all, selected []string, op scopeOp[T]) map[string]string {
	want := map[string]string{}
	for _, name := range all {
		want[name] = scopeNoteStart
	}
	for _, name := range selected {
		if op.deletes {
			delete(want, name)
		} else {
			want[name] = op.note
		}
	}
	return want
}

// scopeNotes loads all elements of type T and returns the note of each one
// by name.
func scopeNotes[T any](
	t *testing.T,
	db *driver.GremlinDriver,
	nameAndNote func(T) (string, string),
) map[string]string {
	t.Helper()
	results, err := driver.Model[T](db).Find()
	if err != nil {
		t.Fatalf("Find() error = %v", err)
	}
	notes := map[string]string{}
	for _, result := range results {
		name, note := nameAndNote(result)
		notes[name] = note
	}
	return notes
}

func scopeCheck(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("%s after the call: name -> note = %v, want %v", what, got, want)
	}
}

// TestMutationScopeVertices checks that Delete, Updates and RemoveProperties
// change exactly the vertices that the query selects. Each row gives the
// names of the selected vertices. All other vertices, and a vertex of
// another label with the same properties, must stay as they were.
func TestMutationScopeVertices(t *testing.T) {
	db := openTestDB(t)
	all := []string{"a1", "a2", "a3", "a4"}

	type fixture struct {
		ids     map[string]any
		otherID any
	}
	seed := func(t *testing.T) fixture {
		t.Helper()
		f := fixture{ids: map[string]any{}}
		for _, item := range []scopeItem{
			{Name: "a1", Group: "x", Sort: 1, Note: scopeNoteStart},
			{Name: "a2", Group: "x", Sort: 2, Note: scopeNoteStart},
			{Name: "a3", Group: "y", Sort: 3, Note: scopeNoteStart},
			{Name: "a4", Group: "y", Sort: 4, Note: scopeNoteStart},
		} {
			if err := driver.Create(db, &item); err != nil {
				t.Fatal(err)
			}
			f.ids[item.Name] = item.ID
		}
		other := scopeOtherItem{Name: "other", Group: "x", Sort: 1, Note: scopeNoteStart}
		if err := driver.Create(db, &other); err != nil {
			t.Fatal(err)
		}
		f.otherID = other.ID
		return f
	}

	type query = *driver.Query[scopeItem]
	tests := []struct {
		name  string
		build func(q query, f fixture) query
		want  []string
	}{
		{
			name:  "no condition selects all vertices of the label",
			build: func(q query, _ fixture) query { return q },
			want:  []string{"a1", "a2", "a3", "a4"},
		},
		{
			name: "Where",
			build: func(q query, _ fixture) query {
				return q.Where("group", comparator.EQ, "x")
			},
			want: []string{"a1", "a2"},
		},
		{
			name: "two Where conditions",
			build: func(q query, _ fixture) query {
				return q.Where("group", comparator.EQ, "x").Where("sort", comparator.GT, 1)
			},
			want: []string{"a2"},
		},
		{
			name: "Where that matches nothing",
			build: func(q query, _ fixture) query {
				return q.Where("group", comparator.EQ, "z")
			},
			want: nil,
		},
		{
			name: "WhereTraversal",
			build: func(q query, _ fixture) query {
				return q.WhereTraversal(gremlingo.T__.Has("sort", gremlingo.P.Gte(3)))
			},
			want: []string{"a3", "a4"},
		},
		{
			name:  "IDs",
			build: func(q query, f fixture) query { return q.IDs(f.ids["a2"], f.ids["a3"]) },
			want:  []string{"a2", "a3"},
		},
		{
			name: "IDs and Where",
			build: func(q query, f fixture) query {
				return q.IDs(f.ids["a2"], f.ids["a3"]).Where("group", comparator.EQ, "y")
			},
			want: []string{"a3"},
		},
		{
			name:  "IDs with the ID of a vertex of another label",
			build: func(q query, f fixture) query { return q.IDs(f.otherID) },
			want:  nil,
		},
		{
			name: "PreQuery keeps the label of the model",
			build: func(q query, _ fixture) query {
				return q.PreQuery(db.G().V().Has("group", "x"))
			},
			want: []string{"a1", "a2"},
		},
		{
			name: "OrderBy ascending and Limit",
			build: func(q query, _ fixture) query {
				return q.OrderBy("sort", driver.Asc).Limit(1)
			},
			want: []string{"a1"},
		},
		{
			name: "OrderBy descending and Limit",
			build: func(q query, _ fixture) query {
				return q.OrderBy("sort", driver.Desc).Limit(1)
			},
			want: []string{"a4"},
		},
		{
			name: "OrderBy, Offset and Limit",
			build: func(q query, _ fixture) query {
				return q.OrderBy("sort", driver.Asc).Offset(1).Limit(2)
			},
			want: []string{"a2", "a3"},
		},
		{
			name: "OrderBy and Offset",
			build: func(q query, _ fixture) query {
				return q.OrderBy("sort", driver.Asc).Offset(3)
			},
			want: []string{"a4"},
		},
		{
			name: "OrderBy and Range",
			build: func(q query, _ fixture) query {
				return q.OrderBy("sort", driver.Asc).Range(1, 3)
			},
			want: []string{"a2", "a3"},
		},
		{
			name: "Where, OrderBy and Limit",
			build: func(q query, _ fixture) query {
				return q.Where("group", comparator.EQ, "y").OrderBy("sort", driver.Desc).Limit(1)
			},
			want: []string{"a4"},
		},
		{
			name:  "Dedup",
			build: func(q query, _ fixture) query { return q.Dedup() },
			want:  []string{"a1", "a2", "a3", "a4"},
		},
	}
	for _, test := range tests {
		for _, op := range scopeOps[scopeItem]() {
			t.Run(test.name+"/"+op.name, func(t *testing.T) {
				t.Cleanup(func() { cleanDB(t) })
				f := seed(t)

				if err := op.run(test.build(driver.Model[scopeItem](db), f)); err != nil {
					t.Fatalf("%s() error = %v", op.name, err)
				}

				got := scopeNotes(
					t,
					db,
					func(v scopeItem) (string, string) { return v.Name, v.Note },
				)
				scopeCheck(t, "vertices", got, scopeWantNotes(all, test.want, op))
				other := scopeNotes(
					t, db, func(v scopeOtherItem) (string, string) { return v.Name, v.Note },
				)
				scopeCheck(
					t, "vertex of another label", other, map[string]string{"other": scopeNoteStart},
				)
			})
		}
	}
}

// TestMutationScopeEdges checks that Delete, Updates and RemoveProperties
// change exactly the edges that the query selects. All other edges, an edge
// of another label between the same vertices, and all vertices must stay as
// they were.
//
// The edges are: l1 h1->t1, l2 h1->t2, l3 h2->t1, l4 h2->t2.
func TestMutationScopeEdges(t *testing.T) {
	db := openTestDB(t)
	all := []string{"l1", "l2", "l3", "l4"}

	type fixture struct {
		vertices map[string]*scopeItem
		ids      map[string]any
		otherID  any
	}
	seed := func(t *testing.T) fixture {
		t.Helper()
		f := fixture{vertices: map[string]*scopeItem{}, ids: map[string]any{}}
		for _, name := range []string{"h1", "h2", "t1", "t2"} {
			vertex := &scopeItem{Name: name, Note: scopeNoteStart}
			if err := driver.Create(db, vertex); err != nil {
				t.Fatal(err)
			}
			f.vertices[name] = vertex
		}
		for _, edge := range []struct {
			name, from, to string
			sort           int
		}{
			{"l1", "h1", "t1", 1},
			{"l2", "h1", "t2", 2},
			{"l3", "h2", "t1", 3},
			{"l4", "h2", "t2", 4},
		} {
			link := scopeLink{Name: edge.name, Sort: edge.sort, Note: scopeNoteStart}
			if err := driver.CreateEdge(
				db, &link, f.vertices[edge.from], f.vertices[edge.to],
			); err != nil {
				t.Fatal(err)
			}
			f.ids[edge.name] = link.ID
		}
		other := scopeOtherLink{Name: "other", Sort: 1, Note: scopeNoteStart}
		if err := driver.CreateEdge(db, &other, f.vertices["h1"], f.vertices["t1"]); err != nil {
			t.Fatal(err)
		}
		f.otherID = other.ID
		return f
	}

	type query = *driver.Query[scopeLink]
	tests := []struct {
		name  string
		build func(q query, f fixture) query
		want  []string
	}{
		{
			name:  "no condition selects all edges of the label",
			build: func(q query, _ fixture) query { return q },
			want:  []string{"l1", "l2", "l3", "l4"},
		},
		{
			name:  "From",
			build: func(q query, f fixture) query { return q.From(f.vertices["h1"]) },
			want:  []string{"l1", "l2"},
		},
		{
			name:  "To",
			build: func(q query, f fixture) query { return q.To(f.vertices["t1"]) },
			want:  []string{"l1", "l3"},
		},
		{
			name: "From and To",
			build: func(q query, f fixture) query {
				return q.From(f.vertices["h1"]).To(f.vertices["t1"])
			},
			want: []string{"l1"},
		},
		{
			name: "From with a vertex that has no such edge",
			build: func(q query, f fixture) query {
				return q.From(f.vertices["t1"])
			},
			want: nil,
		},
		{
			name: "From and Where",
			build: func(q query, f fixture) query {
				return q.From(f.vertices["h2"]).Where("sort", comparator.GT, 3)
			},
			want: []string{"l4"},
		},
		{
			name: "From and IDs with an edge of another vertex",
			build: func(q query, f fixture) query {
				return q.From(f.vertices["h1"]).IDs(f.ids["l3"])
			},
			want: nil,
		},
		{
			name: "Where",
			build: func(q query, _ fixture) query {
				return q.Where("sort", comparator.LTE, 2)
			},
			want: []string{"l1", "l2"},
		},
		{
			name:  "IDs",
			build: func(q query, f fixture) query { return q.IDs(f.ids["l2"], f.ids["l3"]) },
			want:  []string{"l2", "l3"},
		},
		{
			name:  "IDs with the ID of an edge of another label",
			build: func(q query, f fixture) query { return q.IDs(f.otherID) },
			want:  nil,
		},
		{
			name: "OrderBy descending and Limit",
			build: func(q query, _ fixture) query {
				return q.OrderBy("sort", driver.Desc).Limit(1)
			},
			want: []string{"l4"},
		},
		{
			name: "To, OrderBy and Limit",
			build: func(q query, f fixture) query {
				return q.To(f.vertices["t2"]).OrderBy("sort", driver.Asc).Limit(1)
			},
			want: []string{"l2"},
		},
	}
	for _, test := range tests {
		for _, op := range scopeOps[scopeLink]() {
			t.Run(test.name+"/"+op.name, func(t *testing.T) {
				t.Cleanup(func() { cleanDB(t) })
				f := seed(t)

				if err := op.run(test.build(driver.Edge[scopeLink](db), f)); err != nil {
					t.Fatalf("%s() error = %v", op.name, err)
				}

				got := scopeNotes(
					t,
					db,
					func(e scopeLink) (string, string) { return e.Name, e.Note },
				)
				scopeCheck(t, "edges", got, scopeWantNotes(all, test.want, op))
				other := scopeNotes(
					t, db, func(e scopeOtherLink) (string, string) { return e.Name, e.Note },
				)
				scopeCheck(
					t, "edge of another label", other, map[string]string{"other": scopeNoteStart},
				)
				vertices := scopeNotes(
					t, db, func(v scopeItem) (string, string) { return v.Name, v.Note },
				)
				scopeCheck(t, "vertices", vertices, map[string]string{
					"h1": scopeNoteStart, "h2": scopeNoteStart,
					"t1": scopeNoteStart, "t2": scopeNoteStart,
				})
			})
		}
	}
}
