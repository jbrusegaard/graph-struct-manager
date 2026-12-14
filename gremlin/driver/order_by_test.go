package driver_test

import (
	"slices"
	"testing"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

// orderItem has the optional property rank. The vertices a3 and a4 of the
// tests do not have it.
type orderItem struct {
	gsmtypes.Vertex

	Name string `gremlin:"name"`
	Sort int    `gremlin:"sort"`
	Rank *int   `gremlin:"rank,omitempty"`
	Note string `gremlin:"note"`
}

func (orderItem) Label() string { return "order_item" }

type orderLink struct {
	gsmtypes.Edge

	Name string `gremlin:"name"`
	Sort int    `gremlin:"sort"`
	Rank *int   `gremlin:"rank,omitempty"`
	Note string `gremlin:"note"`
}

func (orderLink) Label() string { return "order_link" }

// orderRows are the elements of the tests, as name, sort and rank. A rank
// of 0 means that the element does not have the property.
var orderRows = []struct {
	name string
	sort int
	rank int
}{
	{"a1", 1, 20},
	{"a2", 2, 10},
	{"a3", 3, 0},
	{"a4", 4, 0},
}

func orderRank(rank int) *int {
	if rank == 0 {
		return nil
	}
	return &rank
}

func seedOrderItems(t *testing.T, db *driver.GremlinDriver) {
	t.Helper()
	for _, row := range orderRows {
		item := orderItem{Name: row.name, Sort: row.sort, Rank: orderRank(row.rank), Note: "keep"}
		if err := driver.Create(db, &item); err != nil {
			t.Fatal(err)
		}
	}
}

func seedOrderLinks(t *testing.T, db *driver.GremlinDriver) {
	t.Helper()
	hub := orderItem{Name: "hub"}
	if err := driver.Create(db, &hub); err != nil {
		t.Fatal(err)
	}
	for _, row := range orderRows {
		target := orderItem{Name: "target-" + row.name}
		if err := driver.Create(db, &target); err != nil {
			t.Fatal(err)
		}
		link := orderLink{Name: row.name, Sort: row.sort, Rank: orderRank(row.rank), Note: "keep"}
		if err := driver.CreateEdge(db, &link, &hub, &target); err != nil {
			t.Fatal(err)
		}
	}
}

// orderCase is one OrderBy query and the names that each terminal method
// must give or change, in order.
type orderCase[T any] struct {
	name  string
	build func(q *driver.Query[T]) *driver.Query[T]
	// want is the result of Find, in order. unordered is the number of
	// names at the start (first) or the end (last) of want whose order is
	// not defined, because those elements do not have the property.
	want           []string
	unorderedFirst int
	unorderedLast  int
}

func orderCases[T any]() []orderCase[T] {
	type q = *driver.Query[T]
	return []orderCase[T]{
		{
			name:  "ascending",
			build: func(q q) q { return q.OrderBy("sort", driver.Asc) },
			want:  []string{"a1", "a2", "a3", "a4"},
		},
		{
			name:  "descending",
			build: func(q q) q { return q.OrderBy("sort", driver.Desc) },
			want:  []string{"a4", "a3", "a2", "a1"},
		},
		{
			name:  "descending with Limit",
			build: func(q q) q { return q.OrderBy("sort", driver.Desc).Limit(2) },
			want:  []string{"a4", "a3"},
		},
		// Before the fix, Find ordered the selected fields, not the
		// elements. The order field was not there, so the order was wrong.
		{
			name:  "Select without the order field",
			build: func(q q) q { return q.Select("name").OrderBy("sort", driver.Desc) },
			want:  []string{"a4", "a3", "a2", "a1"},
		},
		{
			name: "Select without the order field, with Offset and Limit",
			build: func(q q) q {
				return q.Select("name").OrderBy("sort", driver.Desc).Offset(1).Limit(2)
			},
			want: []string{"a3", "a2"},
		},
		// Before the fix, Count, Delete, Updates and RemoveProperties did
		// not see the elements that do not have the order property.
		{
			name:           "optional property, ascending: elements without it are first",
			build:          func(q q) q { return q.OrderBy("rank", driver.Asc) },
			want:           []string{"a3", "a4", "a2", "a1"},
			unorderedFirst: 2,
		},
		{
			name:          "optional property, descending: elements without it are last",
			build:         func(q q) q { return q.OrderBy("rank", driver.Desc) },
			want:          []string{"a1", "a2", "a3", "a4"},
			unorderedLast: 2,
		},
		{
			name:  "optional property, descending with Limit",
			build: func(q q) q { return q.OrderBy("rank", driver.Desc).Limit(1) },
			want:  []string{"a1"},
		},
		{
			name:  "optional property, ascending with Offset",
			build: func(q q) q { return q.OrderBy("rank", driver.Asc).Offset(2) },
			want:  []string{"a2", "a1"},
		},
	}
}

// orderNormalize sorts the parts of names whose order is not defined.
func orderNormalize(names []string, unorderedFirst, unorderedLast int) []string {
	names = slices.Clone(names)
	if unorderedFirst <= len(names) {
		slices.Sort(names[:unorderedFirst])
	}
	if unorderedLast <= len(names) {
		slices.Sort(names[len(names)-unorderedLast:])
	}
	return names
}

// orderCheck runs one case with Find, Take, Count, Updates, RemoveProperties
// and Delete. All of them must select the same elements.
func orderCheck[T any](
	t *testing.T,
	db *driver.GremlinDriver,
	seed func(t *testing.T, db *driver.GremlinDriver),
	newQuery func() *driver.Query[T],
	nameAndNote func(T) (string, string),
	test orderCase[T],
) {
	t.Helper()
	query := func() *driver.Query[T] { return test.build(newQuery()) }
	// notes returns name -> note of all elements of the label.
	notes := func(t *testing.T) map[string]string {
		t.Helper()
		results, err := newQuery().Find()
		if err != nil {
			t.Fatalf("Find() of all elements: error = %v", err)
		}
		got := map[string]string{}
		for _, result := range results {
			name, note := nameAndNote(result)
			got[name] = note
		}
		return got
	}
	// wantNotes returns the notes after a write: note for the selected
	// elements ("" with deleted for an element that is gone).
	wantNotes := func(note string, deleted bool) map[string]string {
		want := map[string]string{}
		for _, row := range orderRows {
			want[row.name] = "keep"
		}
		for _, name := range test.want {
			if deleted {
				delete(want, name)
			} else {
				want[name] = note
			}
		}
		return want
	}
	checkNotes := func(t *testing.T, want map[string]string) {
		t.Helper()
		got := notes(t)
		if len(got) != len(want) {
			t.Errorf("name -> note = %v, want %v", got, want)
			return
		}
		for name, note := range want {
			if stored, ok := got[name]; !ok || stored != note {
				t.Errorf("name -> note = %v, want %v", got, want)
				return
			}
		}
	}

	t.Run("Find", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
		seed(t, db)
		results, err := query().Find()
		if err != nil {
			t.Fatalf("Find() error = %v", err)
		}
		names := make([]string, 0, len(results))
		for _, result := range results {
			name, _ := nameAndNote(result)
			names = append(names, name)
		}
		got := orderNormalize(names, test.unorderedFirst, test.unorderedLast)
		if !slices.Equal(got, test.want) {
			t.Errorf("Find() names = %v, want %v", names, test.want)
		}
	})
	if test.unorderedFirst == 0 {
		t.Run("Take", func(t *testing.T) {
			t.Cleanup(func() { cleanDB(t) })
			seed(t, db)
			result, err := query().Take()
			if err != nil {
				t.Fatalf("Take() error = %v", err)
			}
			if name, _ := nameAndNote(result); name != test.want[0] {
				t.Errorf("Take() name = %s, want %s", name, test.want[0])
			}
		})
	}
	t.Run("Count", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
		seed(t, db)
		count, err := query().Count()
		if err != nil {
			t.Fatalf("Count() error = %v", err)
		}
		if count != len(test.want) {
			t.Errorf("Count() = %d, want %d", count, len(test.want))
		}
	})
	t.Run("Updates", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
		seed(t, db)
		if err := query().Updates(map[string]any{"note": "changed"}); err != nil {
			t.Fatalf("Updates() error = %v", err)
		}
		checkNotes(t, wantNotes("changed", false))
	})
	t.Run("RemoveProperties", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
		seed(t, db)
		if err := query().RemoveProperties("note"); err != nil {
			t.Fatalf("RemoveProperties() error = %v", err)
		}
		checkNotes(t, wantNotes("", false))
	})
	t.Run("Delete", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
		seed(t, db)
		if err := query().Delete(); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		checkNotes(t, wantNotes("", true))
	})
}

