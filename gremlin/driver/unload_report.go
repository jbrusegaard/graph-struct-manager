package driver

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"unicode/utf8"

	"github.com/jbrusegaard/graph-struct-manager/gsmtypes"
	appLogger "github.com/jbrusegaard/graph-struct-manager/log"
)

// unloadReport collects the properties that an unload changed or dropped
// without an error. The Query read paths log the entries as warnings. A
// warning does not prevent damage: the next Save writes the loaded value,
// for example the zero value of a skipped field, back to the database.
type unloadReport struct {
	// narrowed holds the top-level narrowed properties only.
	// UnloadGremlinResultIntoStructReportingNarrowed returns this list, and
	// it did not include preloaded vertices before.
	narrowed []NarrowedProperty
	// relatedNarrowed holds the narrowed properties of preloaded vertices.
	relatedNarrowed []NarrowedProperty
	// skipped holds the values that did not fit their field, at the top
	// level and in preloaded vertices.
	skipped []skippedProperty
	// relatedErrors holds the preloaded vertices that were dropped because
	// they did not load.
	relatedErrors []relatedError
}

// skippedProperty records a gremlin property value that did not fit its Go
// field. The field keeps its zero value, or its previous value.
type skippedProperty struct {
	Property   string
	Field      string
	StoredType string
	Reason     string
	// kind groups the entries that differ only in the stored value, so
	// that Find can log them once.
	kind fitKind
	// leftOut is true when Save leaves the field out, so that the stored
	// value stays: a nil pointer field or a zero omitempty field.
	leftOut bool
}

// fitKind is the kind of reason in a notFitError.
type fitKind int

const (
	fitNoValue fitKind = iota
	fitCannotConvert
	fitLength
	fitElements
	fitOverflow
	fitNegative
	fitNotFinite
)

// notFitError tells why a stored value does not fit a Go type. It is not
// returned to callers. It only carries the reason into the unloadReport.
type notFitError struct {
	stored reflect.Type
	kind   fitKind
	reason string
}

func (e *notFitError) Error() string {
	return e.reason
}

func newNotFitError(
	stored reflect.Type,
	kind fitKind,
	format string,
	args ...any,
) *notFitError {
	return &notFitError{stored: stored, kind: kind, reason: fmt.Sprintf(format, args...)}
}

// relatedError records a preloaded vertex that did not load. path is the Go
// field path from the top-level struct, for example "Friends[2].Best".
type relatedError struct {
	path string
	err  error
}

func (e relatedError) Error() string {
	return fmt.Sprintf("load related vertex into field %s: %v", e.path, e.err)
}

// recordNarrowed adds a report entry when values were discarded to fit a
// single-valued field.
func (r *unloadReport) recordNarrowed(property, field string, discarded int) {
	if discarded <= 0 {
		return
	}
	r.narrowed = append(r.narrowed, NarrowedProperty{
		Property:  property,
		Field:     field,
		Discarded: discarded,
	})
}

// recordSkipped adds a report entry for skipErr. leftOut tells whether Save
// leaves the field out (see leftOutOfSave).
func (r *unloadReport) recordSkipped(property, field string, skipErr error, leftOut bool) {
	entry := skippedProperty{
		Property: property,
		Field:    field,
		Reason:   skipErr.Error(),
		leftOut:  leftOut,
	}
	if notFit, ok := errors.AsType[*notFitError](skipErr); ok {
		entry.kind = notFit.kind
		entry.StoredType = storedTypeName(notFit.stored)
	}
	r.skipped = append(r.skipped, entry)
}

// leftOutOfSave tells whether structToMap leaves field out, so that Save
// keeps the stored value: a nil pointer field, or a zero omitempty field.
func leftOutOfSave(fieldSchema *fieldSchema, field reflect.Value) bool {
	if field.Kind() == reflect.Pointer && field.IsNil() {
		return true
	}
	return fieldSchema.omitEmpty && field.IsZero()
}

// anyListType is the Go type of a Gremlin list in a result.
var anyListType = reflect.TypeFor[[]any]()

