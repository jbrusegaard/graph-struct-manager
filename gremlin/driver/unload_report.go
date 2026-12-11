package driver

import (
	"errors"
	"fmt"
	"math"
	"reflect"

	appLogger "github.com/jbrusegaard/graph-struct-manager/log"
)

// unloadReport collects the properties that an unload changed or dropped
// without an error. The Query read paths log each entry as a warning,
// because the next Save writes the changed value back to the database.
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
	// relatedErrors holds the unload errors of preloaded vertices that were
	// dropped.
	relatedErrors []error
}

// skippedProperty records a gremlin property value that did not fit its Go
// field. The field keeps its zero value, or its previous value.
type skippedProperty struct {
	Property   string
	Field      string
	StoredType string
	Reason     string
}

// notFitError tells why a stored value does not fit a Go type. It is not
// returned to callers. It only carries the reason into the unloadReport.
type notFitError struct {
	stored reflect.Type
	reason string
}

func (e *notFitError) Error() string {
	return e.reason
}

func newNotFitError(stored reflect.Type, format string, args ...any) *notFitError {
	return &notFitError{stored: stored, reason: fmt.Sprintf(format, args...)}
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

// recordSkipped adds a report entry when skipErr is not nil.
func (r *unloadReport) recordSkipped(property, field string, skipErr error) {
	if skipErr == nil {
		return
	}
	entry := skippedProperty{Property: property, Field: field, Reason: skipErr.Error()}
	var notFit *notFitError
	if errors.As(skipErr, &notFit) && notFit.stored != nil {
		entry.StoredType = notFit.stored.String()
	}
	r.skipped = append(r.skipped, entry)
}

// addRelated moves the report of a preloaded vertex into r. The field names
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
	r.relatedErrors = append(r.relatedErrors, related.relatedErrors...)
}

// logUnloadReport writes one warning for each entry of report. typeName is
// the name of the struct type that the result was unloaded into.
func logUnloadReport(logger appLogger.Logger, typeName string, report unloadReport) {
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
	for _, property := range report.skipped {
		logger.Warnf(
			"gremlin property %q stored as %s does not fit field %s.%s and was skipped: %s",
			property.Property,
			property.StoredType,
			typeName,
			property.Field,
			property.Reason,
		)
	}
	for _, err := range report.relatedErrors {
		logger.Warnf("preloaded vertex for %s was skipped: %v", typeName, err)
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

// checkNumericFit returns a *notFitError when the numeric value src changes
// on conversion to t. reflect.Value.Convert follows the Go conversion rules:
// it wraps integers, and it truncates floats or gives an
// implementation-specific value for them. A changed number loads silently,
// and the next Save writes it back. Values of other kinds always fit.
func checkNumericFit(src reflect.Value, t reflect.Type) error {
	target := reflect.Zero(t)
	switch {
	case target.CanInt():
		return checkIntFit(src, target)
	case target.CanUint():
		return checkUintFit(src, target)
	case target.CanFloat():
		if src.CanFloat() && target.OverflowFloat(src.Float()) {
			return newNotFitError(src.Type(), "value %v overflows %s", src, t)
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
			return newNotFitError(src.Type(), "value %v overflows %s", src, t)
		}
	case src.CanUint():
		// The bound is 2^(bits-1). A comparison of unsigned values needs no
		// conversion that can wrap.
		if src.Uint() >= uint64(1)<<(t.Bits()-1) {
			return newNotFitError(src.Type(), "value %v overflows %s", src, t)
		}
	case src.CanFloat():
		f := src.Float()
		if err := checkWholeFloat(src, t); err != nil {
			return err
		}
		if f < minInt64Float || f >= maxInt64Float || target.OverflowInt(int64(f)) {
			return newNotFitError(src.Type(), "value %v overflows %s", src, t)
		}
	}
	return nil
}

// checkUintFit checks a numeric src against the unsigned integer target.
func checkUintFit(src, target reflect.Value) error {
	t := target.Type()
	switch {
	case src.CanInt():
		if src.Int() < 0 {
			return newNotFitError(src.Type(), "negative value %v does not fit %s", src, t)
		}
		// The bound is 2^bits. A uint64 target holds every non-negative int64.
		if t.Bits() < 64 && src.Int() >= int64(1)<<t.Bits() {
			return newNotFitError(src.Type(), "value %v overflows %s", src, t)
		}
	case src.CanUint():
		if target.OverflowUint(src.Uint()) {
			return newNotFitError(src.Type(), "value %v overflows %s", src, t)
		}
	case src.CanFloat():
		f := src.Float()
		if err := checkWholeFloat(src, t); err != nil {
			return err
		}
		if f < 0 {
			return newNotFitError(src.Type(), "negative value %v does not fit %s", src, t)
		}
		if f >= maxUint64Float || target.OverflowUint(uint64(f)) {
			return newNotFitError(src.Type(), "value %v overflows %s", src, t)
		}
	}
	return nil
}

// checkWholeFloat returns a *notFitError when the float src is not a finite
// whole number, so it has no exact integer value of type t.
func checkWholeFloat(src reflect.Value, t reflect.Type) error {
	f := src.Float()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return newNotFitError(src.Type(), "value %v is not a finite number for %s", src, t)
	}
	if f != math.Trunc(f) {
		return newNotFitError(src.Type(), "value %v has a fraction and does not fit %s", src, t)
	}
	return nil
}
