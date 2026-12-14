package driver_test

import (
	"errors"
	"testing"

	"github.com/jbrusegaard/graph-struct-manager/comparator"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
)

// TestTransactionMutations checks that each method that changes data obeys
// the transaction it runs in. A committed transaction applies the change.
// A transaction that is rolled back leaves the data as it was.
//
// The data before each transaction is: vertices a and b, and the edge
// "link" from a to b. Each note is "keep".
func TestTransactionMutations(t *testing.T) {
	db := openTestDB(t)

	type fixture struct {
		a, b scopeItem
		link scopeLink
	}
	seed := func(t *testing.T) *fixture {
		t.Helper()
		f := &fixture{
			a:    scopeItem{Name: "a", Note: scopeNoteStart},
			b:    scopeItem{Name: "b", Note: scopeNoteStart},
			link: scopeLink{Name: "link", Note: scopeNoteStart},
		}
		if err := driver.Create(db, &f.a); err != nil {
			t.Fatal(err)
		}
		if err := driver.Create(db, &f.b); err != nil {
			t.Fatal(err)
		}
		if err := driver.CreateEdge(db, &f.link, &f.a, &f.b); err != nil {
			t.Fatal(err)
		}
		return f
	}
	startVertices := map[string]string{"a": scopeNoteStart, "b": scopeNoteStart}
	startEdges := map[string]string{"link": scopeNoteStart}

	tests := []struct {
		name string
		run  func(tx *driver.GremlinDriver, f *fixture) error
		// wantVertices and wantEdges are name -> note after a commit.
		wantVertices map[string]string
		wantEdges    map[string]string
	}{
		{
			name: "Create",
			run: func(tx *driver.GremlinDriver, _ *fixture) error {
				return driver.Create(tx, &scopeItem{Name: "c", Note: scopeNoteStart})
			},
			wantVertices: map[string]string{
				"a": scopeNoteStart, "b": scopeNoteStart, "c": scopeNoteStart,
			},
			wantEdges: startEdges,
		},
		{
			name: "Save of an existing vertex",
			run: func(tx *driver.GremlinDriver, f *fixture) error {
				f.a.Note = "saved"
				return driver.Save(tx, &f.a)
			},
			wantVertices: map[string]string{"a": "saved", "b": scopeNoteStart},
			wantEdges:    startEdges,
		},
		{
			name: "Updates",
			run: func(tx *driver.GremlinDriver, _ *fixture) error {
				return driver.Model[scopeItem](tx).
					Where("name", comparator.EQ, "a").
					Updates(map[string]any{"note": scopeNoteUpdated})
			},
			wantVertices: map[string]string{"a": scopeNoteUpdated, "b": scopeNoteStart},
			wantEdges:    startEdges,
		},
		{
			name: "RemoveProperties",
			run: func(tx *driver.GremlinDriver, _ *fixture) error {
				return driver.Model[scopeItem](tx).
					Where("name", comparator.EQ, "a").
					RemoveProperties("note")
			},
			wantVertices: map[string]string{"a": "", "b": scopeNoteStart},
			wantEdges:    startEdges,
		},
		{
			// The server also removes the edges of a deleted vertex.
			name: "Delete of a vertex",
			run: func(tx *driver.GremlinDriver, _ *fixture) error {
				return driver.Model[scopeItem](tx).Where("name", comparator.EQ, "a").Delete()
			},
			wantVertices: map[string]string{"b": scopeNoteStart},
			wantEdges:    map[string]string{},
		},
		{
			name: "CreateEdge",
			run: func(tx *driver.GremlinDriver, f *fixture) error {
				link := scopeLink{Name: "second", Note: scopeNoteStart}
				return driver.CreateEdge(tx, &link, &f.b, &f.a)
			},
			wantVertices: startVertices,
			wantEdges:    map[string]string{"link": scopeNoteStart, "second": scopeNoteStart},
		},
		{
			name: "SaveEdge of an existing edge",
			run: func(tx *driver.GremlinDriver, f *fixture) error {
				f.link.Note = "saved"
				return driver.SaveEdge(tx, &f.link, &f.a, &f.b)
			},
			wantVertices: startVertices,
			wantEdges:    map[string]string{"link": "saved"},
		},
		{
			name: "Updates of an edge",
			run: func(tx *driver.GremlinDriver, f *fixture) error {
				return driver.Edge[scopeLink](tx).
					From(&f.a).
					Updates(map[string]any{"note": scopeNoteUpdated})
			},
			wantVertices: startVertices,
			wantEdges:    map[string]string{"link": scopeNoteUpdated},
		},
		{
			name: "Delete of an edge",
			run: func(tx *driver.GremlinDriver, f *fixture) error {
				return driver.Edge[scopeLink](tx).From(&f.a).Delete()
			},
			wantVertices: startVertices,
			wantEdges:    map[string]string{},
		},
	}

	errAbort := errors.New("abort the transaction")
	type runner = func(tx *driver.GremlinDriver) error
	finishes := []struct {
		name string
		// do runs fn in a transaction and returns the error of fn.
		do        func(t *testing.T, fn runner) error
		committed bool
	}{
		{
			name: "Transaction commits",
			do: func(t *testing.T, fn runner) error {
				t.Helper()
				return db.Transaction(fn)
			},
			committed: true,
		},
		{
			name: "Transaction rolls back on an error",
			do: func(t *testing.T, fn runner) error {
				t.Helper()
				var fnErr error
				err := db.Transaction(func(tx *driver.GremlinDriver) error {
					if fnErr = fn(tx); fnErr != nil {
						return fnErr
					}
					return errAbort
				})
				if fnErr == nil && !errors.Is(err, errAbort) {
					t.Errorf("Transaction() error = %v, want %v", err, errAbort)
				}
				return fnErr
			},
		},
		{
			name: "Begin and Commit",
			do: func(t *testing.T, fn runner) error {
				t.Helper()
				tx, err := db.Begin()
				if err != nil {
					t.Fatalf("Begin() error = %v", err)
				}
				if fnErr := fn(tx); fnErr != nil {
					_ = tx.Rollback()
					return fnErr
				}
				if err = tx.Commit(); err != nil {
					t.Fatalf("Commit() error = %v", err)
				}
				return nil
			},
			committed: true,
		},
		{
			name: "Begin and Rollback",
			do: func(t *testing.T, fn runner) error {
				t.Helper()
				tx, err := db.Begin()
				if err != nil {
					t.Fatalf("Begin() error = %v", err)
				}
				fnErr := fn(tx)
				if err = tx.Rollback(); err != nil {
					t.Fatalf("Rollback() error = %v", err)
				}
				return fnErr
			},
		},
	}

	for _, test := range tests {
		for _, finish := range finishes {
			t.Run(test.name+"/"+finish.name, func(t *testing.T) {
				t.Cleanup(func() { cleanDB(t) })
				f := seed(t)

				err := finish.do(t, func(tx *driver.GremlinDriver) error { return test.run(tx, f) })
				if err != nil {
					t.Fatalf("%s in the transaction: error = %v", test.name, err)
				}

				wantVertices, wantEdges := startVertices, startEdges
				if finish.committed {
					wantVertices, wantEdges = test.wantVertices, test.wantEdges
				}
				vertices := scopeNotes(
					t, db, func(v scopeItem) (string, string) { return v.Name, v.Note },
				)
				scopeCheck(t, "vertices", vertices, wantVertices)
				edges := scopeNotes(
					t, db, func(e scopeLink) (string, string) { return e.Name, e.Note },
				)
				scopeCheck(t, "edges", edges, wantEdges)
			})
		}
	}
}
