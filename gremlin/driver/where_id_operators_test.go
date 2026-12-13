package driver_test

import (
	"fmt"
	"slices"
	"testing"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/comparator"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

type whereIDOperatorsPerson struct {
	gsmtypes.Vertex

	Name string `gremlin:"name"`
}

func (whereIDOperatorsPerson) Label() string { return "where_id_person" }

type whereIDOperatorsLink struct {
	gsmtypes.Edge

	Name string `gremlin:"name"`
}

func (whereIDOperatorsLink) Label() string { return "where_id_link" }

// whereIDOperatorsNames returns the sorted names of the results.
func whereIDOperatorsNames[T any](t *testing.T, results []T, name func(T) string) []string {
	t.Helper()
	names := make([]string, 0, len(results))
	for _, result := range results {
		names = append(names, name(result))
	}
	slices.Sort(names)
	return names
}

// whereIDOperatorsCheck runs every operator on "id" against three elements
// named a, b and c. ids maps each name to the element ID.
func whereIDOperatorsCheck[T any](
	t *testing.T,
	newQuery func() *driver.Query[T],
	name func(T) string,
	ids map[string]any,
) {
	t.Helper()
	find := func(operator comparator.Comparator, value any) []string {
		t.Helper()
		results, err := newQuery().Where("id", operator, value).Find()
		if err != nil {
			t.Fatalf("Where(id, %q) Find() error = %v", operator, err)
		}
		return whereIDOperatorsNames(t, results, name)
	}
	expect := func(operator comparator.Comparator, value any, want []string) {
		t.Helper()
		if got := find(operator, value); !slices.Equal(got, want) {
			t.Errorf("Where(id, %q) = %v, want %v", operator, got, want)
		}
	}

	expect(comparator.EQ, ids["a"], []string{"a"})
	expect(comparator.IN, []any{ids["a"], ids["b"]}, []string{"a", "b"})
	expect(comparator.WITHOUT, []any{ids["a"], ids["b"]}, []string{"c"})
	expect(comparator.NEQ, ids["a"], []string{"b", "c"})
	// TinkerPop compares a string predicate value with the string form of
	// the ID, so CONTAINS also works for an ID type that is not a string.
	expect(comparator.CONTAINS, fmt.Sprint(ids["a"])[1:], []string{"a"})

	// The server compares the IDs by its own order for the ID type. The
	// order of UUIDs has no meaning for a caller, so the test only checks
	// that each pair of comparisons splits the three elements into two
	// parts and that the given element is on the correct side.
	all := []string{"a", "b", "c"}
	for _, pair := range [][2]comparator.Comparator{
		{comparator.GT, comparator.LTE},
		{comparator.LT, comparator.GTE},
	} {
		strict, inclusive := find(pair[0], ids["a"]), find(pair[1], ids["a"])
		union := slices.Sorted(slices.Values(append(slices.Clone(strict), inclusive...)))
		if !slices.Equal(union, all) || slices.Contains(strict, "a") ||
			!slices.Contains(inclusive, "a") {
			t.Errorf(
				"Where(id, %q) = %v and Where(id, %q) = %v, want a split of %v with a on the %q side",
				pair[0],
				strict,
				pair[1],
				inclusive,
				all,
				pair[1],
			)
		}
	}

	if err := newQuery().Where("id", comparator.WITHOUT, []any{ids["a"], ids["b"]}).
		Delete(); err != nil {
		t.Fatalf("Where(id, without).Delete() error = %v", err)
	}
	results, err := newQuery().Find()
	if err != nil {
		t.Fatalf("Find() after Delete() error = %v", err)
	}
	if got := whereIDOperatorsNames(t, results, name); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("after Where(id, without [a b]).Delete(), remaining = %v, want [a b]", got)
	}
}

