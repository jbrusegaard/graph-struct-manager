package driver_test

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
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

// Each row loads one stored value into one field. A value that does not fit
// must leave the field at its zero value and give exactly one skip entry.
// Before the fix, the overflow rows loaded wrapped numbers (5000000000 into
// int32 gave 705032704, 300 into int8 gave 44) and gave no entry. A float with
// a fraction truncates, as before, and gives no entry.
func TestLossyLoadNumericFit(t *testing.T) {
	t.Parallel()

	type skip struct {
		stored string
		reason string
	}
	cases := []struct {
		name     string
		property string
		field    string
		stored   any
		want     any
		skip     *skip
	}{
		// Confirmed cases from the bug report.
		{
			"Int64OverflowsInt32", "i32", "I32", int64(5000000000), int32(0),
			&skip{"int64", "value 5000000000 overflows int32"},
		},
		{
			"Int64OverflowsInt8", "i8", "I8", int64(300), int8(0),
			&skip{"int64", "value 300 overflows int8"},
		},
		{
			"StringIntoInt32", "i32", "I32", "42", int32(0),
			&skip{"string", "cannot convert string \"42\" to int32"},
		},
		{
			"StringIntoBool", "flag", "Flag", "yes", false,
			&skip{"string", "cannot convert string \"yes\" to bool"},
		},

		// The reason shows the stored value, shortened to 64 runes.
		{
			"BoolIntoInt32", "i32", "I32", true, int32(0),
			&skip{"bool", "cannot convert bool true to int32"},
		},
		{
			"LongStringIsShortened", "i32", "I32", strings.Repeat("é", 70), int32(0),
			&skip{
				"string",
				`cannot convert string "` + strings.Repeat("é", 64) + `"... to int32`,
			},
		},
		{
			"StringOf64RunesIsNotShortened", "i32", "I32", strings.Repeat("é", 64), int32(0),
			&skip{
				"string",
				`cannot convert string "` + strings.Repeat("é", 64) + `" to int32`,
			},
		},
		{
			"QuoteInString", "i32", "I32", `a"b`, int32(0),
			&skip{"string", `cannot convert string "a\"b" to int32`},
		},
		{
			"MapShowsTypeOnly", "i32", "I32",
			map[string]any{"k": 1},
			int32(0),
			&skip{"map[string]interface {}", "cannot convert map[string]interface {} to int32"},
		},

		// Signed integer boundaries.
		{"Int8Max", "i8", "I8", int64(math.MaxInt8), int8(math.MaxInt8), nil},
		{
			"Int8MaxPlusOne", "i8", "I8", int64(math.MaxInt8 + 1), int8(0),
			&skip{"int64", "value 128 overflows int8"},
		},
		{"Int8Min", "i8", "I8", int64(math.MinInt8), int8(math.MinInt8), nil},
		{
			"Int8MinMinusOne", "i8", "I8", int64(math.MinInt8 - 1), int8(0),
			&skip{"int64", "value -129 overflows int8"},
		},
		{"Int16Max", "i16", "I16", int32(math.MaxInt16), int16(math.MaxInt16), nil},
		{
			"Int16MaxPlusOne", "i16", "I16", int32(math.MaxInt16 + 1), int16(0),
			&skip{"int32", "value 32768 overflows int16"},
		},
		{"Int16Min", "i16", "I16", int32(math.MinInt16), int16(math.MinInt16), nil},
		{
			"Int16MinMinusOne", "i16", "I16", int32(math.MinInt16 - 1), int16(0),
			&skip{"int32", "value -32769 overflows int16"},
		},
		{"Int32Max", "i32", "I32", int64(math.MaxInt32), int32(math.MaxInt32), nil},
		{
			"Int32MaxPlusOne", "i32", "I32", int64(math.MaxInt32 + 1), int32(0),
			&skip{"int64", "value 2147483648 overflows int32"},
		},
		{"Int32Min", "i32", "I32", int64(math.MinInt32), int32(math.MinInt32), nil},
		{
			"Int32MinMinusOne", "i32", "I32", int64(math.MinInt32 - 1), int32(0),
			&skip{"int64", "value -2147483649 overflows int32"},
		},
		{"Int64MaxFromUint64", "i64", "I64", uint64(math.MaxInt64), int64(math.MaxInt64), nil},
		{
			"Int64MaxPlusOneFromUint64", "i64", "I64", uint64(math.MaxInt64 + 1), int64(0),
			&skip{"uint64", "value 9223372036854775808 overflows int64"},
		},
		{"Int64Min", "i64", "I64", int64(math.MinInt64), int64(math.MinInt64), nil},

		// Unsigned integer boundaries and negative values.
		{"Uint8Max", "u8", "U8", int64(math.MaxUint8), uint8(math.MaxUint8), nil},
		{
			"Uint8MaxPlusOne", "u8", "U8", int64(math.MaxUint8 + 1), uint8(0),
			&skip{"int64", "value 256 overflows uint8"},
		},
		{
			"Uint8FromNegative", "u8", "U8", int64(-1), uint8(0),
			&skip{"int64", "negative value -1 does not fit uint8"},
		},
		{"Uint16Max", "u16", "U16", int32(math.MaxUint16), uint16(math.MaxUint16), nil},
		{
			"Uint16MaxPlusOne", "u16", "U16", int32(math.MaxUint16 + 1), uint16(0),
			&skip{"int32", "value 65536 overflows uint16"},
		},
		{"Uint32Max", "u32", "U32", int64(math.MaxUint32), uint32(math.MaxUint32), nil},
		{
			"Uint32MaxPlusOne", "u32", "U32", int64(math.MaxUint32 + 1), uint32(0),
			&skip{"int64", "value 4294967296 overflows uint32"},
		},
		{"Uint64Max", "u64", "U64", uint64(math.MaxUint64), uint64(math.MaxUint64), nil},
		{
			"Uint64FromNegative", "u64", "U64", int64(math.MinInt64), uint64(0),
			&skip{"int64", "negative value -9223372036854775808 does not fit uint64"},
		},
		{"UintFromZero", "uint", "Uint", int32(0), uint(0), nil},

		// Lossless conversions still load.
		{"Int64FiveIntoInt8", "i8", "I8", int64(5), int8(5), nil},
		{"Int32IntoInt64", "i64", "I64", int32(-7), int64(-7), nil},
		{"Uint64IntoUint8", "u8", "U8", uint64(9), uint8(9), nil},
		{"Int64IntoFloat64", "f64", "F64", int64(3), float64(3), nil},

		// Float into integer.
		{"WholeFloatIntoInt", "int", "Int", float64(8.0), 8, nil},
		{"WholeFloat32IntoInt", "int", "Int", float32(2), 2, nil},
		{"NegativeWholeFloatIntoInt8", "i8", "I8", float64(-128), int8(-128), nil},
		{"Int64MinAsFloat", "i64", "I64", float64(math.MinInt64), int64(math.MinInt64), nil},
		{"FractionTruncatesIntoInt", "int", "Int", float64(8.5), 8, nil},
		{"NegativeFractionTruncatesIntoInt", "int", "Int", float64(-8.5), -8, nil},
		{"FractionBelowInt8Max", "i8", "I8", float64(127.9), int8(127), nil},
		{
			"FractionAboveInt8Max", "i8", "I8", float64(128.5), int8(0),
			&skip{"float64", "value 128.5 overflows int8"},
		},
		{"FractionAboveInt8Min", "i8", "I8", float64(-128.9), int8(-128), nil},
		{
			"FractionBelowInt8Min", "i8", "I8", float64(-129.5), int8(0),
			&skip{"float64", "value -129.5 overflows int8"},
		},
		{
			"NaNIntoInt", "int", "Int", math.NaN(), 0,
			&skip{"float64", "value NaN is not a finite number for int"},
		},
		{
			"InfIntoInt", "int", "Int", math.Inf(1), 0,
			&skip{"float64", "value +Inf is not a finite number for int"},
		},
		{
			"FloatOverflowsInt8", "i8", "I8", float64(200), int8(0),
			&skip{"float64", "value 200 overflows int8"},
		},
		{
			"FloatOverflowsInt64", "i64", "I64", float64(1 << 63), int64(0),
			&skip{"float64", "value 9.223372036854776e+18 overflows int64"},
		},
		{
			"LargestFloatBelowInt64Max", "i64", "I64", float64(1<<63 - 1024),
			int64(1<<63 - 1024), nil,
		},
		{
			"FloatBelowInt64Min", "i64", "I64", float64(-(1 << 63) - 2048), int64(0),
			&skip{"float64", "value -9.223372036854778e+18 overflows int64"},
		},
		{"WholeFloatIntoUint8", "u8", "U8", float64(255), uint8(255), nil},
		{
			"NegativeFloatIntoUint", "uint", "Uint", float64(-1), uint(0),
			&skip{"float64", "negative value -1 does not fit uint"},
		},
		{"FractionTruncatesIntoUint", "uint", "Uint", float64(0.5), uint(0), nil},
		{"NegativeFractionTruncatesToZero", "uint", "Uint", float64(-0.5), uint(0), nil},
		{
			"NegativeFractionBelowZeroIntoUint", "uint", "Uint", float64(-1.5), uint(0),
			&skip{"float64", "negative value -1.5 does not fit uint"},
		},
		{
			"FloatOverflowsUint64", "u64", "U64", float64(1 << 64), uint64(0),
			&skip{"float64", "value 1.8446744073709552e+19 overflows uint64"},
		},
		{
			"LargestFloatBelowUint64Max", "u64", "U64", float64(1<<64 - 2048),
			uint64(1<<64 - 2048), nil,
		},

		// Float into float32.
		{"Float64IntoFloat32", "f32", "F32", float64(3.5), float32(3.5), nil},
		{
			"Float32MaxIntoFloat32",
			"f32",
			"F32",
			float64(math.MaxFloat32),
			float32(math.MaxFloat32),
			nil,
		},
		{
			"Float64OverflowsFloat32", "f32", "F32", float64(1e39), float32(0),
			&skip{"float64", "value 1e+39 overflows float32"},
		},

		// These conversions change the value but are not refused.
		{"Float64RoundsIntoFloat32", "f32", "F32", float64(0.1), float32(0.1), nil},
		{"Float64UnderflowsToZero", "f32", "F32", float64(1e-50), float32(0), nil},
		{"Int64AboveTwoPow53IntoFloat64", "f64", "F64", int64(1<<53 + 1), float64(1 << 53), nil},

		// Pointer fields stay nil.
		{
			"PointerFieldOverflow", "ptrI8", "PtrI8", int64(300), (*int8)(nil),
			&skip{"int64", "value 300 overflows int8"},
		},
		{"PointerFieldFits", "ptrI8", "PtrI8", int64(-3), new(int8(-3)), nil},

		// Slice elements.
		{
			"SliceElementsSkipped", "i8s", "I8s",
			[]any{int64(1), int64(300), "x", nil, int64(-128)},
			[]int8{1, 0, 0, 0, -128},
			&skip{
				"list",
				"element 1: value 300 overflows int8; element 2: cannot convert string \"x\" to int8",
			},
		},
		{
			"PointerSliceElementSkipped", "ptrI32s", "PtrI32s",
			[]any{int64(5000000000), int32(7)},
			[]*int32{nil, new(int32(7))},
			&skip{"list", "element 0: value 5000000000 overflows int32"},
		},
		{
			"FloatSliceElementSkipped", "floats", "Floats",
			[]any{float64(1.5), float64(-1e39)},
			[]float32{1.5, 0},
			&skip{"list", "element 1: value -1e+39 overflows float32"},
		},
		{"SliceElementsFit", "i8s", "I8s", []any{int64(1), int32(-2)}, []int8{1, -2}, nil},
		{"NilSliceElementNotReported", "i8s", "I8s", []any{nil, int64(4)}, []int8{0, 4}, nil},
		{
			"SingleValueIntoSliceOverflow", "i8s", "I8s", int64(300), []int8(nil),
			&skip{"int64", "value 300 overflows int8"},
		},

		// No value is not a skipped value.
		{"NilValueNotReported", "i8", "I8", nil, int8(0), nil},
		{"EmptyListNotReported", "i8", "I8", []any{}, int8(0), nil},
		{"NumberIntoStringStillFormats", "text", "Text", int64(5000000000), "5000000000", nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var v lossyLoadVertex
			report, err := driver.UnloadReportingForLossyLoadTest(
				&v, map[any]any{tc.property: tc.stored},
			)
			if err != nil {
				t.Fatalf("unload returned error: %v", err)
			}
			got := reflect.ValueOf(v).FieldByName(tc.field).Interface()
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf(
					"%s = %s, want %s",
					tc.field,
					lossyLoadFormat(got),
					lossyLoadFormat(tc.want),
				)
			}
			var want []driver.SkippedPropertyLossyLoad
			if tc.skip != nil {
				want = []driver.SkippedPropertyLossyLoad{{
					Property:   tc.property,
					Field:      tc.field,
					StoredType: tc.skip.stored,
					Reason:     tc.skip.reason,
				}}
			}
			if !slices.Equal(report.Skipped, want) {
				t.Errorf("skipped = %+v, want %+v", report.Skipped, want)
			}
			if len(report.Narrowed) != 0 {
				t.Errorf("narrowed = %+v, want none", report.Narrowed)
			}
		})
	}
}

