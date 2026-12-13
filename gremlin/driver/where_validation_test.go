package driver_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/comparator"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

type whereValidationTags []string

var errWhereValidationSerialize = errors.New("serialize failed")

// whereValidationFailingValue is a value whose serializer always fails.
type whereValidationFailingValue struct{}

func (whereValidationFailingValue) SerializeGremlinValue() (string, error) {
	return "", errWhereValidationSerialize
}

func (t whereValidationTags) SerializeGremlinValue() (string, error) {
	return strings.Join(t, ","), nil
}

// whereValidationEmail is a named string type. CONTAINS accepts it.
type whereValidationEmail string

type whereValidationUser struct {
	gsmtypes.Vertex

	Name string              `gremlin:"name"`
	Age  int                 `gremlin:"age"`
	Tags whereValidationTags `gremlin:"tags"`
}

func (whereValidationUser) Label() string { return "user" }

// whereValidationLogger records the "Running Query" lines that the debug
// mode writes immediately before a traversal is sent.
type whereValidationLogger struct {
	infoLines []string
}

func (l *whereValidationLogger) Debugf(string, ...any) {}

func (l *whereValidationLogger) Infof(format string, args ...any) {
	l.infoLines = append(l.infoLines, fmt.Sprintf(format, args...))
}

func (l *whereValidationLogger) Warnf(string, ...any) {}

func (l *whereValidationLogger) Errorf(string, ...any) {}

type whereValidationQuery = *driver.Query[whereValidationUser]