// TestOrderBy checks that OrderBy gives the same elements, in the same
// order, to Find, Take, Count, Updates, RemoveProperties and Delete.
func TestOrderBy(t *testing.T) {
	db := openTestDB(t)

	for _, test := range orderCases[orderItem]() {
		t.Run("vertices/"+test.name, func(t *testing.T) {
			orderCheck(
				t, db, seedOrderItems,
				func() *driver.Query[orderItem] { return driver.Model[orderItem](db) },
				func(v orderItem) (string, string) { return v.Name, v.Note },
				test,
			)
		})
	}
	for _, test := range orderCases[orderLink]() {
		t.Run("edges/"+test.name, func(t *testing.T) {
			orderCheck(
				t, db, seedOrderLinks,
				func() *driver.Query[orderLink] { return driver.Edge[orderLink](db) },
				func(e orderLink) (string, string) { return e.Name, e.Note },
				test,
			)
		})
	}
}

// TestOrderByID checks that OrderBy("id", ...) orders by the element ID.
// The README uses it for pages. The expected order comes from the server:
// the test server makes UUID IDs, and their order is not the order of
// their text.
func TestOrderByID(t *testing.T) {
	db := openTestDB(t)

	t.Run("vertices", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
		seedOrderItems(t, db)
		want, err := db.G().V().HasLabel("order_item").
			Order().By(gremlingo.T.Id, gremlingo.Order.Asc).Values("name").ToList()
		if err != nil {
			t.Fatal(err)
		}
		orderByIDCheck(
			t, want,
			func() *driver.Query[orderItem] { return driver.Model[orderItem](db) },
			func(v orderItem) string { return v.Name },
		)
	})
	t.Run("edges", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
		seedOrderLinks(t, db)
		want, err := db.G().E().HasLabel("order_link").
			Order().By(gremlingo.T.Id, gremlingo.Order.Asc).Values("name").ToList()
		if err != nil {
			t.Fatal(err)
		}
		orderByIDCheck(
			t, want,
			func() *driver.Query[orderLink] { return driver.Edge[orderLink](db) },
			func(e orderLink) string { return e.Name },
		)
	})
}

