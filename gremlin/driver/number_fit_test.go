package driver_test

import (
	"math"
	"reflect"
	"testing"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	"github.com/jbrusegaard/graph-struct-manager/gremlin/driver"
	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
)

type numberFitFields struct {
	I8    int8      `gremlin:"i8"`
	I16   int16     `gremlin:"i16"`
	I32   int32     `gremlin:"i32"`
	I64   int64     `gremlin:"i64"`
	Int   int       `gremlin:"int"`
	U8    uint8     `gremlin:"u8"`
	U16   uint16    `gremlin:"u16"`
	U32   uint32    `gremlin:"u32"`
	U64   uint64    `gremlin:"u64"`
	Uint  uint      `gremlin:"uint"`
	F32   float32   `gremlin:"f32"`
	F64   float64   `gremlin:"f64"`
	PtrI8 *int8     `gremlin:"ptr_i8"`
	I8s   []int8    `gremlin:"i8s"`
	F32s  []float32 `gremlin:"f32s"`
	Text  string    `gremlin:"text"`
}

// TestNumberFit loads one stored number into one field. A number that is out
// of range must leave the zero value. On main it loaded as another number:
// 5000000000 into int32 gave 705032704, and 300 into int8 gave 44.
func TestNumberFit(t *testing.T) {
	t.Parallel()
	const (
		twoPow53 = 1 << 53
		twoPow63 = 1 << 63
		twoPow64 = 1 << 64
	)
	tests := []struct {
		name     string
		property string
		field    string
		stored   any
		want     any
	}{
		{"int8 max", "i8", "I8", int64(127), int8(127)},
		{"int8 above max", "i8", "I8", int64(128), int8(0)},
		{"int8 min", "i8", "I8", int64(-128), int8(-128)},
		{"int8 below min", "i8", "I8", int64(-129), int8(0)},
		{"int16 max", "i16", "I16", int32(32767), int16(32767)},
		{"int16 above max", "i16", "I16", int32(32768), int16(0)},
		{"int16 below min", "i16", "I16", int32(-32769), int16(0)},
		{"int32 max", "i32", "I32", int64(2147483647), int32(2147483647)},
		{"int32 above max", "i32", "I32", int64(5000000000), int32(0)},
		{"int32 below min", "i32", "I32", int64(-2147483649), int32(0)},
		{"int64 min", "i64", "I64", int64(math.MinInt64), int64(math.MinInt64)},
		{"int64 max from uint64", "i64", "I64", uint64(twoPow63 - 1), int64(twoPow63 - 1)},
		{"int64 above max from uint64", "i64", "I64", uint64(twoPow63), int64(0)},

		{"uint8 max", "u8", "U8", int64(255), uint8(255)},
		{"uint8 above max", "u8", "U8", int64(256), uint8(0)},
		{"uint8 from uint64", "u8", "U8", uint64(9), uint8(9)},
		{"uint8 above max from uint64", "u8", "U8", uint64(256), uint8(0)},
		{"uint8 from a negative number", "u8", "U8", int64(-1), uint8(0)},
		{"uint16 max", "u16", "U16", int32(65535), uint16(65535)},
		{"uint16 above max", "u16", "U16", int32(65536), uint16(0)},
		{"uint32 max", "u32", "U32", int64(4294967295), uint32(4294967295)},
		{"uint32 above max", "u32", "U32", int64(4294967296), uint32(0)},
		{"uint64 max", "u64", "U64", uint64(math.MaxUint64), uint64(math.MaxUint64)},
		{"uint64 from a negative number", "u64", "U64", int64(math.MinInt64), uint64(0)},

		{"float fraction truncates", "int", "Int", 8.5, 8},
		{"negative float fraction truncates", "int", "Int", -8.5, -8},
		{"float whole part is int8 max", "i8", "I8", 127.9, int8(127)},
		{"float above int8 max", "i8", "I8", 128.5, int8(0)},
		{"float whole part is int8 min", "i8", "I8", -128.9, int8(-128)},
		{"float below int8 min", "i8", "I8", -129.5, int8(0)},
		{"NaN into int", "int", "Int", math.NaN(), 0},
		{"+Inf into int", "int", "Int", math.Inf(1), 0},
		{"-Inf into int", "int", "Int", math.Inf(-1), 0},
		{
			"largest float below 2^63",
			"i64",
			"I64",
			float64(twoPow63 - 1024),
			int64(twoPow63 - 1024),
		},
		{"float 2^63 into int64", "i64", "I64", float64(twoPow63), int64(0)},
		{"float -2^63 into int64", "i64", "I64", float64(-twoPow63), int64(math.MinInt64)},
		{"float below -2^63 into int64", "i64", "I64", float64(-twoPow63 - 2048), int64(0)},
		{"float fraction into uint truncates", "uint", "Uint", 2.5, uint(2)},
		{"float -0.5 into uint truncates to 0", "uint", "Uint", -0.5, uint(0)},
		{"negative float into uint", "uint", "Uint", -1.5, uint(0)},
		{"NaN into uint", "uint", "Uint", math.NaN(), uint(0)},
		{
			"largest float below 2^64",
			"u64",
			"U64",
			float64(twoPow64 - 2048),
			uint64(twoPow64 - 2048),
		},
		{"float 2^64 into uint64", "u64", "U64", float64(twoPow64), uint64(0)},

		{"float32 max", "f32", "F32", float64(math.MaxFloat32), float32(math.MaxFloat32)},
		{"float above float32 max", "f32", "F32", 1e39, float32(0)},
		{"Inf into float32", "f32", "F32", math.Inf(1), float32(math.Inf(1))},
		{"float rounds into float32", "f32", "F32", 0.1, float32(0.1)},
		{"float too small for float32", "f32", "F32", 1e-50, float32(0)},
		{"int above 2^53 rounds", "f64", "F64", int64(twoPow53 + 1), float64(twoPow53)},

		{"pointer field fits", "ptr_i8", "PtrI8", int64(-3), new(int8(-3))},
		{"pointer field above max stays nil", "ptr_i8", "PtrI8", int64(300), (*int8)(nil)},
		{
			"list elements", "i8s", "I8s",
			[]any{int64(1), int64(300), int64(-128)},
			[]int8{1, 0, -128},
		},
		{"float list elements", "f32s", "F32s", []any{1.5, -1e39}, []float32{1.5, 0}},
		{"single value for a list field", "i8s", "I8s", int64(300), []int8(nil)},
		{"number into string", "text", "Text", int64(5000000000), "5000000000"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var fields numberFitFields
			err := driver.UnloadGremlinResultIntoStruct(
				&fields,
				&gremlingo.Result{Data: map[any]any{test.property: test.stored}},
			)
			if err != nil {
				t.Fatalf("unload error = %v", err)
			}
			got := reflect.ValueOf(fields).FieldByName(test.field).Interface()
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("%s = %#v, want %#v", test.field, got, test.want)
			}
		})
	}
}

// numberFitWide and numberFitNarrow are two models of the same label, as
// before and after a field got a smaller type.
type numberFitWide struct {
	gsmtypes.Vertex

	Count int64 `gremlin:"count"`
	Level int64 `gremlin:"level"`
}

func (numberFitWide) Label() string { return "number_fit" }

type numberFitNarrow struct {
	gsmtypes.Vertex

	Count int32 `gremlin:"count"`
	Level int8  `gremlin:"level"`
}

func (numberFitNarrow) Label() string { return "number_fit" }

// TestNumberFitFromServer checks the numbers that a server returns.
func TestNumberFitFromServer(t *testing.T) {
	db := openTestDB(t)
	t.Cleanup(func() { cleanDB(t) })
	wide := numberFitWide{Count: 5000000000, Level: 7}
	if err := driver.Create(db, &wide); err != nil {
		t.Fatal(err)
	}
	narrow, err := driver.Model[numberFitNarrow](db).ID(wide.ID)
	if err != nil {
		t.Fatalf("ID() error = %v", err)
	}
	if narrow.Count != 0 || narrow.Level != 7 {
		t.Errorf("Count = %d, Level = %d, want 0 and 7", narrow.Count, narrow.Level)
	}
}