func TestWhereValidationTranslation(t *testing.T) {
	tests := []struct {
		name        string
		build       func(db *driver.GremlinDriver) whereValidationQuery
		wantGremlin string
		wantErr     error
		wantErrText string
	}{
		// Positive rows: every supported operator and alias.
		{
			name: "EQ",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("name", comparator.EQ, "x")
			},
			wantGremlin: "g.V().hasLabel('user').has('name','x')",
		},
		{
			name: "eq alias",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("name", "eq", "x")
			},
			wantGremlin: "g.V().hasLabel('user').has('name','x')",
		},
		{
			name: "EQ on id uses hasId",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("id", comparator.EQ, "v1")
			},
			wantGremlin: "g.V().hasLabel('user').hasId('v1')",
		},
		{
			name: "eq alias on id uses hasId",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("id", "eq", "v1")
			},
			wantGremlin: "g.V().hasLabel('user').hasId('v1')",
		},
		{
			name: "NEQ on id uses hasId",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("id", comparator.NEQ, "v1")
			},
			wantGremlin: "g.V().hasLabel('user').hasId(neq('v1'))",
		},
		{
			name: "NEQ",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("age", comparator.NEQ, 5)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',neq(5))",
		},
		{
			name: "neq alias",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("age", "neq", 5)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',neq(5))",
		},
		{
			name: "GT",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("age", comparator.GT, 5)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',gt(5))",
		},
		{
			name: "gt alias",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("age", "gt", 5)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',gt(5))",
		},
		{
			name: "GTE",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("age", comparator.GTE, 5)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',gte(5))",
		},
		{
			name: "gte alias",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("age", "gte", 5)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',gte(5))",
		},
		{
			name: "LT",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("age", comparator.LT, 5)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',lt(5))",
		},
		{
			name: "lt alias",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("age", "lt", 5)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',lt(5))",
		},
		{
			name: "LTE",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("age", comparator.LTE, 5)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',lte(5))",
		},
		{
			name: "lte alias",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("age", "lte", 5)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',lte(5))",
		},
		{
			name: "CONTAINS with a string",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](
					db,
				).Where("name", comparator.CONTAINS, "al")
			},
			wantGremlin: "g.V().hasLabel('user').has('name',containing('al'))",
		},
		{
			name: "CONTAINS with a value that serializes to a string",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					Where("tags", comparator.CONTAINS, whereValidationTags{"a", "b"})
			},
			wantGremlin: "g.V().hasLabel('user').has('tags',containing('a,b'))",
		},
		{
			name: "IN with a slice",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					Where("name", comparator.IN, []string{"a", "b"})
			},
			wantGremlin: "g.V().hasLabel('user').has('name',within(['a','b']))",
		},
		{
			name: "IN with one value",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("name", comparator.IN, "a")
			},
			// The translator writes a list with one item without brackets.
			wantGremlin: "g.V().hasLabel('user').has('name',within('a'))",
		},
		{
			name: "WITHOUT with a slice",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					Where("age", comparator.WITHOUT, []int{1, 2})
			},
			wantGremlin: "g.V().hasLabel('user').has('age',without([1,2]))",
		},
		{
			name: "IN with a pointer to a slice",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				names := []string{"a", "b"}
				return driver.Model[whereValidationUser](db).Where("name", comparator.IN, &names)
			},
			wantGremlin: "g.V().hasLabel('user').has('name',within(['a','b']))",
		},
		{
			name: "WITHOUT with a pointer to a slice",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				ages := []int{1, 2}
				return driver.Model[whereValidationUser](db).Where("age", comparator.WITHOUT, &ages)
			},
			wantGremlin: "g.V().hasLabel('user').has('age',without([1,2]))",
		},
		{
			name: "IN captures the slice when Where is called",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				names := []string{"a", "b"}
				query := driver.Model[whereValidationUser](db).Where("name", comparator.IN, names)
				// A later change to the caller's slice must not change the query.
				names[0] = "z"
				return query
			},
			wantGremlin: "g.V().hasLabel('user').has('name',within(['a','b']))",
		},
		{
			name: "WhereTraversal with a traversal",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					WhereTraversal(gremlingo.T__.Has("name", "x"))
			},
			// The translator writes an anonymous traversal without "__.".
			wantGremlin: "g.V().hasLabel('user').where(has('name','x'))",
		},
		{
			name: "PreQuery with a traversal",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					PreQuery(db.G().V().Has("name", "x")).
					Where("age", comparator.GT, 1)
			},
			wantGremlin: "g.V().has('name','x').hasLabel('user').has('age',gt(1))",
		},
		{
			name: "package-level Where",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Where[whereValidationUser](db, "name", comparator.EQ, "x")
			},
			wantGremlin: "g.V().hasLabel('user').has('name','x')",
		},
		// Negative rows: before the fix, these conditions were dropped and
		// the traversal was g.V().hasLabel('user').
		{
			name: "CONTAINS with an int",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("name", comparator.CONTAINS, 123)
			},
			wantErr:     driver.ErrContainsNotStringWhereValidationForTest,
			wantErrText: `where name: operator "contains": value must be a string, got int`,
		},
		// On main, the next two conditions were dropped.
		{
			name: "CONTAINS with a named string type",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					Where("name", comparator.CONTAINS, whereValidationEmail("al"))
			},
			wantGremlin: "g.V().hasLabel('user').has('name',containing('al'))",
		},
		{
			name: "CONTAINS with a string pointer",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				value := "al"
				return driver.Model[whereValidationUser](db).
					Where("name", comparator.CONTAINS, &value)
			},
			wantGremlin: "g.V().hasLabel('user').has('name',containing('al'))",
		},
		{
			name: "CONTAINS with a nil string pointer",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				var value *string
				return driver.Model[whereValidationUser](db).
					Where("name", comparator.CONTAINS, value)
			},
			wantErr:     driver.ErrContainsNotStringWhereValidationForTest,
			wantErrText: `where name: operator "contains": value must be a string, got a nil *string`,
		},
		{
			name: "CONTAINS with a slice",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					Where("tags", comparator.CONTAINS, []string{"a"})
			},
			wantErr: driver.ErrContainsNotStringWhereValidationForTest,
			wantErrText: `where tags: operator "contains": value must be a string, got []string; ` +
				`to match an element of a slice field, use comparator.EQ`,
		},
		// Before the fix, an empty list gave has('name',) and an untyped nil
		// gave has('name',within(null)).
		{
			name: "IN with an empty slice",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](
					db,
				).Where("name", comparator.IN, []string{})
			},
			wantErr: driver.ErrEmptyValueListWhereValidationForTest,
			wantErrText: `where name: operator "in": value must contain at least one item, ` +
				`got an empty []string; check for an empty list before the query`,
		},
		{
			name: "IN with untyped nil",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("name", comparator.IN, nil)
			},
			wantErr: driver.ErrEmptyValueListWhereValidationForTest,
			wantErrText: `where name: operator "in": value must contain at least one item, ` +
				`got nil; check for an empty list before the query`,
		},
		{
			name: "IN with a nil pointer to a slice",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				var names *[]string
				return driver.Model[whereValidationUser](db).Where("name", comparator.IN, names)
			},
			wantErr:     driver.ErrNilPointerValueWhereValidationForTest,
			wantErrText: `where name: operator "in": value must not be a nil pointer, got a nil *[]string`,
		},
		{
			name: "WITHOUT with a nil pointer to a slice",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				var ages *[]int
				return driver.Model[whereValidationUser](db).Where("age", comparator.WITHOUT, ages)
			},
			wantErr:     driver.ErrNilPointerValueWhereValidationForTest,
			wantErrText: `where age: operator "without": value must not be a nil pointer, got a nil *[]int`,
		},
		{
			name: "value with a failing serializer",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					Where("name", comparator.EQ, whereValidationFailingValue{})
			},
			wantErr: errWhereValidationSerialize,
			wantErrText: "where name: serialize value: " +
				"serialize driver_test.whereValidationFailingValue: serialize failed",
		},
		{
			name: "unknown operator ==",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					Where("name", comparator.Comparator("=="), "x")
			},
			wantErr:     driver.ErrUnsupportedOperatorWhereValidationForTest,
			wantErrText: `where name: operator "==": unsupported operator`,
		},
		{
			name: "unknown operator like",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("name", "like", "x")
			},
			wantErr:     driver.ErrUnsupportedOperatorWhereValidationForTest,
			wantErrText: `where name: operator "like": unsupported operator`,
		},
		{
			name: "package-level Where with unknown operator",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Where[whereValidationUser](db, "name", "like", "x")
			},
			wantErr:     driver.ErrUnsupportedOperatorWhereValidationForTest,
			wantErrText: `where name: operator "like": unsupported operator`,
		},
		{
			name: "first error is kept",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					Where("name", "like", "x").
					Where("age", comparator.CONTAINS, 1)
			},
			wantErr:     driver.ErrUnsupportedOperatorWhereValidationForTest,
			wantErrText: `where name: operator "like": unsupported operator`,
		},
		// Before the fix, a nil WhereTraversal or PreQuery argument was
		// ignored, and the query matched more elements.
		{
			name: "WhereTraversal with nil",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).WhereTraversal(nil)
			},
			wantErr:     driver.ErrNilTraversalWhereValidationForTest,
			wantErrText: "where traversal: traversal is nil",
		},
		{
			name: "PreQuery with nil",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).PreQuery(nil)
			},
			wantErr:     driver.ErrNilTraversalWhereValidationForTest,
			wantErrText: "prequery: traversal is nil",
		},
		{
			name: "PreQuery with BuildQuery of an invalid query",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				inner := driver.Model[whereValidationUser](db).Where("name", "like", "x")
				return driver.Model[whereValidationUser](db).PreQuery(inner.BuildQuery())
			},
			wantErr:     driver.ErrNilTraversalWhereValidationForTest,
			wantErrText: "prequery: traversal is nil",
		},
		// The first builder error is kept, whichever builder sets it.
		{
			name: "first error is kept: Where, then WhereTraversal and PreQuery",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					Where("name", "like", "x").
					WhereTraversal(nil).
					PreQuery(nil)
			},
			wantErr:     driver.ErrUnsupportedOperatorWhereValidationForTest,
			wantErrText: `where name: operator "like": unsupported operator`,
		},
		{
			name: "first error is kept: PreQuery, then Where",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).
					PreQuery(nil).
					Where("name", "like", "x")
			},
			wantErr:     driver.ErrNilTraversalWhereValidationForTest,
			wantErrText: "prequery: traversal is nil",
		},
		{
			name: "first error is kept: From, then PreQuery",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).From("v1").PreQuery(nil)
			},
			// This error has no sentinel, so the row checks only the text.
			wantErrText: "from: only supported on edge queries",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			logger := &whereValidationLogger{}
			db := driver.NewOfflineDriverWhereValidationForTest(logger)
			query := test.build(db)

			if test.wantErrText == "" {
				if err := query.Err(); err != nil {
					t.Fatalf("Err() = %v, want nil", err)
				}
				traversal := query.BuildQuery()
				if traversal == nil {
					t.Fatal("BuildQuery() = nil, want a traversal")
				}
				got, err := driver.TranslateWhereValidationForTest(traversal)
				if err != nil {
					t.Fatalf("translate: %v", err)
				}
				if got != test.wantGremlin {
					t.Errorf("BuildQuery() = %s, want %s", got, test.wantGremlin)
				}
				return
			}

			// A query with an error must not build a traversal of the graph.
			if traversal := query.BuildQuery(); traversal != nil {
				got, _ := driver.TranslateWhereValidationForTest(traversal)
				t.Errorf("BuildQuery() = %s, want nil", got)
			}
			queryErr := query.Err()
			if queryErr == nil {
				t.Fatalf("Err() = nil, want %q", test.wantErrText)
			}
			if test.wantErr != nil && !errors.Is(queryErr, test.wantErr) {
				t.Fatalf("Err() = %v, want errors.Is %v", queryErr, test.wantErr)
			}
			if queryErr.Error() != test.wantErrText {
				t.Errorf("Err() = %q, want %q", queryErr.Error(), test.wantErrText)
			}
			_, findErr := query.Find()
			if findErr == nil || findErr.Error() != test.wantErrText {
				t.Errorf("Find() error = %v, want %q", findErr, test.wantErrText)
			}
		})
	}
}

