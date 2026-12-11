package driver_test

import (
	"math/big"
	"testing"
	"time"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/google/uuid"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

type endpointByValuePerson struct {
	gsmtypes.Vertex
	Name string `gremlin:"name"`
}

type endpointByValueTopic struct {
	gsmtypes.Vertex
	Title string `gremlin:"title"`
}

// endpointByValueFollows resolves to the edge label "endpoint_by_value_follows".
type endpointByValueFollows struct {
	gsmtypes.Edge
	Weight float64 `gremlin:"weight"`
}

// endpointByValueNotVertex is a struct that does not embed gsmtypes.Vertex.
type endpointByValueNotVertex struct {
	Name string
}

// endpointByValueEmbeddedPointer embeds the vertex by pointer. A nil embedded
// pointer makes the promoted GetVertexID panic.
type endpointByValueEmbeddedPointer struct {
	*gsmtypes.Vertex
	Name string
}

// The error texts end with a hint that tells the user what to do.
const (
	endpointByValueNotVertexHint   = "; pass a struct that embeds gsmtypes.Vertex, or its ID"
	endpointByValueNilEmbeddedHint = "; set it, or embed gsmtypes.Vertex by value"
)

// Named raw ID types. gremlin-go cannot send named types, so the resolver
// converts them to the base type.
type (
	endpointByValueStringID string
	endpointByValueIntID    int
)

// These raw IDs are structs that gremlin-go can send, so they must pass
// through unchanged. Package variables keep the pointer identity for the
// comparison.
var (
	gremlinVertexEndpointByValue = &gremlingo.Vertex{Id: "p-1"}
	bigIntEndpointByValue        = big.NewInt(42)
	bindingEndpointByValue       = (&gremlingo.Bindings{}).Of("id", "p-1")
)

func endpointByValuePersonWithID(id any) endpointByValuePerson {
	return endpointByValuePerson{ID: id, Name: "alice"}
}

// resolveEndpointByValue calls the resolver and turns a panic into a test
// failure. The recover stops one panic from aborting the other table rows.
func resolveEndpointByValue(t *testing.T, endpoint any) (any, error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("resolveEndpointID panicked: %v", r)
		}
	}()
	return driver.ResolveEndpointIDForEndpointByValueTest(endpoint)
}

