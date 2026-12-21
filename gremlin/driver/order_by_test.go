package driver_test

import (
	"slices"
	"testing"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/comparator"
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

// orderOptionalKinds has one field of each kind that Save does not always
// write. TestOrderByTranslation uses it.
type orderOptionalKinds struct {
	gsmtypes.Vertex

	Name  string         `gremlin:"name"`
	Nick  *string        `gremlin:"nick"`
	Score int            `gremlin:"score,omitempty"`
	Tags  []string       `gremlin:"tags"`
	Attrs map[string]int `gremlin:"attrs"`
}

func (orderOptionalKinds) Label() string { return "order_kinds" }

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

// orderKeepItem has fields that an element can lack: a nil any value is not
// stored, status is a field that the model got after the element was
// written, and last_modified is not written, because tracking is off.
type orderKeepItem struct {
	gsmtypes.Vertex

	Name   string `gremlin:"name"`
	Val    any    `gremlin:"val"`
	Status string `gremlin:"status"`
	Links  int    `gremlinSubTraversal:"links"`
}

func (orderKeepItem) Label() string { return "order_keep" }

func (orderKeepItem) LastModifiedProperty() string { return "" }

// seedOrderKeep writes three vertices with a raw traversal, as an older
// model without status wrote them. The vertex b has no val. The number of
// order_keep_link edges out of a, b and c is 1, 2 and 0.
func seedOrderKeep(t *testing.T, db *driver.GremlinDriver) {
	t.Helper()
	t.Cleanup(func() { cleanDB(t) })
	err := <-db.G().
		AddV("order_keep").Property("name", "a").Property("val", 1).As("a").
		AddV("order_keep").Property("name", "b").As("b").
		AddV("order_keep").Property("name", "c").Property("val", 3).As("c").
		AddE("order_keep_link").From("a").To("c").
		AddE("order_keep_link").From("b").To("a").
		AddE("order_keep_link").From("b").To("c").
		Iterate()
	if err != nil {
		t.Fatal(err)
	}
}

// TestOrderByKeepsElementsWithoutProperty checks that no terminal method
// loses an element that does not have the order property, also when the
// struct field looks like one that Save always writes.
func TestOrderByKeepsElementsWithoutProperty(t *testing.T) {
	db := openTestDB(t)

	for _, field := range []string{"val", "status", "last_modified"} {
		t.Run(field, func(t *testing.T) {
			seedOrderKeep(t, db)
			query := func() *driver.Query[orderKeepItem] {
				return driver.Model[orderKeepItem](db).OrderBy(field, driver.Asc)
			}
			results, err := query().Find()
			if err != nil {
				t.Fatalf("Find() error = %v", err)
			}
			if len(results) != 3 {
				t.Errorf("Find() gave %d elements, want 3", len(results))
			}
			if field == "val" && len(results) > 0 && results[0].Name != "b" {
				t.Errorf("Find() first name = %s, want b (it has no val)", results[0].Name)
			}
			count, err := query().Count()
			if err != nil {
				t.Fatalf("Count() error = %v", err)
			}
			if count != 3 {
				t.Errorf("Count() = %d, want 3", count)
			}
			if err = query().Delete(); err != nil {
				t.Fatalf("Delete() error = %v", err)
			}
			left, err := driver.Model[orderKeepItem](db).Count()
			if err != nil {
				t.Fatalf("Count() after Delete() error = %v", err)
			}
			if left != 0 {
				t.Errorf("Delete() left %d elements, want 0", left)
			}
		})
	}
}

// TestOrderBySubTraversal checks that OrderBy on an AddSubTraversal alias
// orders by the computed value, for reads and for writes.
func TestOrderBySubTraversal(t *testing.T) {
	db := openTestDB(t)
	linkCount := func() *gremlingo.GraphTraversal {
		return gremlingo.T__.OutE("order_keep_link").Count()
	}
	// The first linked name: a gives c, b gives a, and c gives no value.
	linkedName := func() *gremlingo.GraphTraversal {
		return gremlingo.T__.Out("order_keep_link").Values("name").
			Order().By(gremlingo.Order.Asc).Limit(1)
	}
	tests := []struct {
		name  string
		alias string
		sub   func() *gremlingo.GraphTraversal
		order driver.GremlinOrder
		want  []string
	}{
		{"number, ascending", "links", linkCount, driver.Asc, []string{"c", "a", "b"}},
		{"number, descending", "links", linkCount, driver.Desc, []string{"b", "a", "c"}},
		{"no value is first", "linked", linkedName, driver.Asc, []string{"c", "b", "a"}},
		{"no value is last", "linked", linkedName, driver.Desc, []string{"a", "b", "c"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			seedOrderKeep(t, db)
			query := func() *driver.Query[orderKeepItem] {
				return driver.Model[orderKeepItem](db).
					AddSubTraversal(test.alias, test.sub()).
					OrderBy(test.alias, test.order)
			}
			results, err := query().Find()
			if err != nil {
				t.Fatalf("Find() error = %v", err)
			}
			names := make([]string, 0, len(results))
			for _, result := range results {
				names = append(names, result.Name)
			}
			if !slices.Equal(names, test.want) {
				t.Errorf("Find() names = %v, want %v", names, test.want)
			}
			first, err := query().Take()
			if err != nil {
				t.Fatalf("Take() error = %v", err)
			}
			if first.Name != test.want[0] {
				t.Errorf("Take() name = %s, want %s", first.Name, test.want[0])
			}
			if err = query().Limit(1).Delete(); err != nil {
				t.Fatalf("Delete() error = %v", err)
			}
			deleted, err := driver.Model[orderKeepItem](db).
				Where("name", comparator.EQ, test.want[0]).Count()
			if err != nil {
				t.Fatalf("Count() error = %v", err)
			}
			left, err := driver.Model[orderKeepItem](db).Count()
			if err != nil {
				t.Fatalf("Count() error = %v", err)
			}
			if deleted != 0 || left != 2 {
				t.Errorf("Limit(1).Delete() left %d elements, %d of them %s; want 2 and 0",
					left, deleted, test.want[0])
			}
		})
	}
}

// TestOrderByTranslation checks the exact order step, without a server.
// Every property has the step with two keys, which keeps every element.
func TestOrderByTranslation(t *testing.T) {
	const start = "g.V().hasLabel('order_kinds').order()"
	twoKeys := func(field, direction string) string {
		return ".by(choose(has('" + field + "'),constant(1),constant(0))," + direction + ")" +
			".by(coalesce(values('" + field + "'),constant(0))," + direction + ")"
	}
	tests := []struct {
		name  string
		field string
		order driver.GremlinOrder
		want  string
	}{
		{"field that is always written, ascending", "name", driver.Asc, twoKeys("name", "asc")},
		{"field that is always written, descending", "name", driver.Desc, twoKeys("name", "desc")},
		{
			"last_modified of the embedded Vertex",
			"last_modified",
			driver.Desc,
			twoKeys("last_modified", "desc"),
		},
		{"id, ascending", "id", driver.Asc, ".by(id,asc)"},
		{"id, descending", "id", driver.Desc, ".by(id,desc)"},
		{"pointer field, ascending", "nick", driver.Asc, twoKeys("nick", "asc")},
		{"pointer field, descending", "nick", driver.Desc, twoKeys("nick", "desc")},
		{"omitempty field", "score", driver.Asc, twoKeys("score", "asc")},
		{"slice field", "tags", driver.Asc, twoKeys("tags", "asc")},
		{"map field", "attrs", driver.Asc, twoKeys("attrs", "asc")},
		{"property that is not in the struct", "other", driver.Asc, twoKeys("other", "asc")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db := driver.NewOfflineDriverWhereValidationForTest(&whereValidationLogger{})
			query := driver.Model[orderOptionalKinds](db).OrderBy(test.field, test.order)
			got, err := driver.TranslateWhereValidationForTest(query.BuildQuery())
			if err != nil {
				t.Fatalf("translate: %v", err)
			}
			if want := start + test.want; got != want {
				t.Errorf("traversal = %s, want %s", got, want)
			}
		})
	}

	t.Run("Offset and Limit come after the order step", func(t *testing.T) {
		db := driver.NewOfflineDriverWhereValidationForTest(&whereValidationLogger{})
		query := driver.Model[orderOptionalKinds](db).OrderBy("name", driver.Asc).Offset(2).Limit(5)
		got, err := driver.TranslateWhereValidationForTest(query.BuildQuery())
		if err != nil {
			t.Fatalf("translate: %v", err)
		}
		if want := start + twoKeys("name", "asc") + ".skip(2).limit(5)"; got != want {
			t.Errorf("traversal = %s, want %s", got, want)
		}
	})
}