// TestWhereIDOperatorsTranslation checks that every operator on "id" gives a
// hasId step. A has('id', ...) step would look for a property named "id",
// which GSM elements do not have.
func TestWhereIDOperatorsTranslation(t *testing.T) {
	tests := []struct {
		name     string
		operator comparator.Comparator
		value    any
		want     string
	}{
		{"EQ", comparator.EQ, "v1", "hasId('v1')"},
		{"NEQ", comparator.NEQ, "v1", "hasId(neq('v1'))"},
		{"neq alias", "neq", "v1", "hasId(neq('v1'))"},
		{"GT", comparator.GT, "v1", "hasId(gt('v1'))"},
		{"GTE", comparator.GTE, "v1", "hasId(gte('v1'))"},
		{"LT", comparator.LT, "v1", "hasId(lt('v1'))"},
		{"LTE", comparator.LTE, "v1", "hasId(lte('v1'))"},
		{"IN", comparator.IN, []string{"v1", "v2"}, "hasId(within(['v1','v2']))"},
		{"WITHOUT", comparator.WITHOUT, []string{"v1", "v2"}, "hasId(without(['v1','v2']))"},
		{"CONTAINS", comparator.CONTAINS, "v", "hasId(containing('v'))"},
		{"GT with an int ID", comparator.GT, 7, "hasId(gt(7))"},
		{"LT with an int64 ID", comparator.LT, int64(7), "hasId(lt(7))"},
		{"IN with int IDs", comparator.IN, []int{7, 8}, "hasId(within([7,8]))"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db := driver.NewOfflineDriverWhereValidationForTest(&whereValidationLogger{})

			vertexQuery := driver.Model[whereIDOperatorsPerson](
				db,
			).Where("id", test.operator, test.value)
			got, err := driver.TranslateWhereValidationForTest(vertexQuery.BuildQuery())
			if err != nil {
				t.Fatalf("translate: %v", err)
			}
			if want := "g.V().hasLabel('where_id_person')." + test.want; got != want {
				t.Errorf("vertex query = %s, want %s", got, want)
			}

			edgeQuery := driver.Edge[whereIDOperatorsLink](
				db,
			).Where("id", test.operator, test.value)
			got, err = driver.TranslateWhereValidationForTest(edgeQuery.BuildQuery())
			if err != nil {
				t.Fatalf("translate: %v", err)
			}
			if want := "g.E().hasLabel('where_id_link')." + test.want; got != want {
				t.Errorf("edge query = %s, want %s", got, want)
			}
		})
	}
}

// whereIDOperatorsOrderCheck runs the ordering operators on "id" against
// three elements named a, b and c. The IDs must be in the order a < b < c
// for the server. middle is the ID of b.
func whereIDOperatorsOrderCheck[T any](
	t *testing.T,
	newQuery func() *driver.Query[T],
	name func(T) string,
	middle any,
) {
	t.Helper()
	tests := []struct {
		operator comparator.Comparator
		want     []string
	}{
		{comparator.GT, []string{"c"}},
		{comparator.GTE, []string{"b", "c"}},
		{comparator.LT, []string{"a"}},
		{comparator.LTE, []string{"a", "b"}},
	}
	for _, test := range tests {
		results, err := newQuery().Where("id", test.operator, middle).Find()
		if err != nil {
			t.Fatalf("Where(id, %q, %v) Find() error = %v", test.operator, middle, err)
		}
		if got := whereIDOperatorsNames(t, results, name); !slices.Equal(got, test.want) {
			t.Errorf("Where(id, %q, %v) = %v, want %v", test.operator, middle, got, test.want)
		}
	}
}

// whereIDOperatorsPeople creates the vertices a, b and c and returns their
// IDs. It calls beforeCreate, if not nil, before it creates each vertex.
func whereIDOperatorsPeople(
	t *testing.T,
	db *driver.GremlinDriver,
	beforeCreate func(name string),
) map[string]any {
	t.Helper()
	ids := map[string]any{}
	for _, name := range []string{"a", "b", "c"} {
		if beforeCreate != nil {
			beforeCreate(name)
		}
		person := whereIDOperatorsPerson{Name: name}
		if err := driver.Create(db, &person); err != nil {
			t.Fatal(err)
		}
		ids[name] = person.ID
	}
	return ids
}

// whereIDOperatorsLinks creates the edges a, b and c from one vertex and
// returns their IDs. It calls beforeCreate, if not nil, before it creates
// each edge.
func whereIDOperatorsLinks(
	t *testing.T,
	db *driver.GremlinDriver,
	beforeCreate func(name string),
) map[string]any {
	t.Helper()
	hub := whereIDOperatorsPerson{Name: "hub"}
	if err := driver.Create(db, &hub); err != nil {
		t.Fatal(err)
	}
	ids := map[string]any{}
	for _, name := range []string{"a", "b", "c"} {
		target := whereIDOperatorsPerson{Name: "target-" + name}
		if err := driver.Create(db, &target); err != nil {
			t.Fatal(err)
		}
		if beforeCreate != nil {
			beforeCreate(name)
		}
		link := whereIDOperatorsLink{Name: name}
		if err := driver.CreateEdge(db, &link, &hub, &target); err != nil {
			t.Fatal(err)
		}
		ids[name] = link.ID
	}
	return ids
}

