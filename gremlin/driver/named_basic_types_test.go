package driver_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/comparator"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

type (
	namedOrigin string
	namedCount  int
	namedSmall  int32
	namedFlag   bool
	namedRatio  float64
)

// namedCode has its own serializer. The serializer decides the stored value.
type namedCode string

func (c namedCode) SerializeGremlinValue() (string, error) {
	return "code:" + string(c), nil
}

// namedPtrCode has a serializer with a pointer receiver.
type namedPtrCode string

func (c *namedPtrCode) SerializeGremlinValue() (string, error) {
	return "ptr:" + string(*c), nil
}

// namedCodes is a slice type with its own serializer.
type namedCodes []namedOrigin

func (c namedCodes) SerializeGremlinValue() (string, error) {
	return fmt.Sprintf("codes:%d", len(c)), nil
}

type namedVertex struct {
	gsmtypes.Vertex

	Origin    namedOrigin   `gremlin:"origin"`
	OriginPtr *namedOrigin  `gremlin:"origin_ptr"`
	Unset     *namedOrigin  `gremlin:"unset"`
	Count     namedCount    `gremlin:"count"`
	Small     namedSmall    `gremlin:"small"`
	Flag      namedFlag     `gremlin:"flag"`
	Ratio     namedRatio    `gremlin:"ratio"`
	Month     time.Month    `gremlin:"month"`
	Boxed     any           `gremlin:"boxed"`
	Origins   []namedOrigin `gremlin:"origins"`
	Mixed     []any         `gremlin:"mixed"`
	Wait      time.Duration `gremlin:"wait"`
	Code      namedCode     `gremlin:"code"`
	PtrCode   namedPtrCode  `gremlin:"ptr_code"`
}

func (namedVertex) Label() string { return "named_vertex" }

type namedEdge struct {
	gsmtypes.Edge

	Origin namedOrigin `gremlin:"origin"`
}

func (namedEdge) Label() string { return "named_edge" }

// openNamedTestDB opens the test server with the write rules of dbType.
func openNamedTestDB(t *testing.T, dbType driver.DatabaseDriver) *driver.GremlinDriver {
	t.Helper()
	db, err := driver.Open(DbURL, driver.Config{Driver: dbType})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	t.Cleanup(func() { cleanDB(t) })
	return db
}

// namedTestModes are the two write modes. They store a slice differently.
var namedTestModes = []driver.DatabaseDriver{driver.Gremlin, driver.Neptune}

// storedValues reads the property values without the struct mapping. A list
// that is stored as one value is unfolded, because the database modes store
// a slice differently.
func storedValues(t *testing.T, traversal *gremlingo.GraphTraversal, property string) []any {
	t.Helper()
	results, err := traversal.Values(property).Unfold().ToList()
	if err != nil {
		t.Fatalf("read stored %q: %v", property, err)
	}
	values := make([]any, len(results))
	for i, result := range results {
		values[i] = result.GetInterface()
	}
	return values
}

func TestNamedBasicTypesCreateAndSave(t *testing.T) {
	for _, dbType := range namedTestModes {
		t.Run(fmt.Sprint(dbType), func(t *testing.T) {
			db := openNamedTestDB(t, dbType)
			vertex := namedVertex{
				Origin:    "import",
				OriginPtr: new(namedOrigin("manual")),
				Count:     7,
				Small:     -8,
				Flag:      true,
				Ratio:     1.5,
				Month:     time.March,
				Boxed:     namedOrigin("boxed"),
				Origins:   []namedOrigin{"a", "b"},
				Mixed:     []any{namedOrigin("c"), "d"},
				Wait:      2 * time.Second,
				Code:      "x",
				PtrCode:   "y",
			}
			if err := driver.Create(db, &vertex); err != nil {
				t.Fatalf("Create() error = %v", err)
			}
			want := map[string][]any{
				"origin":     {"import"},
				"origin_ptr": {"manual"},
				"unset":      {},
				"count":      {int64(7)},
				"small":      {int32(-8)},
				"flag":       {true},
				"ratio":      {1.5},
				"month":      {int64(3)},
				"boxed":      {"boxed"},
				"origins":    {"a", "b"},
				"mixed":      {"c", "d"},
				"wait":       {2 * time.Second},
				"code":       {"code:x"},
				"ptr_code":   {"ptr:y"},
			}
			for property, values := range want {
				got := storedValues(t, db.G().V(vertex.ID), property)
				if !reflect.DeepEqual(got, values) {
					t.Errorf("stored %q = %#v, want %#v", property, got, values)
				}
			}

			loaded, err := driver.Model[namedVertex](db).ID(vertex.ID)
			if err != nil {
				t.Fatalf("ID() error = %v", err)
			}
			if loaded.Origin != "import" || loaded.Count != 7 || loaded.Month != time.March ||
				!reflect.DeepEqual(loaded.Origins, []namedOrigin{"a", "b"}) {
				t.Errorf("loaded = %+v", loaded)
			}

			vertex.Origin = "changed"
			vertex.Origins = []namedOrigin{"z"}
			if err = driver.Save(db, &vertex); err != nil {
				t.Fatalf("Save() error = %v", err)
			}
			if got := storedValues(t, db.G().V(vertex.ID), "origin"); !reflect.DeepEqual(
				got, []any{"changed"},
			) {
				t.Errorf("origin after Save = %#v", got)
			}
			if got := storedValues(t, db.G().V(vertex.ID), "origins"); !reflect.DeepEqual(
				got, []any{"z"},
			) {
				t.Errorf("origins after Save = %#v", got)
			}
		})
	}
}