func TestResolveEndpointIDEndpointByValue(t *testing.T) {
	t.Parallel()
	knownUUID := uuid.MustParse("6f1c2a3b-4d5e-4f60-8a71-92b3c4d5e6f7")
	stringID := "p-1"
	int64ID := int64(42)
	namedStringID := endpointByValueStringID("p-1")

	tests := []struct {
		name     string
		endpoint any
		wantID   any
		wantErr  string
	}{
		{
			name:     "pointer vertex with id",
			endpoint: new(endpointByValuePersonWithID("p-1")),
			wantID:   "p-1",
		},
		{
			name:     "value vertex with id",
			endpoint: endpointByValuePersonWithID("p-1"),
			wantID:   "p-1",
		},
		{
			name:     "value vertex with int64 id",
			endpoint: endpointByValuePersonWithID(int64(42)),
			wantID:   int64(42),
		},
		{
			name:     "pointer vertex without id",
			endpoint: &endpointByValuePerson{Name: "alice"},
			wantErr:  "vertex has no id (was it created?)",
		},
		{
			name:     "value vertex without id",
			endpoint: endpointByValuePerson{Name: "alice"},
			wantErr:  "vertex has no id (was it created?)",
		},
		{
			name:     "typed nil pointer to vertex",
			endpoint: (*endpointByValuePerson)(nil),
			wantErr:  "endpoint is a nil *driver_test.endpointByValuePerson",
		},
		{
			name:     "untyped nil",
			endpoint: nil,
			wantErr:  "endpoint is nil",
		},
		{
			name:     "string id",
			endpoint: "p-1",
			wantID:   "p-1",
		},
		{
			name:     "int64 id",
			endpoint: int64(42),
			wantID:   int64(42),
		},
		{
			name:     "uuid id",
			endpoint: knownUUID,
			wantID:   knownUUID,
		},
		{
			name:     "pointer to string id",
			endpoint: &stringID,
			wantID:   "p-1",
		},
		{
			name:     "pointer to int64 id",
			endpoint: &int64ID,
			wantID:   int64(42),
		},
		{
			name:     "pointer to uuid id",
			endpoint: &knownUUID,
			wantID:   knownUUID,
		},
		{
			name:     "named string id",
			endpoint: endpointByValueStringID("p-1"),
			wantID:   "p-1",
		},
		{
			name:     "named int id",
			endpoint: endpointByValueIntID(42),
			wantID:   42,
		},
		{
			name:     "pointer to named string id",
			endpoint: &namedStringID,
			wantID:   "p-1",
		},
		{
			name:     "gremlin-go vertex object",
			endpoint: gremlinVertexEndpointByValue,
			wantID:   gremlinVertexEndpointByValue,
		},
		{
			name:     "big.Int id",
			endpoint: bigIntEndpointByValue,
			wantID:   bigIntEndpointByValue,
		},
		{
			name:     "gremlin-go binding",
			endpoint: bindingEndpointByValue,
			wantID:   bindingEndpointByValue,
		},
		{
			name:     "pointer to pointer to vertex",
			endpoint: new(new(endpointByValuePersonWithID("p-1"))),
			wantID:   "p-1",
		},
		{
			name:     "pointer to nil vertex pointer",
			endpoint: new((*endpointByValuePerson)(nil)),
			wantErr:  "endpoint is a nil *driver_test.endpointByValuePerson",
		},
		{
			name:     "embedded vertex pointer with id",
			endpoint: endpointByValueEmbeddedPointer{Vertex: &gsmtypes.Vertex{ID: "p-1"}},
			wantID:   "p-1",
		},
		{
			name:     "nil embedded vertex pointer by value",
			endpoint: endpointByValueEmbeddedPointer{Name: "a"},
			wantErr: "endpoint of type driver_test.endpointByValueEmbeddedPointer" +
				" has a nil embedded *gsmtypes.Vertex" + endpointByValueNilEmbeddedHint,
		},
		{
			name:     "nil embedded vertex pointer by pointer",
			endpoint: &endpointByValueEmbeddedPointer{Name: "a"},
			wantErr: "endpoint of type *driver_test.endpointByValueEmbeddedPointer" +
				" has a nil embedded *gsmtypes.Vertex" + endpointByValueNilEmbeddedHint,
		},
		{
			name:     "gremlin-go edge is not a vertex id",
			endpoint: &gremlingo.Edge{},
			wantErr: "endpoint of type *gremlingo.Edge" +
				" is not a GSM vertex and cannot be a vertex id" + endpointByValueNotVertexHint,
		},
		{
			name:     "gremlin-go traversal is not a vertex id",
			endpoint: gremlingo.T__.V(),
			wantErr: "endpoint of type *gremlingo.GraphTraversal" +
				" is not a GSM vertex and cannot be a vertex id" + endpointByValueNotVertexHint,
		},
		{
			name:     "time.Time is not a vertex id",
			endpoint: time.Time{},
			wantErr: "endpoint of type time.Time" +
				" is not a GSM vertex and cannot be a vertex id" + endpointByValueNotVertexHint,
		},
		{
			name:     "non-vertex struct",
			endpoint: endpointByValueNotVertex{Name: "x"},
			wantErr: "endpoint of type driver_test.endpointByValueNotVertex" +
				" is not a GSM vertex and cannot be a vertex id" + endpointByValueNotVertexHint,
		},
		{
			name:     "pointer to non-vertex struct",
			endpoint: &endpointByValueNotVertex{Name: "x"},
			wantErr: "endpoint of type *driver_test.endpointByValueNotVertex" +
				" is not a GSM vertex and cannot be a vertex id" + endpointByValueNotVertexHint,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			id, err := resolveEndpointByValue(t, test.endpoint)
			if test.wantErr != "" {
				if err == nil || err.Error() != test.wantErr {
					t.Fatalf("error = %v, want %q (id = %#v)", err, test.wantErr, id)
				}
				if id != nil {
					t.Fatalf("id = %#v, want nil with an error", id)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if id != test.wantID {
				t.Fatalf("id = %#v (%T), want %#v (%T)", id, id, test.wantID, test.wantID)
			}
		})
	}
}

func TestEdgeQueryEndpointByValue(t *testing.T) {
	t.Parallel()
	person := endpointByValuePersonWithID("p-1")
	topic := endpointByValueTopic{ID: "t-1", Title: "go"}
	stringID := "p-1"

	type buildFunc func(q *driver.Query[endpointByValueFollows]) *driver.Query[endpointByValueFollows]

	tests := []struct {
		name      string
		byValue   buildFunc
		byPointer buildFunc
		want      string
	}{
		{
			name: "from",
			byValue: func(q *driver.Query[endpointByValueFollows]) *driver.Query[endpointByValueFollows] {
				return q.From(person)
			},
			byPointer: func(q *driver.Query[endpointByValueFollows]) *driver.Query[endpointByValueFollows] {
				return q.From(&person)
			},
			want: "g.V('p-1').outE().hasLabel('endpoint_by_value_follows')",
		},
		{
			name: "from raw string id",
			byValue: func(q *driver.Query[endpointByValueFollows]) *driver.Query[endpointByValueFollows] {
				return q.From(stringID)
			},
			byPointer: func(q *driver.Query[endpointByValueFollows]) *driver.Query[endpointByValueFollows] {
				return q.From(&stringID)
			},
			want: "g.V('p-1').outE().hasLabel('endpoint_by_value_follows')",
		},
		{
			name: "to",
			byValue: func(q *driver.Query[endpointByValueFollows]) *driver.Query[endpointByValueFollows] {
				return q.To(topic)
			},
			byPointer: func(q *driver.Query[endpointByValueFollows]) *driver.Query[endpointByValueFollows] {
				return q.To(&topic)
			},
			want: "g.V('t-1').inE().hasLabel('endpoint_by_value_follows')",
		},
		{
			name: "from and to",
			byValue: func(q *driver.Query[endpointByValueFollows]) *driver.Query[endpointByValueFollows] {
				return q.From(person).To(topic)
			},
			byPointer: func(q *driver.Query[endpointByValueFollows]) *driver.Query[endpointByValueFollows] {
				return q.From(&person).To(&topic)
			},
			want: "g.V('p-1').outE().where(inV().hasId('t-1'))" +
				".hasLabel('endpoint_by_value_follows')",
		},
	}

	db := driver.NewOfflineDriverForEndpointByValueTest()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			for form, build := range map[string]buildFunc{
				"by value":   test.byValue,
				"by pointer": test.byPointer,
			} {
				// A query with an error can return a nil traversal. Fail with
				// a clear message instead of a nil dereference.
				traversal := build(driver.Edge[endpointByValueFollows](db)).BuildQuery()
				if traversal == nil {
					t.Fatalf("%s: BuildQuery returned nil", form)
				}
				got, err := driver.TranslateForEndpointByValueTest(traversal)
				if err != nil {
					t.Fatalf("%s: translate: %v", form, err)
				}
				if got != test.want {
					t.Errorf("%s:\n got  %s\n want %s", form, got, test.want)
				}
			}
		})
	}
}