func orderByIDCheck[T any](
	t *testing.T,
	serverOrder []*gremlingo.Result,
	newQuery func() *driver.Query[T],
	name func(T) string,
) {
	t.Helper()
	asc := make([]string, 0, len(serverOrder))
	for _, result := range serverOrder {
		asc = append(asc, result.GetString())
	}
	desc := slices.Clone(asc)
	slices.Reverse(desc)
	names := func(query *driver.Query[T]) []string {
		t.Helper()
		results, err := query.Find()
		if err != nil {
			t.Fatalf("Find() error = %v", err)
		}
		got := make([]string, 0, len(results))
		for _, result := range results {
			got = append(got, name(result))
		}
		return got
	}

	if got := names(newQuery().OrderBy("id", driver.Asc)); !slices.Equal(got, asc) {
		t.Errorf("OrderBy(id, Asc) names = %v, want %v", got, asc)
	}
	if got := names(newQuery().OrderBy("id", driver.Desc)); !slices.Equal(got, desc) {
		t.Errorf("OrderBy(id, Desc) names = %v, want %v", got, desc)
	}
	// The pages of the README example: each element is on exactly one page.
	paged := make([]string, 0, len(asc))
	for page := range 2 {
		paged = append(
			paged,
			names(newQuery().OrderBy("id", driver.Asc).Offset(page*2).Limit(2))...)
	}
	if !slices.Equal(paged, asc) {
		t.Errorf("two pages of two with OrderBy(id, Asc) = %v, want %v", paged, asc)
	}
	count, err := newQuery().OrderBy("id", driver.Asc).Count()
	if err != nil {
		t.Fatalf("Count() error = %v", err)
	}
	if count != len(asc) {
		t.Errorf("Count() with OrderBy(id, Asc) = %d, want %d", count, len(asc))
	}
}

// TestOrderByTranslation checks the exact order step, without a server.
func TestOrderByTranslation(t *testing.T) {
	tests := []struct {
		name  string
		build func(q *driver.Query[orderItem]) *driver.Query[orderItem]
		want  string
	}{
		{
			name: "property, ascending",
			build: func(q *driver.Query[orderItem]) *driver.Query[orderItem] {
				return q.OrderBy("rank", driver.Asc)
			},
			want: "g.V().hasLabel('order_item').order().by(choose(has('rank'),constant(1),constant(0)),asc).by(coalesce(values('rank'),constant(0)),asc)",
		},
		{
			name: "property, descending, with Offset and Limit",
			build: func(q *driver.Query[orderItem]) *driver.Query[orderItem] {
				return q.OrderBy("rank", driver.Desc).Offset(2).Limit(5)
			},
			want: "g.V().hasLabel('order_item').order().by(choose(has('rank'),constant(1),constant(0)),desc).by(coalesce(values('rank'),constant(0)),desc).skip(2).limit(5)",
		},
		{
			name: "id, ascending",
			build: func(q *driver.Query[orderItem]) *driver.Query[orderItem] {
				return q.OrderBy("id", driver.Asc)
			},
			want: "g.V().hasLabel('order_item').order().by(id,asc)",
		},
		{
			name: "id, descending",
			build: func(q *driver.Query[orderItem]) *driver.Query[orderItem] {
				return q.OrderBy("id", driver.Desc)
			},
			want: "g.V().hasLabel('order_item').order().by(id,desc)",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db := driver.NewOfflineDriverWhereValidationForTest(&whereValidationLogger{})
			got, err := driver.TranslateWhereValidationForTest(
				test.build(driver.Model[orderItem](db)).BuildQuery(),
			)
			if err != nil {
				t.Fatalf("translate: %v", err)
			}
			if got != test.want {
				t.Errorf("traversal = %s, want %s", got, test.want)
			}
		})
	}
}
