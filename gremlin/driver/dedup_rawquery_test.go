package driver_test

import (
	"slices"
	"testing"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

// scopeItemWithLinks is a scope_item vertex with the number of its outgoing
// edges, which a subtraversal gives.
type scopeItemWithLinks struct {
	gsmtypes.Vertex

	Name  string `gremlin:"name"`
	Links int    `gremlinSubTraversal:"links"`
}

func (scopeItemWithLinks) Label() string { return "scope_item" }

// seedScopeStar creates the vertices h1, h2 (group "x") and t1, t2 (group
// "y"), a vertex of another label named h1, and the edges h1->t1, h1->t2
// and h2->t1.
func seedScopeStar(t *testing.T, db *driver.GremlinDriver) {
	t.Helper()
	vertices := map[string]*scopeItem{}
	for _, item := range []scopeItem{
		{Name: "h1", Group: "x"},
		{Name: "h2", Group: "x"},
		{Name: "t1", Group: "y"},
		{Name: "t2", Group: "y"},
	} {
		if err := driver.Create(db, &item); err != nil {
			t.Fatal(err)
		}
		vertices[item.Name] = &item
	}
	if err := driver.Create(db, &scopeOtherItem{Name: "h1", Group: "x"}); err != nil {
		t.Fatal(err)
	}
	for _, edge := range [][2]string{{"h1", "t1"}, {"h1", "t2"}, {"h2", "t1"}} {
		link := scopeLink{Name: edge[0] + "-" + edge[1]}
		if err := driver.CreateEdge(db, &link, vertices[edge[0]], vertices[edge[1]]); err != nil {
			t.Fatal(err)
		}
	}
}

// TestDedup checks that Dedup removes an element that a PreQuery reaches on
// more than one path. Two edges go to t1 and one edge goes to t2.
func TestDedup(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { cleanDB(t) })
	seedScopeStar(t, db)

	tests := []struct {
		name  string
		dedup bool
		want  []string
	}{
		{"without Dedup", false, []string{"t1", "t1", "t2"}},
		{"with Dedup", true, []string{"t1", "t2"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			newQuery := func() *driver.Query[scopeItem] {
				query := driver.Model[scopeItem](db).
					PreQuery(db.G().V().HasLabel("scope_item").Out("scope_link"))
				if test.dedup {
					query = query.Dedup()
				}
				return query
			}
			results, err := newQuery().Find()
			if err != nil {
				t.Fatalf("Find() error = %v", err)
			}
			names := make([]string, 0, len(results))
			for _, result := range results {
				names = append(names, result.Name)
			}
			slices.Sort(names)
			if !slices.Equal(names, test.want) {
				t.Errorf("Find() names = %v, want %v", names, test.want)
			}
			count, err := newQuery().Count()
			if err != nil {
				t.Fatalf("Count() error = %v", err)
			}
			if count != len(test.want) {
				t.Errorf("Count() = %d, want %d", count, len(test.want))
			}
		})
	}
}

// TestAddSubTraversal checks that AddSubTraversal fills the field that has
// the gremlinSubTraversal tag, for each result.
func TestAddSubTraversal(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { cleanDB(t) })
	seedScopeStar(t, db)

	results, err := driver.Model[scopeItemWithLinks](db).
		AddSubTraversal("links", gremlingo.T__.OutE("scope_link").Count()).
		Find()
	if err != nil {
		t.Fatalf("Find() error = %v", err)
	}
	got := map[string]int{}
	for _, result := range results {
		got[result.Name] = result.Links
	}
	want := map[string]int{"h1": 2, "h2": 1, "t1": 0, "t2": 0}
	if len(got) != len(want) {
		t.Fatalf("name -> links = %v, want %v", got, want)
	}
	for name, links := range want {
		if got[name] != links {
			t.Errorf("links of %s = %d, want %d (all: %v)", name, got[name], links, got)
		}
	}
}

// TestRawQuery checks that the methods of Label(...) select only elements
// with that label. A vertex of another label has the name h1 and the group
// "x" too.
func TestRawQuery(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { cleanDB(t) })
	seedScopeStar(t, db)

	tests := []struct {
		name  string
		build func(rq *driver.RawQuery) *driver.RawQuery
		want  int
	}{
		{"no condition", func(rq *driver.RawQuery) *driver.RawQuery { return rq }, 4},
		{
			"Has",
			func(rq *driver.RawQuery) *driver.RawQuery { return rq.Has("name", "h1") },
			1,
		},
		{
			"Has that matches nothing",
			func(rq *driver.RawQuery) *driver.RawQuery { return rq.Has("name", "none") },
			0,
		},
		{
			"Where",
			func(rq *driver.RawQuery) *driver.RawQuery {
				return rq.Where(gremlingo.T__.Has("group", "x"))
			},
			2,
		},
		{
			"Where and Has",
			func(rq *driver.RawQuery) *driver.RawQuery {
				return rq.Where(gremlingo.T__.Out("scope_link")).Has("name", "h2")
			},
			1,
		},
		{
			"Has and Limit",
			func(rq *driver.RawQuery) *driver.RawQuery { return rq.Has("group", "y").Limit(1) },
			1,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			results, err := test.build(db.Label("scope_item")).ToList()
			if err != nil {
				t.Fatalf("ToList() error = %v", err)
			}
			if len(results) != test.want {
				t.Errorf("ToList() gave %d results, want %d", len(results), test.want)
			}
		})
	}

	t.Run("Next gives the properties of the element", func(t *testing.T) {
		result, err := db.Label("scope_item").Has("name", "h2").Next()
		if err != nil {
			t.Fatalf("Next() error = %v", err)
		}
		properties, ok := result.GetInterface().(map[any]any)
		if !ok {
			t.Fatalf("Next() result is %T, want map[any]any", result.GetInterface())
		}
		if properties["name"] != "h2" || properties["group"] != "x" {
			t.Errorf("Next() properties = %v, want name h2 and group x", properties)
		}
	})

	t.Run("a RawQuery starts again after ToList", func(t *testing.T) {
		rq := db.Label("scope_item")
		if _, err := rq.Has("name", "h1").ToList(); err != nil {
			t.Fatalf("ToList() error = %v", err)
		}
		results, err := rq.ToList()
		if err != nil {
			t.Fatalf("second ToList() error = %v", err)
		}
		if len(results) != 4 {
			t.Errorf("second ToList() gave %d results, want 4", len(results))
		}
	})
}
