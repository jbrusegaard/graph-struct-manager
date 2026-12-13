package driver_test

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
)

type lossyLoadVertex struct {
	I8      int8      `gremlin:"i8"`
	I16     int16     `gremlin:"i16"`
	I32     int32     `gremlin:"i32"`
	I64     int64     `gremlin:"i64"`
	Int     int       `gremlin:"int"`
	U8      uint8     `gremlin:"u8"`
	U16     uint16    `gremlin:"u16"`
	U32     uint32    `gremlin:"u32"`
	U64     uint64    `gremlin:"u64"`
	Uint    uint      `gremlin:"uint"`
	F32     float32   `gremlin:"f32"`
	F64     float64   `gremlin:"f64"`
	Flag    bool      `gremlin:"flag"`
	PtrI8   *int8     `gremlin:"ptrI8"`
	I8s     []int8    `gremlin:"i8s"`
	PtrI32s []*int32  `gremlin:"ptrI32s"`
	Text    string    `gremlin:"text"`
	Floats  []float32 `gremlin:"floats"`
}

func lossyLoadResult(data map[any]any) *gremlingo.Result {
	return &gremlingo.Result{Data: data}
}

// The existing exported functions keep their behaviour: no error for a value
// that does not fit, and only top-level narrowed entries. The conversion of
// 300 into int8 wraps to 44.
func TestLossyLoadExportedFunctionsKeepBehaviour(t *testing.T) {
	t.Parallel()
	data := map[any]any{
		"i8":   int64(300),
		"text": []any{"a", "b"},
	}
	var v lossyLoadVertex
	narrowed, err := driver.UnloadGremlinResultIntoStructReportingNarrowed(
		&v, lossyLoadResult(data),
	)
	if err != nil {
		t.Fatalf("unload returned error: %v", err)
	}
	want := []driver.NarrowedProperty{{Property: "text", Field: "Text", Discarded: 1}}
	if !slices.Equal(narrowed, want) {
		t.Errorf("narrowed = %+v, want %+v", narrowed, want)
	}
	if v.I8 != 44 || v.Text != "a" {
		t.Errorf("I8 = %d, Text = %q, want 44 and \"a\"", v.I8, v.Text)
	}
	var plain lossyLoadVertex
	if plainErr := driver.UnloadGremlinResultIntoStruct(
		&plain,
		lossyLoadResult(data),
	); plainErr != nil {
		t.Fatalf("unload returned error: %v", plainErr)
	}
	if plain.I8 != 44 {
		t.Errorf("I8 = %d, want 44", plain.I8)
	}
}

type lossyLoadFailingValue struct{}

var errLossyLoadDeserialize = errors.New("bad stored value")

func (*lossyLoadFailingValue) DeserializeGremlinValue(any) error {
	return errLossyLoadDeserialize
}

type lossyLoadRelated struct {
	Age    int8                  `gremlin:"age"`
	Name   string                `gremlin:"name"`
	Broken lossyLoadFailingValue `gremlin:"broken"`
}

type lossyLoadOwner struct {
	Name    string             `gremlin:"name"`
	Best    *lossyLoadRelated  `               gremlinEdge:"best,out"`
	Friends []lossyLoadRelated `               gremlinEdge:"friend,out"`
}

type lossyLoadRecordingLogger struct {
	mu    sync.Mutex
	warns []string
}

func (l *lossyLoadRecordingLogger) Debugf(string, ...any) {}
func (l *lossyLoadRecordingLogger) Infof(string, ...any)  {}
func (l *lossyLoadRecordingLogger) Errorf(string, ...any) {}

func (l *lossyLoadRecordingLogger) Warnf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warns = append(l.warns, fmt.Sprintf(format, args...))
}

// The unload step of Find, Take and ID writes the narrowing warning to the
// driver logger. Problems inside preloaded vertices give no warning.
func TestLossyLoadWarningsReachLogger(t *testing.T) {
	t.Parallel()
	logger := &lossyLoadRecordingLogger{}
	v, err := driver.UnloadAndLogForLossyLoadTest[lossyLoadOwner](logger, map[any]any{
		"name": []any{"a", "b"},
		"Best": []any{map[any]any{"age": "old"}},
		"Friends": []any{
			map[any]any{"broken": "anything"},
		},
	})
	if err != nil {
		t.Fatalf("unload returned error: %v", err)
	}
	if v.Name != "a" {
		t.Errorf("Name = %q, want a", v.Name)
	}
	want := []string{
		`gremlin property "name" holds 2 values for single-valued field lossyLoadOwner.Name; ` +
			"kept the first and discarded 1",
	}
	if !slices.Equal(logger.warns, want) {
		t.Errorf("warnings =\n%q\nwant\n%q", logger.warns, want)
	}
}

type lossyLoadBenchVertex struct {
	Small  int8      `gremlin:"small"`
	Count  int32     `gremlin:"count"`
	Total  int64     `gremlin:"total"`
	Port   uint16    `gremlin:"port"`
	Ratio  float32   `gremlin:"ratio"`
	Whole  int       `gremlin:"whole"`
	Ptr    *int64    `gremlin:"ptr"`
	Ports  []int32   `gremlin:"ports"`
	Scores []float64 `gremlin:"scores"`
}

// BenchmarkLossyLoadNumericFields loads numeric values that all fit, so it
// measures the cost of the success path.
func BenchmarkLossyLoadNumericFields(b *testing.B) {
	result := &gremlingo.Result{Data: map[any]any{
		"small":  int64(5),
		"count":  int64(70000),
		"total":  int32(-3),
		"port":   int64(8182),
		"ratio":  float64(1.5),
		"whole":  float64(8),
		"ptr":    int64(9),
		"ports":  []any{int64(80), int32(443)},
		"scores": []any{float64(1), int32(2)},
	}}
	b.ReportAllocs()
	for b.Loop() {
		var v lossyLoadBenchVertex
		if err := driver.UnloadGremlinResultIntoStruct(&v, result); err != nil {
			b.Fatal(err)
		}
	}
}