func TestNamedBasicTypesUpdate(t *testing.T) {
	tests := []struct {
		name     string
		property string
		value    any
		want     []any
	}{
		{"named string", "origin", namedOrigin("new"), []any{"new"}},
		{"pointer to named string", "origin", new(namedOrigin("new")), []any{"new"}},
		{"named int", "count", namedCount(9), []any{int64(9)}},
		{"slice", "origins", []namedOrigin{"y", "z"}, []any{"y", "z"}},
		{"pointer to slice", "origins", &[]namedOrigin{"y", "z"}, []any{"y", "z"}},
		{"empty slice drops the property", "origins", []namedOrigin{}, []any{}},
		{"nil pointer to slice drops the property", "origins", (*[]namedOrigin)(nil), []any{}},
		{"duration", "wait", time.Minute, []any{time.Minute}},
		{"serializer", "code", namedCode("n"), []any{"code:n"}},
	}
	for _, dbType := range namedTestModes {
		t.Run(fmt.Sprint(dbType), func(t *testing.T) {
			db := openNamedTestDB(t, dbType)
			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					vertex := namedVertex{Origin: "old", Origins: []namedOrigin{"a", "b"}}
					if err := driver.Create(db, &vertex); err != nil {
						t.Fatal(err)
					}
					err := driver.Model[namedVertex](db).IDs(vertex.ID).
						Update(test.property, test.value)
					if err != nil {
						t.Fatalf("Update() error = %v", err)
					}
					got := storedValues(t, db.G().V(vertex.ID), test.property)
					if !reflect.DeepEqual(got, test.want) {
						t.Errorf("stored = %#v, want %#v", got, test.want)
					}
				})
			}
		})
	}
}

// The gremlin-go enums are named string types, but gremlin-go sends them as
// their own Gremlin types. The text "OUT" is not equal to a stored enum.
func TestNamedBasicTypesKeepGremlinEnums(t *testing.T) {
	db := openNamedTestDB(t, dbDriver)
	vertex := namedVertex{Boxed: gremlingo.Direction.Out}
	if err := driver.Create(db, &vertex); err != nil {
		t.Fatal(err)
	}
	for value, want := range map[any]int{gremlingo.Direction.Out: 1, "OUT": 0} {
		got, err := driver.Model[namedVertex](db).Where("boxed", comparator.EQ, value).Count()
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("Count() for %T = %d, want %d", value, got, want)
		}
	}
}