// lossyLoadFormat prints pointer elements, so that a failure shows the value.
func lossyLoadFormat(v any) string {
	switch typed := v.(type) {
	case *int8:
		if typed != nil {
			return fmt.Sprintf("&%d", *typed)
		}
	case []*int32:
		parts := make([]string, len(typed))
		for i, p := range typed {
			parts[i] = "nil"
			if p != nil {
				parts[i] = fmt.Sprintf("&%d", *p)
			}
		}
		return fmt.Sprint(parts)
	}
	return fmt.Sprintf("%#v", v)
}

// The existing exported functions keep their behaviour: no error for a value
// that does not fit, and only top-level narrowed entries.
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
	if v.I8 != 0 || v.Text != "a" {
		t.Errorf("I8 = %d, Text = %q, want 0 and \"a\"", v.I8, v.Text)
	}
	var plain lossyLoadVertex
	if plainErr := driver.UnloadGremlinResultIntoStruct(
		&plain,
		lossyLoadResult(data),
	); plainErr != nil {
		t.Fatalf("unload returned error: %v", plainErr)
	}
	if plain.I8 != 0 {
		t.Errorf("I8 = %d, want 0", plain.I8)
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

// Preloaded related vertices report their skipped and narrowed properties
// with the edge field as a prefix, and report a dropped related vertex.
func TestLossyLoadPreloadedVertices(t *testing.T) {
	t.Parallel()
	var v lossyLoadOwner
	report, err := driver.UnloadReportingForLossyLoadTest(&v, map[any]any{
		"name": "owner",
		"Best": []any{map[any]any{"age": int64(300), "name": []any{"x", "y"}}},
		"Friends": []any{
			map[any]any{"age": int64(20)},
			map[any]any{"broken": "anything"},
			map[any]any{"age": float64(200)},
		},
	})
	if err != nil {
		t.Fatalf("unload returned error: %v", err)
	}
	if v.Best == nil || v.Best.Age != 0 || v.Best.Name != "x" {
		t.Errorf("Best = %+v, want Age 0 and Name x", v.Best)
	}
	if len(v.Friends) != 2 || v.Friends[0].Age != 20 || v.Friends[1].Age != 0 {
		t.Errorf("Friends = %+v, want ages [20 0]", v.Friends)
	}
	wantSkipped := []driver.SkippedPropertyLossyLoad{
		{
			Property:   "age",
			Field:      "Best.Age",
			StoredType: "int64",
			Reason:     "value 300 overflows int8",
		},
		{
			Property:   "age",
			Field:      "Friends[2].Age",
			StoredType: "float64",
			Reason:     "value 200 overflows int8",
		},
	}
	if !slices.Equal(report.Skipped, wantSkipped) {
		t.Errorf("skipped = %+v, want %+v", report.Skipped, wantSkipped)
	}
	wantNarrowed := []driver.NarrowedProperty{{Property: "name", Field: "Best.Name", Discarded: 1}}
	if !slices.Equal(report.RelatedNarrowed, wantNarrowed) {
		t.Errorf("related narrowed = %+v, want %+v", report.RelatedNarrowed, wantNarrowed)
	}
	if len(report.Narrowed) != 0 {
		t.Errorf("top-level narrowed = %+v, want none", report.Narrowed)
	}
	wantErrors := []string{
		"load related vertex into field Friends[1]: deserialize property \"broken\" " +
			"into field Broken: deserialize into driver_test.lossyLoadFailingValue: bad stored value",
	}
	if !slices.Equal(report.RelatedErrors, wantErrors) {
		t.Errorf("related errors = %q, want %q", report.RelatedErrors, wantErrors)
	}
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

// The unload step of Take and ID writes one warning per affected property to
// the driver logger.
func TestLossyLoadWarningsReachLogger(t *testing.T) {
	t.Parallel()
	logger := &lossyLoadRecordingLogger{}
	v, err := driver.UnloadAndLogForLossyLoadTest[lossyLoadOwner](logger, map[any]any{
		"name": []any{"a", "b"},
		"Best": []any{map[any]any{"age": int64(300)}},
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
		"preloaded vertex for lossyLoadOwner was skipped: load related vertex into field " +
			`Friends[0]: deserialize property "broken" into field Broken: ` +
			"deserialize into driver_test.lossyLoadFailingValue: bad stored value",
		`gremlin property "age" stored as int64 does not fit field lossyLoadOwner.Best.Age ` +
			"and was skipped: value 300 overflows int8" + lossyLoadWritesBack,
	}
	if !slices.Equal(logger.warns, want) {
		t.Errorf("warnings =\n%q\nwant\n%q", logger.warns, want)
	}
}

// A slice with several bad elements gives one warning for the property.
func TestLossyLoadOneWarningPerSliceProperty(t *testing.T) {
	t.Parallel()
	logger := &lossyLoadRecordingLogger{}
	v, err := driver.UnloadAndLogForLossyLoadTest[lossyLoadVertex](logger, map[any]any{
		"i8s": []any{int64(300), int64(2), true},
	})
	if err != nil {
		t.Fatalf("unload returned error: %v", err)
	}
	if !slices.Equal(v.I8s, []int8{0, 2, 0}) {
		t.Errorf("I8s = %v, want [0 2 0]", v.I8s)
	}
	want := []string{
		`gremlin property "i8s" stored as list does not fit field lossyLoadVertex.I8s ` +
			"and was skipped: element 0: value 300 overflows int8; " +
			"element 2: cannot convert bool true to int8" + lossyLoadElementsWriteBack,
	}
	if !slices.Equal(logger.warns, want) {
		t.Errorf("warnings =\n%q\nwant\n%q", logger.warns, want)
	}
}

// A multi-valued property whose first value does not fit a single-valued
// field is still reported as narrowed by the exported function, as before.
// The skip is reported in addition.
func TestLossyLoadNarrowedFirstValueDoesNotFit(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		stored     []any
		wantReason string
	}{
		{"StringFirst", []any{"x", int64(1)}, "cannot convert string \"x\" to int8"},
		{"OverflowFirst", []any{int64(300), int64(1)}, "value 300 overflows int8"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var v lossyLoadVertex
			narrowed, err := driver.UnloadGremlinResultIntoStructReportingNarrowed(
				&v, lossyLoadResult(map[any]any{"i8": tc.stored}),
			)
			if err != nil {
				t.Fatalf("unload returned error: %v", err)
			}
			wantNarrowed := []driver.NarrowedProperty{{Property: "i8", Field: "I8", Discarded: 1}}
			if !slices.Equal(narrowed, wantNarrowed) {
				t.Errorf("narrowed = %+v, want %+v", narrowed, wantNarrowed)
			}
			if v.I8 != 0 {
				t.Errorf("I8 = %d, want 0", v.I8)
			}
			var reported lossyLoadVertex
			report, err := driver.UnloadReportingForLossyLoadTest(
				&reported, map[any]any{"i8": tc.stored},
			)
			if err != nil {
				t.Fatalf("unload returned error: %v", err)
			}
			wantSkipped := []driver.SkippedPropertyLossyLoad{{
				Property:   "i8",
				Field:      "I8",
				StoredType: reflect.TypeOf(tc.stored[0]).String(),
				Reason:     tc.wantReason,
			}}
			if !slices.Equal(report.Skipped, wantSkipped) {
				t.Errorf("skipped = %+v, want %+v", report.Skipped, wantSkipped)
			}
		})
	}
}

type lossyLoadChain struct {
	Name    string            `gremlin:"name"`
	Best    *lossyLoadRelated `               gremlinEdge:"best,out"`
	Friends []lossyLoadChain  `               gremlinEdge:"friend,out"`
}

// A preloaded vertex that does not load is reported with its full field
// path, also when it is nested in another preloaded vertex.
func TestLossyLoadRelatedErrorPaths(t *testing.T) {
	t.Parallel()
	broken := map[any]any{"broken": "anything"}
	cases := []struct {
		name string
		data map[any]any
		want []string
	}{
		{
			"NestedPath",
			map[any]any{"Friends": []any{
				map[any]any{},
				map[any]any{},
				map[any]any{"Friends": []any{
					map[any]any{"Best": []any{broken}},
				}},
			}},
			[]string{
				"load related vertex into field Friends[2].Friends[0].Best: " +
					`deserialize property "broken" into field Broken: ` +
					"deserialize into driver_test.lossyLoadFailingValue: bad stored value",
			},
		},
		{
			"NilEntry",
			map[any]any{"Friends": []any{map[any]any{}, nil}},
			[]string{
				"load related vertex into field Friends[1]: related vertex is <nil>, not a map",
			},
		},
		{
			"NonMapEntry",
			map[any]any{"Best": []any{"text"}},
			[]string{"load related vertex into field Best: related vertex is string, not a map"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var v lossyLoadChain
			report, err := driver.UnloadReportingForLossyLoadTest(&v, tc.data)
			if err != nil {
				t.Fatalf("unload returned error: %v", err)
			}
			if !slices.Equal(report.RelatedErrors, tc.want) {
				t.Errorf("related errors =\n%q\nwant\n%q", report.RelatedErrors, tc.want)
			}
		})
	}
}

// Find logs a skipped value once for each property, field, stored type and
// kind of reason, with the number of rows and the first reason. The
// narrowing warning is logged for each row, as before.
func TestLossyLoadFindAggregatesSkips(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		rows []map[any]any
		want []string
	}{
		{
			"SameReasonInThreeRows",
			[]map[any]any{
				{"i32": "a", "text": []any{"a", "b"}},
				{"i32": "b"},
				{"i32": "c", "text": []any{"c", "d"}},
			},
			[]string{
				`gremlin property "text" holds 2 values for single-valued field ` +
					"lossyLoadVertex.Text; kept the first and discarded 1",
				`gremlin property "text" holds 2 values for single-valued field ` +
					"lossyLoadVertex.Text; kept the first and discarded 1",
				`gremlin property "i32" stored as string does not fit field lossyLoadVertex.I32 ` +
					"and was skipped in 3 rows; first: cannot convert string \"a\" to int32" +
					lossyLoadWritesBack,
			},
		},
		{
			// The stored value is not part of the key, so different values in
			// one column give one warning that shows the first value.
			"DifferentValuesInOneColumn",
			[]map[any]any{
				{"i32": "first"},
				{"i32": "second"},
			},
			[]string{
				`gremlin property "i32" stored as string does not fit field lossyLoadVertex.I32 ` +
					`and was skipped in 2 rows; first: cannot convert string "first" to int32` +
					lossyLoadWritesBack,
			},
		},
		{
			"OverflowWithDifferentValues",
			[]map[any]any{
				{"i32": int64(5000000000)},
				{"i32": int64(6000000000)},
			},
			[]string{
				`gremlin property "i32" stored as int64 does not fit field lossyLoadVertex.I32 ` +
					"and was skipped in 2 rows; first: value 5000000000 overflows int32" +
					lossyLoadWritesBack,
			},
		},
		{
			"DifferentStoredTypesAndOneRow",
			[]map[any]any{
				{"i32": "a", "i8s": []any{true}},
				{"i32": true},
			},
			[]string{
				`gremlin property "i32" stored as string does not fit field lossyLoadVertex.I32 ` +
					"and was skipped: cannot convert string \"a\" to int32" + lossyLoadWritesBack,
				`gremlin property "i8s" stored as list does not fit field ` +
					"lossyLoadVertex.I8s and was skipped: element 0: cannot convert bool true to int8" +
					lossyLoadElementsWriteBack,
				`gremlin property "i32" stored as bool does not fit field lossyLoadVertex.I32 ` +
					"and was skipped: cannot convert bool true to int32" + lossyLoadWritesBack,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			logger := &lossyLoadRecordingLogger{}
			rows, err := driver.FindRowsForLossyLoadTest[lossyLoadVertex](logger, tc.rows)
			if err != nil {
				t.Fatalf("find returned error: %v", err)
			}
			if len(rows) != len(tc.rows) {
				t.Errorf("got %d rows, want %d", len(rows), len(tc.rows))
			}
			if !slices.Equal(logger.warns, tc.want) {
				t.Errorf("warnings =\n%q\nwant\n%q", logger.warns, tc.want)
			}
		})
	}
}