// storedTypeName names the stored type for a warning. A Gremlin list is
// called "list", because "[]interface {}" is a Go detail.
func storedTypeName(stored reflect.Type) string {
	switch stored {
	case nil:
		return ""
	case anyListType:
		return "list"
	default:
		return stored.String()
	}
}

// maxValueRunes limits the stored value in a warning, so that a long string
// cannot flood the log.
const maxValueRunes = 64

// storedDescription names a stored value for a "cannot convert" reason, for
// example `string "abc"` or `bool true`. Like database/sql and strconv, the
// reason shows the value that failed. A value of another kind, for example
// a map, a struct or a list, gives its type only. The text is built only
// when a value is rejected, so a value that loads pays nothing for it.
func storedDescription(src reflect.Value) string {
	switch {
	case src.Kind() == reflect.String:
		text, cut := truncateRunes(src.String())
		quoted := strconv.Quote(text)
		if cut {
			// The mark is outside the quotes, so it is not read as part of
			// the value.
			quoted += "..."
		}
		return src.Type().String() + " " + quoted
	case src.Kind() == reflect.Bool || src.CanInt() || src.CanUint() ||
		src.CanFloat() || src.CanComplex():
		text, cut := truncateRunes(fmt.Sprint(src.Interface()))
		if cut {
			text += "..."
		}
		return src.Type().String() + " " + text
	default:
		return src.Type().String()
	}
}

// truncateRunes cuts text to maxValueRunes runes. The second result is true
// when text was cut.
func truncateRunes(text string) (string, bool) {
	if utf8.RuneCountInString(text) <= maxValueRunes {
		return text, false
	}
	runes := 0
	for index := range text {
		if runes == maxValueRunes {
			return text[:index], true
		}
		runes++
	}
	return text, false
}

// elementLabel names the loaded vertex or edge for a warning, for example
// "vertex 7". It is empty when v has no ID.
func elementLabel(v any) string {
	var kind string
	var id any
	switch element := v.(type) {
	case gsmtypes.VertexType:
		kind, id = "vertex", element.GetVertexID()
	case gsmtypes.EdgeType:
		kind, id = "edge", element.GetEdgeID()
	default:
		return ""
	}
	if id == nil {
		return ""
	}
	return fmt.Sprintf("%s %v", kind, id)
}

// element returns the label of v when report has a warning that names it.
// A report without such a warning returns "" and does not allocate.
func (r *unloadReport) element(v any) string {
	if len(r.skipped) == 0 && len(r.relatedErrors) == 0 {
		return ""
	}
	return elementLabel(v)
}

// recordRelatedError adds a preloaded vertex at path that did not load.
func (r *unloadReport) recordRelatedError(path string, err error) {
	r.relatedErrors = append(r.relatedErrors, relatedError{path: path, err: err})
}

// addRelated moves the report of a preloaded vertex into r. The field paths
// get the prefix path, so that the warning tells which related vertex it is.
func (r *unloadReport) addRelated(path string, related unloadReport) {
	for _, list := range [][]NarrowedProperty{related.narrowed, related.relatedNarrowed} {
		for _, entry := range list {
			entry.Field = path + "." + entry.Field
			r.relatedNarrowed = append(r.relatedNarrowed, entry)
		}
	}
	for _, entry := range related.skipped {
		entry.Field = path + "." + entry.Field
		r.skipped = append(r.skipped, entry)
	}
	for _, entry := range related.relatedErrors {
		entry.path = path + "." + entry.path
		r.relatedErrors = append(r.relatedErrors, entry)
	}
}

// logUnloadReport writes one warning for each entry of report. typeName is
// the name of the struct type that the result was unloaded into, and element
// is the label of the loaded vertex or edge, or "". Take and ID use it,
// because they load one row.
func logUnloadReport(logger appLogger.Logger, typeName, element string, report unloadReport) {
	logRowWarnings(logger, typeName, element, report)
	for _, entry := range report.skipped {
		logSkipped(logger, typeName, element, entry, 1)
	}
}

