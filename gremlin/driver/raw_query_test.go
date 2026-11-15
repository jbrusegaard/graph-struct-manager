package driver_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
)

// TestRawQueryRejectsTraversalValues pins the guard against the 3.8-removed
// has(key, traversal) form: RawQuery.Has must fail fast with guidance to use
// Where, instead of letting the server reject the bytecode mid-flight.
func TestRawQueryRejectsTraversalValues(t *testing.T) {
	db := openTravelerDB(t)

	label := driver.GetLabel[timeTraveler]()
	_, err := db.Label(label).
		Has("name", gremlingo.T__.Has("name", "roundtrip")).
		ToList()
	if err == nil {
		t.Fatal("Expected traversal-valued Has to be rejected, got nil error")
	}
	if !strings.Contains(err.Error(), "use Where instead") {
		t.Errorf("Expected guard guidance in error, got %v", err)
	}

	// The guard must stick: Next, as a second consumer of the same
	// traversal, surfaces the same error instead of executing it.
	_, err = db.Label(label).
		Has("name", gremlingo.T__.Has("name", "roundtrip")).
		Next()
	if err == nil {
		t.Fatal("Expected guarded Next to be rejected, got nil error")
	}
	if !strings.Contains(err.Error(), "use Where instead") {
		t.Errorf("Expected guard guidance from Next, got %v", err)
	}
}

// TestRawQueryNextReturnsPropertyMap smoke-tests the valueMap-backed Next:
// id, label and the filtered property must all be present in the map, with
// single-valued properties unfolded to bare scalars.
func TestRawQueryNextReturnsPropertyMap(t *testing.T) {
	db := openTravelerDB(t)

	label := driver.GetLabel[timeTraveler]()
	seed := timeTraveler{
		Name:     "raw-ok",
		Departed: time.Date(2026, 4, 4, 4, 4, 4, 0, time.UTC),
	}
	if err := driver.Create(db, &seed); err != nil {
		t.Fatal(err)
	}

	result, err := db.Label(label).Has("name", "raw-ok").Next()
	if err != nil {
		t.Fatal(err)
	}
	row, ok := result.GetInterface().(map[any]any)
	if !ok {
		t.Fatalf("Expected property map from Next, got %T", result.GetInterface())
	}
	if row["name"] != "raw-ok" {
		t.Errorf("Expected name in Next result, got %v", row["name"])
	}
	if row["id"] == nil {
		t.Error("Expected id key in Next result")
	}
	if row["label"] != label {
		t.Errorf("Expected label %q in result, got %v", label, row["label"])
	}
}

// TestRawQueryNextKeepsMultiValuedProperty pins the data-loss regression:
// elementMap collapses a multi-valued property to the last value written,
// silently dropping the rest. Next must use the same valueMap(true) + single
// unfolding By projection as the typed read path, so every stored value
// arrives. A production change back to elementMap fails the list assertion
// below — deliberately, like cardinality_load_test.go pins the Model[T] path.
func TestRawQueryNextKeepsMultiValuedProperty(t *testing.T) {
	db := openTravelerDB(t)

	label := driver.GetLabel[cardinalityMulti]()
	v := cardinalityMulti{Name: "raw-pair", Tags: []string{"alpha", "beta"}}
	if err := driver.Create(db, &v); err != nil {
		t.Fatal(err)
	}

	result, err := db.Label(label).Has("name", "raw-pair").Next()
	if err != nil {
		t.Fatal(err)
	}
	row, ok := result.GetInterface().(map[any]any)
	if !ok {
		t.Fatalf("Expected property map from Next, got %T", result.GetInterface())
	}
	values, ok := row["tags"].([]any)
	if !ok {
		t.Fatalf(
			"Expected all stored tags as a list in Next result, got %T (%v)",
			row["tags"], row["tags"],
		)
	}
	got := make([]string, 0, len(values))
	for _, value := range values {
		tag, isStr := value.(string)
		if !isStr {
			t.Fatalf("Expected string tag in Next result, got %T (%v)", value, value)
		}
		got = append(got, tag)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Errorf("Expected tags [alpha beta], got %v", values)
	}
}
