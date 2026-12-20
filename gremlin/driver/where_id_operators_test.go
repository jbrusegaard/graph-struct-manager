package driver_test

import (
	"errors"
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

// whereIDOperatorsRejected checks that the query has the given error and
// that BuildQuery gives no traversal.
func whereIDOperatorsRejected[T any](
	t *testing.T,
	kind string,
	query *driver.Query[T],
	want string,
) {
	t.Helper()
	err := query.Err()
	if !errors.Is(err, driver.ErrEmptyValueListWhereValidationForTest) {
		t.Errorf("%s query Err() = %v, want the empty list error", kind, err)
	} else if err.Error() != want {
		t.Errorf("%s query Err() = %q, want %q", kind, err, want)
	}
	if traversal := query.BuildQuery(); traversal != nil {
		got, _ := driver.TranslateWhereValidationForTest(traversal)
		t.Errorf("%s query BuildQuery() = %s, want nil", kind, got)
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
		// wantErrText is the text of Err() for a value that Where rejects.
		// BuildQuery then gives no traversal.
		wantErrText string
	}{
		{name: "EQ", operator: comparator.EQ, value: "v1", want: "hasId('v1')"},
		{name: "NEQ", operator: comparator.NEQ, value: "v1", want: "hasId(neq('v1'))"},
		{name: "neq alias", operator: "neq", value: "v1", want: "hasId(neq('v1'))"},
		{name: "GT", operator: comparator.GT, value: "v1", want: "hasId(gt('v1'))"},
		{name: "GTE", operator: comparator.GTE, value: "v1", want: "hasId(gte('v1'))"},
		{name: "LT", operator: comparator.LT, value: "v1", want: "hasId(lt('v1'))"},
		{name: "LTE", operator: comparator.LTE, value: "v1", want: "hasId(lte('v1'))"},
		{
			name:     "IN",
			operator: comparator.IN,
			value:    []string{"v1", "v2"},
			want:     "hasId(within(['v1','v2']))",
		},
		{
			name:     "WITHOUT",
			operator: comparator.WITHOUT,
			value:    []string{"v1", "v2"},
			want:     "hasId(without(['v1','v2']))",
		},
		{
			name:     "CONTAINS",
			operator: comparator.CONTAINS,
			value:    "v",
			want:     "hasId(containing('v'))",
		},
		{name: "GT with an int ID", operator: comparator.GT, value: 7, want: "hasId(gt(7))"},
		{
			name:     "LT with an int64 ID",
			operator: comparator.LT,
			value:    int64(7),
			want:     "hasId(lt(7))",
		},
		{
			name:     "IN with int IDs",
			operator: comparator.IN,
			value:    []int{7, 8},
			want:     "hasId(within([7,8]))",
		},
		// An empty list would give hasId() with no argument, and that step
		// matches every element. Before the fix, Where("id", WITHOUT, ids)
		// with no IDs selected all elements of the label.
		{
			name: "IN with an empty list", operator: comparator.IN, value: []any{},
			wantErrText: `where id: operator "in": value must contain at least one item, ` +
				`got an empty []interface {}; check for an empty list before the query`,
		},
		{
			name: "WITHOUT with an empty list", operator: comparator.WITHOUT, value: []string{},
			wantErrText: `where id: operator "without": value must contain at least one item, ` +
				`got an empty []string; check for an empty list before the query`,
		},
		{
			name: "WITHOUT with a nil slice", operator: comparator.WITHOUT, value: []string(nil),
			wantErrText: `where id: operator "without": value must contain at least one item, ` +
				`got an empty []string; check for an empty list before the query`,
		},
		{
			name: "IN with a pointer to an empty list", operator: comparator.IN, value: &[]int{},
			wantErrText: `where id: operator "in": value must contain at least one item, ` +
				`got an empty *[]int; check for an empty list before the query`,
		},
		{
			name: "WITHOUT with untyped nil", operator: comparator.WITHOUT, value: nil,
			wantErrText: `where id: operator "without": value must contain at least one item, ` +
				`got nil; check for an empty list before the query`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db := driver.NewOfflineDriverWhereValidationForTest(&whereValidationLogger{})

			vertexQuery := driver.Model[whereIDOperatorsPerson](
				db,
			).Where("id", test.operator, test.value)
			edgeQuery := driver.Edge[whereIDOperatorsLink](
				db,
			).Where("id", test.operator, test.value)
			if test.wantErrText != "" {
				whereIDOperatorsRejected(t, "vertex", vertexQuery, test.wantErrText)
				whereIDOperatorsRejected(t, "edge", edgeQuery, test.wantErrText)
				return
			}
			got, err := driver.TranslateWhereValidationForTest(vertexQuery.BuildQuery())
			if err != nil {
				t.Fatalf("translate: %v", err)
			}
			if want := "g.V().hasLabel('where_id_person')." + test.want; got != want {
				t.Errorf("vertex query = %s, want %s", got, want)
			}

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
			if _, err := db.G().V().Limit(1).ToList(); err != nil {
				t.Fatalf(
					"traversal source gAnyID is not available: %v; the test server is from "+
						"before gAnyID was added, rebuild it with: docker compose up -d --build",
					err,
				)
			}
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
