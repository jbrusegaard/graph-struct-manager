package driver_test

import (
	"fmt"
	"slices"
	"testing"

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

// TestWhereIDOperators runs every Where operator on "id" against a server.
func TestWhereIDOperators(t *testing.T) {
	db, openErr := driver.Open(DbURL, driver.Config{Driver: dbDriver})
	if openErr != nil {
		t.Fatal(openErr)
	}
	defer db.Close()

	t.Run("Vertices", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
		ids := map[string]any{}
		for _, name := range []string{"a", "b", "c"} {
			person := whereIDOperatorsPerson{Name: name}
			if err := driver.Create(db, &person); err != nil {
				t.Fatal(err)
			}
			ids[name] = person.ID
		}
		whereIDOperatorsCheck(
			t,
			func() *driver.Query[whereIDOperatorsPerson] {
				return driver.Model[whereIDOperatorsPerson](db)
			},
			func(p whereIDOperatorsPerson) string { return p.Name },
			ids,
		)
	})

	t.Run("Edges", func(t *testing.T) {
		t.Cleanup(func() { cleanDB(t) })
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
			link := whereIDOperatorsLink{Name: name}
			if err := driver.CreateEdge(db, &link, &hub, &target); err != nil {
				t.Fatal(err)
			}
			ids[name] = link.ID
		}
		whereIDOperatorsCheck(
			t,
			func() *driver.Query[whereIDOperatorsLink] {
				return driver.Edge[whereIDOperatorsLink](db)
			},
			func(l whereIDOperatorsLink) string { return l.Name },
			ids,
		)
	})
}
