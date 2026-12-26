package driver_test

import (
	"errors"
	"strings"
	"testing"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

type serverErrorVertex struct {
	gsmtypes.Vertex

	Name string `gremlin:"name"`
	Sub  string `gremlinSubTraversal:"sub"`
}

func (serverErrorVertex) Label() string { return "server_error_vertex" }

type serverErrorEdge struct {
	gsmtypes.Edge

	Name string `gremlin:"name"`
}

func (serverErrorEdge) Label() string { return "server_error_edge" }

// serverErrorText is the message of the fail step. The server rejects a
// traversal that reaches this step and returns the message.
const serverErrorText = "rejected by the test"

func failStep() *gremlingo.GraphTraversal {
	return gremlingo.T__.Fail(serverErrorText)
}

// A query that the server rejects must return the server error. Before,
// Count returned 0 with no error, and Take and ID returned ErrNotFound.
func TestQueriesReturnServerError(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { cleanDB(t) })
	vertex := serverErrorVertex{Name: "a"}
	if err := driver.Create(db, &vertex); err != nil {
		t.Fatal(err)
	}
	query := func() *driver.Query[serverErrorVertex] {
		return driver.Model[serverErrorVertex](db)
	}
	tests := []struct {
		name string
		run  func() error
	}{
		{"Count", func() error {
			_, err := query().WhereTraversal(failStep()).Count()
			return err
		}},
		{"Take", func() error {
			_, err := query().WhereTraversal(failStep()).Take()
			return err
		}},
		{"ID", func() error {
			_, err := query().AddSubTraversal("sub", failStep()).ID(vertex.ID)
			return err
		}},
		{"RawQuery.Next", func() error {
			_, err := db.Label(vertex.Label()).Where(failStep()).Next()
			return err
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.run()
			if err == nil || !strings.Contains(err.Error(), serverErrorText) {
				t.Errorf("error = %v, want the server error", err)
			}
			if errors.Is(err, gsmtypes.ErrNotFound) {
				t.Error("error is ErrNotFound, but the query did not run")
			}
		})
	}
}

// A write that the server rejects must return the server error, not
// "no results left".
func TestWritesReturnServerError(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { cleanDB(t) })
	from, to := serverErrorVertex{Name: "from"}, serverErrorVertex{Name: "to"}
	for _, vertex := range []*serverErrorVertex{&from, &to} {
		if err := driver.Create(db, vertex); err != nil {
			t.Fatal(err)
		}
	}
	edge := serverErrorEdge{Name: "edge"}
	if err := driver.CreateEdge(db, &edge, &from, &to); err != nil {
		t.Fatal(err)
	}
	// openDuplicate gives a driver whose generated ID is already in use.
	openDuplicate := func(id any) *driver.GremlinDriver {
		duplicate, err := driver.Open(DbURL, driver.Config{
			Driver:      dbDriver,
			IDGenerator: func() any { return id },
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(duplicate.Close)
		return duplicate
	}
	const inUse, badID = "already exists", "not-a-valid-id"
	tests := []struct {
		name string
		run  func() error
		want string
	}{
		{"Create", func() error {
			return driver.Create(openDuplicate(from.ID), &serverErrorVertex{})
		}, inUse},
		{"CreateEdge", func() error {
			return driver.CreateEdge(openDuplicate(edge.ID), &serverErrorEdge{}, &from, &to)
		}, inUse},
		{"Save", func() error {
			vertex := serverErrorVertex{ID: badID}
			return driver.Save(db, &vertex)
		}, badID},
		{"SaveEdge", func() error {
			bad := serverErrorEdge{ID: badID}
			return driver.SaveEdge(db, &bad, &from, &to)
		}, badID},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := test.run()
			if err == nil || !strings.Contains(err.Error(), "E0502") ||
				!strings.Contains(err.Error(), test.want) {
				t.Errorf("error = %v, want the server error with %q", err, test.want)
			}
		})
	}
}

// A query that runs and finds nothing keeps its result.
func TestNoResultIsNotServerError(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { cleanDB(t) })
	const unusedID = "00000000-0000-4000-8000-000000000000"
	count, err := driver.Model[serverErrorVertex](db).Count()
	if err != nil || count != 0 {
		t.Errorf("Count() = %d, %v, want 0 and no error", count, err)
	}
	if _, err = driver.Model[serverErrorVertex](db).Take(); !errors.Is(err, gsmtypes.ErrNotFound) {
		t.Errorf("Take() error = %v, want ErrNotFound", err)
	}
	if _, err = driver.Model[serverErrorVertex](db).ID(unusedID); !errors.Is(
		err, gsmtypes.ErrNotFound,
	) {
		t.Errorf("ID() error = %v, want ErrNotFound", err)
	}
}