// Find names the vertex of each row in the warning. The aggregated warning
// names the vertex of the first affected row.
func TestLossyLoadFindNamesElement(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		rows []map[any]any
		want []string
	}{
		{
			"FirstAffectedVertex",
			[]map[any]any{
				{"id": int64(6), "count": int64(1)},
				{"id": int64(7), "count": "abc"},
				{"id": int64(8), "count": "def"},
			},
			[]string{
				`gremlin property "count" stored as string does not fit field ` +
					"lossyLoadIDVertex.Count and was skipped in 2 rows; " +
					"first: vertex 7: cannot convert string \"abc\" to int32" + lossyLoadWritesBack,
			},
		},
		{
			"OneRow",
			[]map[any]any{
				{"id": int64(9), "count": "abc"},
				{"id": int64(10), "Best": []any{"text"}},
			},
			[]string{
				"preloaded vertex for lossyLoadIDVertex (vertex 10) was skipped: " +
					"load related vertex into field Best: related vertex is string, not a map",
				`gremlin property "count" stored as string does not fit field ` +
					"lossyLoadIDVertex.Count of vertex 9 and was skipped: " +
					"cannot convert string \"abc\" to int32" + lossyLoadWritesBack,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			logger := &lossyLoadRecordingLogger{}
			rows, err := driver.FindRowsForLossyLoadTest[lossyLoadIDVertex](logger, tc.rows)
			if err != nil {
				t.Fatalf("find returned error: %v", err)
			}
			if len(rows) != len(tc.rows) {
				t.Errorf("got %d rows, want %d", len(rows), len(tc.rows))
			}
			if !slices.Equal(logger.warns, tc.want) {
				t.Errorf("warnings =\n%q\nwant\n%q", logger.warns, tc.want)
			}
		})
	}
}