// TestEdgeEndpointErrorsEndpointByValue checks that invalid endpoints fail
// before any request goes to the server, so it runs without a server.
func TestEdgeEndpointErrorsEndpointByValue(t *testing.T) {
	t.Parallel()
	topic := endpointByValueTopic{ID: "t-1"}
	db := driver.NewOfflineDriverForEndpointByValueTest()

	tests := []struct {
		name    string
		run     func() error
		wantErr string
	}{
		{
			name: "create edge from value vertex without id",
			run: func() error {
				return driver.CreateEdge(
					db, &endpointByValueFollows{}, endpointByValuePerson{Name: "a"}, topic,
				)
			},
			wantErr: "create edge from vertex: vertex has no id (was it created?)",
		},
		{
			name: "create edge to non-vertex struct",
			run: func() error {
				return driver.CreateEdge(
					db, &endpointByValueFollows{}, topic, endpointByValueNotVertex{},
				)
			},
			wantErr: "create edge to vertex: endpoint of type" +
				" driver_test.endpointByValueNotVertex is not a GSM vertex and cannot be a vertex id" + endpointByValueNotVertexHint,
		},
		{
			name: "query from typed nil pointer",
			run: func() error {
				_, err := driver.Edge[endpointByValueFollows](db).
					From((*endpointByValuePerson)(nil)).Find()
				return err
			},
			wantErr: "from vertex: endpoint is a nil *driver_test.endpointByValuePerson",
		},
		{
			name: "query from pointer to nil vertex pointer",
			run: func() error {
				var person *endpointByValuePerson
				_, err := driver.Edge[endpointByValueFollows](db).From(&person).Find()
				return err
			},
			wantErr: "from vertex: endpoint is a nil *driver_test.endpointByValuePerson",
		},
		{
			name: "query to pointer to non-vertex struct",
			run: func() error {
				_, err := driver.Edge[endpointByValueFollows](db).
					To(&endpointByValueNotVertex{}).Find()
				return err
			},
			wantErr: "to vertex: endpoint of type *driver_test.endpointByValueNotVertex" +
				" is not a GSM vertex and cannot be a vertex id" + endpointByValueNotVertexHint,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var err error
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("panic: %v", r)
					}
				}()
				err = test.run()
			}()
			if err == nil || err.Error() != test.wantErr {
				t.Fatalf("error = %v, want %q", err, test.wantErr)
			}
		})
	}
}
