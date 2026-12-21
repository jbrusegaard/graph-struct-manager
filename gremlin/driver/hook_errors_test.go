package driver_test

import (
	"errors"
	"testing"

	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

var errHookStop = errors.New("stop")

// hookErrorItem is a vertex and hookErrorLink is an edge. Each hook returns
// errHookStop if failOn is the name of the hook.
type hookErrorItem struct {
	gsmtypes.Vertex

	Name string `gremlin:"name"`
	Note string `gremlin:"note"`

	failOn string
}

func (hookErrorItem) Label() string { return "hook_error_item" }

func (v *hookErrorItem) BeforeCreate(*driver.GremlinDriver) error {
	return hookFail(v.failOn, "BeforeCreate")
}

func (v *hookErrorItem) AfterCreate(*driver.GremlinDriver) error {
	return hookFail(v.failOn, "AfterCreate")
}

func (v *hookErrorItem) BeforeUpdate(*driver.GremlinDriver) error {
	return hookFail(v.failOn, "BeforeUpdate")
}

func (v *hookErrorItem) AfterUpdate(*driver.GremlinDriver) error {
	return hookFail(v.failOn, "AfterUpdate")
}

type hookErrorLink struct {
	gsmtypes.Edge

	Name string `gremlin:"name"`
	Note string `gremlin:"note"`

	failOn string
}

func (hookErrorLink) Label() string { return "hook_error_link" }

func (e *hookErrorLink) BeforeCreate(*driver.GremlinDriver) error {
	return hookFail(e.failOn, "BeforeCreate")
}

func (e *hookErrorLink) AfterCreate(*driver.GremlinDriver) error {
	return hookFail(e.failOn, "AfterCreate")
}

func (e *hookErrorLink) BeforeUpdate(*driver.GremlinDriver) error {
	return hookFail(e.failOn, "BeforeUpdate")
}

func (e *hookErrorLink) AfterUpdate(*driver.GremlinDriver) error {
	return hookFail(e.failOn, "AfterUpdate")
}

func hookFail(failOn, hook string) error {
	if failOn == hook {
		return errHookStop
	}
	return nil
}

// TestHookErrors checks what a hook error does to the write.
//   - A Before hook runs before the write. Its error stops the write.
//   - An After hook runs after the write. Its error does not undo the write,
//     unless the call is in a transaction that is then rolled back.
//
// Each row gives the stored notes (name -> note) after the call. The
// element "old" is in the database before the call, with the note "keep".
func TestHookErrors(t *testing.T) {
	db := openTestDB(t)
	const (
		create = "create"
		save   = "save"
	)
	tests := []struct {
		name          string
		failOn        string
		action        string
		inTransaction bool
		wantErrText   string
		want          map[string]string
	}{
		{
			name: "BeforeCreate stops the create", failOn: "BeforeCreate", action: create,
			wantErrText: "before create hook: stop",
			want:        map[string]string{"old": "keep"},
		},
		{
			name: "AfterCreate does not undo the create", failOn: "AfterCreate", action: create,
			wantErrText: "after create hook: stop",
			want:        map[string]string{"old": "keep", "new": "keep"},
		},
		{
			name: "AfterCreate in a transaction rolls the create back", failOn: "AfterCreate",
			action: create, inTransaction: true,
			wantErrText: "after create hook: stop",
			want:        map[string]string{"old": "keep"},
		},
		{
			name: "BeforeUpdate stops the save", failOn: "BeforeUpdate", action: save,
			wantErrText: "before update hook: stop",
			want:        map[string]string{"old": "keep"},
		},
		{
			name: "AfterUpdate does not undo the save", failOn: "AfterUpdate", action: save,
			wantErrText: "after update hook: stop",
			want:        map[string]string{"old": "saved"},
		},
		{
			name: "AfterUpdate in a transaction rolls the save back", failOn: "AfterUpdate",
			action: save, inTransaction: true,
			wantErrText: "after update hook: stop",
			want:        map[string]string{"old": "keep"},
		},
	}

	// call runs write with db or, for a row in a transaction, with the
	// driver of a transaction.
	call := func(inTransaction bool, write func(db *driver.GremlinDriver) error) error {
		if inTransaction {
			return db.Transaction(write)
		}
		return write(db)
	}
	checkErr := func(t *testing.T, err error, wantText string) {
		t.Helper()
		if !errors.Is(err, errHookStop) {
			t.Fatalf("error = %v, want an error that wraps %v", err, errHookStop)
		}
		if err.Error() != wantText {
			t.Errorf("error = %q, want %q", err, wantText)
		}
	}

	for _, test := range tests {
		t.Run("vertex/"+test.name, func(t *testing.T) {
			t.Cleanup(func() { cleanDB(t) })
			old := hookErrorItem{Name: "old", Note: "keep"}
			if err := driver.Create(db, &old); err != nil {
				t.Fatal(err)
			}

			err := call(test.inTransaction, func(db *driver.GremlinDriver) error {
				if test.action == create {
					return driver.Create(db, &hookErrorItem{
						Name: "new", Note: "keep", failOn: test.failOn,
					})
				}
				old.Note = "saved"
				old.failOn = test.failOn
				return driver.Save(db, &old)
			})
			checkErr(t, err, test.wantErrText)

			got := scopeNotes(
				t,
				db,
				func(v hookErrorItem) (string, string) { return v.Name, v.Note },
			)
			scopeCheck(t, "vertices", got, test.want)
		})

		t.Run("edge/"+test.name, func(t *testing.T) {
			t.Cleanup(func() { cleanDB(t) })
			from := hookErrorItem{Name: "from"}
			to := hookErrorItem{Name: "to"}
			if err := driver.Create(db, &from); err != nil {
				t.Fatal(err)
			}
			if err := driver.Create(db, &to); err != nil {
				t.Fatal(err)
			}
			old := hookErrorLink{Name: "old", Note: "keep"}
			if err := driver.CreateEdge(db, &old, &from, &to); err != nil {
				t.Fatal(err)
			}

			err := call(test.inTransaction, func(db *driver.GremlinDriver) error {
				if test.action == create {
					link := hookErrorLink{Name: "new", Note: "keep", failOn: test.failOn}
					return driver.CreateEdge(db, &link, &from, &to)
				}
				old.Note = "saved"
				old.failOn = test.failOn
				return driver.SaveEdge(db, &old, &from, &to)
			})
			checkErr(t, err, test.wantErrText)

			got := scopeNotes(
				t,
				db,
				func(e hookErrorLink) (string, string) { return e.Name, e.Note },
			)
			scopeCheck(t, "edges", got, test.want)
		})
	}
}