// runWhereValidationTerminal converts a panic to an error. The offline
// driver panics in gremlin-go when Count sends a traversal without a
// connection.
func runWhereValidationTerminal(
	run func(q whereValidationQuery) error,
	query whereValidationQuery,
) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("panic: %v", recovered)
		}
	}()
	return run(query)
}

// TestWhereValidationTerminalMethods shows that the terminal methods return
// the builder error and do not send a traversal. The offline driver has no
// connection. A sent traversal writes a "Running Query" line, and the method
// returns a gremlin-go error or panics instead.
func TestWhereValidationTerminalMethods(t *testing.T) {
	invalidQueries := []struct {
		name        string
		build       func(db *driver.GremlinDriver) whereValidationQuery
		wantErr     error
		wantErrText string
	}{
		{
			name: "CONTAINS with an int",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("name", comparator.CONTAINS, 123)
			},
			wantErr:     driver.ErrContainsNotStringWhereValidationForTest,
			wantErrText: `where name: operator "contains": value must be a string, got int`,
		},
		{
			name: "WhereTraversal with nil",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).WhereTraversal(nil)
			},
			wantErr:     driver.ErrNilTraversalWhereValidationForTest,
			wantErrText: "where traversal: traversal is nil",
		},
		{
			name: "PreQuery with nil",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).PreQuery(nil)
			},
			wantErr:     driver.ErrNilTraversalWhereValidationForTest,
			wantErrText: "prequery: traversal is nil",
		},
		{
			name: "PreQuery with BuildQuery of an invalid query",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				inner := driver.Model[whereValidationUser](db).Where("name", "like", "x")
				return driver.Model[whereValidationUser](db).PreQuery(inner.BuildQuery())
			},
			wantErr:     driver.ErrNilTraversalWhereValidationForTest,
			wantErrText: "prequery: traversal is nil",
		},
	}

	terminals := []struct {
		name string
		run  func(q whereValidationQuery) error
	}{
		{name: "Delete", run: func(q whereValidationQuery) error { return q.Delete() }},
		{name: "Updates", run: func(q whereValidationQuery) error {
			return q.Updates(map[string]any{"name": "y"})
		}},
		{name: "Count", run: func(q whereValidationQuery) error {
			_, err := q.Count()
			return err
		}},
		{name: "Find", run: func(q whereValidationQuery) error {
			_, err := q.Find()
			return err
		}},
		{name: "Take", run: func(q whereValidationQuery) error {
			_, err := q.Take()
			return err
		}},
		{name: "RemoveProperties", run: func(q whereValidationQuery) error {
			return q.RemoveProperties("name")
		}},
		{name: "ID", run: func(q whereValidationQuery) error {
			_, err := q.ID("v1")
			return err
		}},
	}

	for _, terminal := range terminals {
		for _, invalid := range invalidQueries {
			t.Run(terminal.name+" with "+invalid.name, func(t *testing.T) {
				logger := &whereValidationLogger{}
				db := driver.NewOfflineDriverWhereValidationForTest(logger)
				query := invalid.build(db)

				err := runWhereValidationTerminal(terminal.run, query)
				if !errors.Is(err, invalid.wantErr) {
					t.Fatalf("error = %v, want errors.Is %v", err, invalid.wantErr)
				}
				if err.Error() != invalid.wantErrText {
					t.Errorf("error = %q, want %q", err.Error(), invalid.wantErrText)
				}
				if len(logger.infoLines) != 0 {
					t.Errorf("a traversal was sent: %v", logger.infoLines)
				}
			})
		}

		// Control row: a valid query reaches the send step. This proves that
		// the assertions above can detect a sent traversal.
		t.Run(terminal.name+" with valid Where", func(t *testing.T) {
			logger := &whereValidationLogger{}
			db := driver.NewOfflineDriverWhereValidationForTest(logger)
			query := driver.Model[whereValidationUser](db).Where("name", comparator.CONTAINS, "x")

			err := runWhereValidationTerminal(terminal.run, query)
			if err == nil {
				t.Fatal("expected an error from the offline driver, got nil")
			}
			if errors.Is(err, driver.ErrContainsNotStringWhereValidationForTest) {
				t.Fatalf("unexpected validation error: %v", err)
			}
			if len(logger.infoLines) != 1 {
				t.Errorf("sent traversals = %v, want exactly one", logger.infoLines)
			}
		})
	}
}