// logRowWarnings writes the warnings of report that Find writes for each
// row: the narrowed properties and the preloaded vertices that did not load.
// The narrowing warning has the same text and frequency as before.
func logRowWarnings(logger appLogger.Logger, typeName, element string, report unloadReport) {
	for _, list := range [][]NarrowedProperty{report.narrowed, report.relatedNarrowed} {
		for _, property := range list {
			logger.Warnf(
				"gremlin property %q holds %d values for single-valued field %s.%s; "+
					"kept the first and discarded %d",
				property.Property,
				property.Discarded+1,
				typeName,
				property.Field,
				property.Discarded,
			)
		}
	}
	owner := typeName
	if element != "" {
		owner += " (" + element + ")"
	}
	for _, err := range report.relatedErrors {
		logger.Warnf("preloaded vertex for %s was skipped: %v", owner, err)
	}
}

// skipConsequence tells what happens to a skipped value on the next Save,
// and what the user can do.
func skipConsequence(entry skippedProperty) string {
	switch {
	case entry.leftOut:
		return "Save leaves the field out, so the stored value stays"
	case entry.kind == fitElements:
		return "the elements keep their zero value and a later Save writes them back; " +
			"change the element type"
	default:
		return "the field keeps its zero value and a later Save writes it back; " +
			"change the field type, or use a pointer or omitempty field"
	}
}

// logSkipped writes the warning for a skipped value. rows is the number of
// rows that skipped a value like entry. entry is the first of them, and
// element is the label of its vertex or edge, or "".
func logSkipped(
	logger appLogger.Logger,
	typeName, element string,
	entry skippedProperty,
	rows int,
) {
	if rows == 1 {
		of := ""
		if element != "" {
			of = " of " + element
		}
		logger.Warnf(
			"gremlin property %q stored as %s does not fit field %s.%s%s and was skipped: %s; %s",
			entry.Property, entry.StoredType, typeName, entry.Field, of, entry.Reason,
			skipConsequence(entry),
		)
		return
	}
	first := entry.Reason
	if element != "" {
		first = element + ": " + first
	}
	logger.Warnf(
		"gremlin property %q stored as %s does not fit field %s.%s and was skipped "+
			"in %d rows; first: %s; %s",
		entry.Property, entry.StoredType, typeName, entry.Field, rows, first,
		skipConsequence(entry),
	)
}

// skipKey groups the skipped values that differ only in the stored value.
type skipKey struct {
	property   string
	field      string
	storedType string
	kind       fitKind
}

// skipCount is the first skipped value of a skipKey, the label of its vertex
// or edge, and the number of rows.
type skipCount struct {
	first   skippedProperty
	element string
	rows    int
}

// skipSummary counts the skipped values across the rows of one Find call.
// A column that does not fit in 1000 rows then gives one warning, not 1000.
type skipSummary struct {
	// order keeps the keys in the order of first appearance, so that the
	// log order is stable.
	order  []skipKey
	counts map[skipKey]*skipCount
}

// add counts the skipped values of one row. element is the label of the
// vertex or edge of the row.
func (s *skipSummary) add(entries []skippedProperty, element string) {
	for _, entry := range entries {
		key := skipKey{
			property:   entry.Property,
			field:      entry.Field,
			storedType: entry.StoredType,
			kind:       entry.kind,
		}
		if count, ok := s.counts[key]; ok {
			count.rows++
			continue
		}
		if s.counts == nil {
			s.counts = make(map[skipKey]*skipCount)
		}
		s.counts[key] = &skipCount{first: entry, element: element, rows: 1}
		s.order = append(s.order, key)
	}
}

func (s *skipSummary) log(logger appLogger.Logger, typeName string) {
	for _, key := range s.order {
		count := s.counts[key]
		logSkipped(logger, typeName, count.element, count.first, count.rows)
	}
}

// Float bounds of the int64 and uint64 ranges. All are powers of two, so
// they are exact as float64. A float below minInt64Float or at or above
// maxInt64Float does not fit int64.
const (
	minInt64Float  = math.MinInt64
	maxInt64Float  = math.MaxInt64 + 1
	maxUint64Float = math.MaxUint64 + 1
)