func TestNamedBasicTypesWhere(t *testing.T) {
	db := openNamedTestDB(t, dbDriver)
	for i, origin := range []namedOrigin{"a", "b", "c"} {
		vertex := namedVertex{
			Origin: origin,
			Count:  namedCount(i + 1),
			Code:   namedCode(origin),
			Wait:   time.Duration(i+1) * time.Second,
		}
		if err := driver.Create(db, &vertex); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		field    string
		operator comparator.Comparator
		value    any
		want     []namedOrigin
	}{
		{"origin", comparator.EQ, namedOrigin("b"), []namedOrigin{"b"}},
		{"origin", comparator.EQ, new(namedOrigin("b")), []namedOrigin{"b"}},
		{"origin", comparator.NEQ, namedOrigin("b"), []namedOrigin{"a", "c"}},
		{"count", comparator.GT, namedCount(1), []namedOrigin{"b", "c"}},
		{"count", comparator.GTE, namedCount(3), []namedOrigin{"c"}},
		{"count", comparator.LT, namedCount(2), []namedOrigin{"a"}},
		{"count", comparator.LTE, namedCount(2), []namedOrigin{"a", "b"}},
		{"origin", comparator.CONTAINS, namedOrigin("b"), []namedOrigin{"b"}},
		{"origin", comparator.IN, []namedOrigin{"a", "c"}, []namedOrigin{"a", "c"}},
		{"origin", comparator.IN, &[]namedOrigin{"a", "c"}, []namedOrigin{"a", "c"}},
		{"origin", comparator.IN, []any{namedOrigin("a"), "c"}, []namedOrigin{"a", "c"}},
		{"origin", comparator.IN, namedOrigin("a"), []namedOrigin{"a"}},
		{"origin", comparator.WITHOUT, []namedOrigin{"a", "c"}, []namedOrigin{"b"}},
		{"code", comparator.EQ, namedCode("b"), []namedOrigin{"b"}},
		{"wait", comparator.EQ, 2 * time.Second, []namedOrigin{"b"}},
	}
	for _, test := range tests {
		t.Run(fmt.Sprintf("%s %s %T", test.field, test.operator, test.value), func(t *testing.T) {
			found, err := driver.Model[namedVertex](db).
				Where(test.field, test.operator, test.value).
				OrderBy("origin", driver.Asc).
				Find()
			if err != nil {
				t.Fatalf("Find() error = %v", err)
			}
			got := make([]namedOrigin, len(found))
			for i := range found {
				got[i] = found[i].Origin
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("origins = %q, want %q", got, test.want)
			}
		})
	}
}

func TestNamedBasicTypesOnEdges(t *testing.T) {
	for _, dbType := range namedTestModes {
		t.Run(fmt.Sprint(dbType), func(t *testing.T) {
			db := openNamedTestDB(t, dbType)
			from, to := namedVertex{Origin: "from"}, namedVertex{Origin: "to"}
			for _, vertex := range []*namedVertex{&from, &to} {
				if err := driver.Create(db, vertex); err != nil {
					t.Fatal(err)
				}
			}
			edge := namedEdge{Origin: "created"}
			if err := driver.CreateEdge(db, &edge, &from, &to); err != nil {
				t.Fatalf("CreateEdge() error = %v", err)
			}
			assertStored := func(want string) {
				t.Helper()
				got := storedValues(t, db.G().E(edge.ID), "origin")
				if !reflect.DeepEqual(got, []any{want}) {
					t.Errorf("stored origin = %#v, want %q", got, want)
				}
			}
			assertStored("created")

			edge.Origin = "saved"
			if err := driver.SaveEdge(db, &edge, &from, &to); err != nil {
				t.Fatalf("SaveEdge() error = %v", err)
			}
			assertStored("saved")

			err := driver.Edge[namedEdge](db).
				Where("origin", comparator.EQ, namedOrigin("saved")).
				Update("origin", namedOrigin("updated"))
			if err != nil {
				t.Fatalf("Update() error = %v", err)
			}
			assertStored("updated")
		})
	}
}

// A slice of a type with its own serializer must fail. The elements are not
// serialized, so a plain value would skip the serializer without a message.
func TestNamedTypesWithSerializerInSliceFail(t *testing.T) {
	db := openNamedTestDB(t, dbDriver)
	vertex := namedVertex{Origin: "a"}
	if err := driver.Create(db, &vertex); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{
		[]namedCode{"x"},
		[]namedPtrCode{"x"},
		[]any{namedCode("x")},
		[]any{namedCodes{"x"}},
	} {
		t.Run(fmt.Sprintf("%#v", value), func(t *testing.T) {
			boxed := namedVertex{Boxed: value}
			_, findErr := driver.Model[namedVertex](db).
				Where("origin", comparator.IN, value).Find()
			errs := map[string]error{
				"Create": driver.Create(db, &boxed),
				"Update": driver.Model[namedVertex](db).IDs(vertex.ID).Update("mixed", value),
				"Where":  findErr,
			}
			for call, err := range errs {
				if err == nil || !strings.Contains(err.Error(), "unknown data type to serialize") {
					t.Errorf("%s error = %v, want an unknown data type error", call, err)
				}
			}
		})
	}
}
