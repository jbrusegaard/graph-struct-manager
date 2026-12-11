package driver_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jbrusegaard/graph-struct-manager/comparator"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

type whereValidationTags []string

func (t whereValidationTags) SerializeGremlinValue() (string, error) {
	return strings.Join(t, ","), nil
}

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
			name: "NEQ on id uses has",
			build: func(db *driver.GremlinDriver) whereValidationQuery {
				return driver.Model[whereValidationUser](db).Where("id", comparator.NEQ, "v1")
			},
			wantGremlin: "g.V().hasLabel('user').has('id',neq('v1'))",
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
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			logger := &whereValidationLogger{}
			db := driver.NewOfflineDriverWhereValidationForTest(logger)
			query := test.build(db)

			if test.wantErr == nil {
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
			if !errors.Is(queryErr, test.wantErr) {
				t.Fatalf("Err() = %v, want errors.Is %v", queryErr, test.wantErr)
			}
			if queryErr.Error() != test.wantErrText {
				t.Errorf("Err() = %q, want %q", queryErr.Error(), test.wantErrText)
			}
			_, findErr := query.Find()
			if !errors.Is(findErr, test.wantErr) {
				t.Fatalf("Find() error = %v, want errors.Is %v", findErr, test.wantErr)
			}
			if findErr.Error() != test.wantErrText {
				t.Errorf("Find() error = %q, want %q", findErr.Error(), test.wantErrText)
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
// the Where error and do not send a traversal. The offline driver has no
// connection. A sent traversal writes a "Running Query" line, and the method
// returns a gremlin-go error or panics instead.
func TestWhereValidationTerminalMethods(t *testing.T) {
	const wantErrText = `where name: operator "contains": value must be a string, got int`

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
		t.Run(terminal.name+" with invalid Where", func(t *testing.T) {
			logger := &whereValidationLogger{}
			db := driver.NewOfflineDriverWhereValidationForTest(logger)
			query := driver.Model[whereValidationUser](db).Where("name", comparator.CONTAINS, 123)

			err := runWhereValidationTerminal(terminal.run, query)
			if !errors.Is(err, driver.ErrContainsNotStringWhereValidationForTest) {
				t.Fatalf("error = %v, want the Where validation error", err)
			}
			if err.Error() != wantErrText {
				t.Errorf("error = %q, want %q", err.Error(), wantErrText)
			}
			if len(logger.infoLines) != 0 {
				t.Errorf("a traversal was sent: %v", logger.infoLines)
			}
		})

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