// checkNumericFit returns a *notFitError when a numeric conversion of src to
// t would load a number that has no relation to the stored value.
// reflect.Value.Convert follows the Go conversion rules and gives no error.
// These conversions are refused:
//
//   - an integer that is out of range for the target width (overflow or
//     underflow)
//   - a negative number into an unsigned type
//   - a float that is NaN or Inf into an integer type
//   - a float whose whole part is out of range for the integer type
//   - a float64 that is out of range for float32
//
// Other conversions load as before, also when they change the value:
//
//   - a float with a fraction into an integer type truncates toward zero
//     (8.5 loads as 8, -0.5 loads as 0 into an unsigned type)
//   - an integer above 2^53 into float64 rounds to the nearest float
//   - a float64 into float32 rounds (0.1), or becomes zero when it is too
//     small for float32 (1e-50)
//
// Values of other kinds always fit.
func checkNumericFit(src reflect.Value, t reflect.Type) error {
	target := reflect.Zero(t)
	switch {
	case target.CanInt():
		return checkIntFit(src, target)
	case target.CanUint():
		return checkUintFit(src, target)
	case target.CanFloat():
		if src.CanFloat() && target.OverflowFloat(src.Float()) {
			return newNotFitError(src.Type(), fitOverflow, "value %v overflows %s", src, t)
		}
	}
	return nil
}

// checkIntFit checks a numeric src against the signed integer target.
func checkIntFit(src, target reflect.Value) error {
	t := target.Type()
	switch {
	case src.CanInt():
		if target.OverflowInt(src.Int()) {
			return newNotFitError(src.Type(), fitOverflow, "value %v overflows %s", src, t)
		}
	case src.CanUint():
		// The bound is 2^(bits-1). A comparison of unsigned values needs no
		// conversion that can wrap.
		if src.Uint() >= uint64(1)<<(t.Bits()-1) {
			return newNotFitError(src.Type(), fitOverflow, "value %v overflows %s", src, t)
		}
	case src.CanFloat():
		return checkFloatToIntegerFit(src, target)
	}
	return nil
}

// checkUintFit checks a numeric src against the unsigned integer target.
func checkUintFit(src, target reflect.Value) error {
	t := target.Type()
	switch {
	case src.CanInt():
		if src.Int() < 0 {
			return newNotFitError(
				src.Type(), fitNegative, "negative value %v does not fit %s", src, t,
			)
		}
		// The bound is 2^bits. A uint64 target holds every non-negative int64.
		if t.Bits() < 64 && src.Int() >= int64(1)<<t.Bits() {
			return newNotFitError(src.Type(), fitOverflow, "value %v overflows %s", src, t)
		}
	case src.CanUint():
		if target.OverflowUint(src.Uint()) {
			return newNotFitError(src.Type(), fitOverflow, "value %v overflows %s", src, t)
		}
	case src.CanFloat():
		return checkFloatToIntegerFit(src, target)
	}
	return nil
}

// checkFloatToIntegerFit checks a float src against the integer target.
func checkFloatToIntegerFit(src, target reflect.Value) error {
	t := target.Type()
	f := src.Float()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return newNotFitError(
			src.Type(), fitNotFinite, "value %v is not a finite number for %s", src, t,
		)
	}
	// The Go conversion truncates a fraction toward zero, and the field keeps
	// that truncated value as before. Thus the range check uses the whole part.
	whole := math.Trunc(f)
	if target.CanInt() {
		if whole < minInt64Float || whole >= maxInt64Float || target.OverflowInt(int64(whole)) {
			return newNotFitError(src.Type(), fitOverflow, "value %v overflows %s", src, t)
		}
		return nil
	}
	if whole < 0 {
		return newNotFitError(src.Type(), fitNegative, "negative value %v does not fit %s", src, t)
	}
	if whole >= maxUint64Float || target.OverflowUint(uint64(whole)) {
		return newNotFitError(src.Type(), fitOverflow, "value %v overflows %s", src, t)
	}
	return nil
}