// Expected endings of a skip warning. They tell what a later Save does and
// what the user can change.
const (
	lossyLoadWritesBack = "; the field keeps its zero value and a later Save writes it back; " +
		"change the field type, or use a pointer or omitempty field"
	lossyLoadElementsWriteBack = "; the elements keep their zero value and a later Save " +
		"writes them back; change the element type"
	lossyLoadLeftOut = "; Save leaves the field out, so the stored value stays"
)

type lossyLoadIDVertex struct {
	gsmtypes.Vertex
	Count int32             `gremlin:"count"`
	Opt   int32             `gremlin:"opt,omitempty"`
	Ptr   *int32            `gremlin:"ptr"`
	Tags  []int32           `gremlin:"tags"`
	Best  *lossyLoadRelated `                        gremlinEdge:"best,out"`
}

type lossyLoadIDEdge struct {
	gsmtypes.Edge
	Weight int32 `gremlin:"weight"`
}

// Take and ID name the loaded vertex or edge in the warning, and tell what a
// later Save does with the skipped field.
func TestLossyLoadWarningTextTakeAndID(t *testing.T) {
	t.Parallel()
	vertex := func(data map[any]any) func(*lossyLoadRecordingLogger) error {
		return func(logger *lossyLoadRecordingLogger) error {
			_, err := driver.UnloadAndLogForLossyLoadTest[lossyLoadIDVertex](logger, data)
			return err
		}
	}
	cases := []struct {
		name string
		run  func(*lossyLoadRecordingLogger) error
		want string
	}{
		{
			"VertexID",
			vertex(map[any]any{"id": int64(7), "count": "abc"}),
			`gremlin property "count" stored as string does not fit field ` +
				"lossyLoadIDVertex.Count of vertex 7 and was skipped: " +
				"cannot convert string \"abc\" to int32" + lossyLoadWritesBack,
		},
		{
			"EdgeID",
			func(logger *lossyLoadRecordingLogger) error {
				_, err := driver.UnloadAndLogForLossyLoadTest[lossyLoadIDEdge](
					logger, map[any]any{"id": "e-9", "weight": "heavy"},
				)
				return err
			},
			`gremlin property "weight" stored as string does not fit field ` +
				"lossyLoadIDEdge.Weight of edge e-9 and was skipped: " +
				"cannot convert string \"heavy\" to int32" + lossyLoadWritesBack,
		},
		{
			"NoID",
			vertex(map[any]any{"count": "abc"}),
			`gremlin property "count" stored as string does not fit field ` +
				"lossyLoadIDVertex.Count and was skipped: " +
				"cannot convert string \"abc\" to int32" + lossyLoadWritesBack,
		},
		{
			"PointerField",
			vertex(map[any]any{"id": int64(7), "ptr": "abc"}),
			`gremlin property "ptr" stored as string does not fit field ` +
				"lossyLoadIDVertex.Ptr of vertex 7 and was skipped: " +
				"cannot convert string \"abc\" to int32" + lossyLoadLeftOut,
		},
		{
			"OmitemptyField",
			vertex(map[any]any{"id": int64(7), "opt": "abc"}),
			`gremlin property "opt" stored as string does not fit field ` +
				"lossyLoadIDVertex.Opt of vertex 7 and was skipped: " +
				"cannot convert string \"abc\" to int32" + lossyLoadLeftOut,
		},
		{
			"ListElement",
			vertex(map[any]any{"id": int64(7), "tags": []any{int64(1), "x"}}),
			`gremlin property "tags" stored as list does not fit field ` +
				"lossyLoadIDVertex.Tags of vertex 7 and was skipped: " +
				"element 1: cannot convert string \"x\" to int32" + lossyLoadElementsWriteBack,
		},
		{
			"RelatedVertex",
			vertex(map[any]any{"id": int64(7), "Best": []any{"text"}}),
			"preloaded vertex for lossyLoadIDVertex (vertex 7) was skipped: " +
				"load related vertex into field Best: related vertex is string, not a map",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			logger := &lossyLoadRecordingLogger{}
			if err := tc.run(logger); err != nil {
				t.Fatalf("unload returned error: %v", err)
			}
			want := []string{tc.want}
			if !slices.Equal(logger.warns, want) {
				t.Errorf("warnings =\n%q\nwant\n%q", logger.warns, want)
			}
		})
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