func whereIDOperatorsPersonQuery(
	db *driver.GremlinDriver,
) func() *driver.Query[whereIDOperatorsPerson] {
	return func() *driver.Query[whereIDOperatorsPerson] {
		return driver.Model[whereIDOperatorsPerson](db)
	}
}

func whereIDOperatorsLinkQuery(
	db *driver.GremlinDriver,
) func() *driver.Query[whereIDOperatorsLink] {
	return func() *driver.Query[whereIDOperatorsLink] {
		return driver.Edge[whereIDOperatorsLink](db)
	}
}

func whereIDOperatorsPersonName(p whereIDOperatorsPerson) string { return p.Name }

func whereIDOperatorsLinkName(l whereIDOperatorsLink) string { return l.Name }

// TestWhereIDOperators runs every Where operator on "id" against a server.
// The default graph of the test server gives each element a UUID ID.
func TestWhereIDOperators(t *testing.T) {
	db, openErr := driver.Open(DbURL, driver.Config{Driver: dbDriver})
	if openErr != nil {
		t.Fatal(openErr)
	}
	defer db.Close()

	t.Run("Vertices", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
		ids := whereIDOperatorsPeople(t, db, nil)
		whereIDOperatorsCheck(t, whereIDOperatorsPersonQuery(db), whereIDOperatorsPersonName, ids)
	})

	t.Run("Edges", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
		ids := whereIDOperatorsLinks(t, db, nil)
		whereIDOperatorsCheck(t, whereIDOperatorsLinkQuery(db), whereIDOperatorsLinkName, ids)
	})
}

// TestWhereIDOperatorsIDTypes runs every Where operator on "id" against
// elements with number IDs and with string IDs. The traversal source gAnyID
// of the test server is a graph that stores an ID as the client sends it.
func TestWhereIDOperatorsIDTypes(t *testing.T) {
	tests := []struct {
		name string
		// ids are in the order a < b < c for the server.
		ids map[string]any
	}{
		// As numbers 15 < 27 < 103. As text "103" would be first.
		{"int", map[string]any{"a": 15, "b": 27, "c": 103}},
		{"int64", map[string]any{"a": int64(15), "b": int64(27), "c": int64(103)}},
		// As text "k10" < "k2" < "k3". By the number in the ID, k10 would be last.
		{"string", map[string]any{"a": "k10", "b": "k2", "c": "k3"}},
		// Zero-padded numbers have the same order as text and as numbers.
		{"padded string", map[string]any{"a": "ITM00001", "b": "ITM00002", "c": "ITM00010"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var nextID any
			db, openErr := driver.Open(DbURL, driver.Config{
				Driver: dbDriver,
				GremlinConnectionSettings: func(settings *gremlingo.DriverRemoteConnectionSettings) {
					settings.TraversalSource = "gAnyID"
				},
				// The server makes the ID when the generator returns nil.
				IDGenerator: func() any {
					id := nextID
					nextID = nil
					return id
				},
			})
			if openErr != nil {
				t.Fatal(openErr)
			}
			defer db.Close()
			useID := func(name string) { nextID = test.ids[name] }
			clean := func() {
				if err := <-db.G().V().Drop().Iterate(); err != nil {
					t.Errorf("drop vertices of gAnyID: %v", err)
				}
			}

			t.Run("Vertices", func(t *testing.T) {
				t.Cleanup(clean)
				ids := whereIDOperatorsPeople(t, db, useID)
				newQuery := whereIDOperatorsPersonQuery(db)
				whereIDOperatorsOrderCheck(t, newQuery, whereIDOperatorsPersonName, ids["b"])
				whereIDOperatorsCheck(t, newQuery, whereIDOperatorsPersonName, ids)
			})

			t.Run("Edges", func(t *testing.T) {
				t.Cleanup(clean)
				ids := whereIDOperatorsLinks(t, db, useID)
				newQuery := whereIDOperatorsLinkQuery(db)
				whereIDOperatorsOrderCheck(t, newQuery, whereIDOperatorsLinkName, ids["b"])
				whereIDOperatorsCheck(t, newQuery, whereIDOperatorsLinkName, ids)
			})
		})
	}
}
