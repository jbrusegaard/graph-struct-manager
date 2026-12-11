package driver

import (
	"fmt"

	appLogger "github.com/jbrusegaard/graph-struct-manager/log"
)

// unloadReport collects the properties that an unload changed or dropped
// without an error. The Query read paths log each entry as a warning,
// because the next Save writes the changed value back to the database.
type unloadReport struct {
	// narrowed holds the narrowed properties.
	// UnloadGremlinResultIntoStructReportingNarrowed returns this list.
	narrowed []NarrowedProperty
}

// notFitError tells why a stored value does not fit a Go type. It is not
// returned to callers.
type notFitError struct {
	reason string
}

func (e *notFitError) Error() string {
	return e.reason
}

func newNotFitError(format string, args ...any) *notFitError {
	return &notFitError{reason: fmt.Sprintf(format, args...)}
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

// logUnloadReport writes one warning for each entry of report. typeName is
// the name of the struct type that the result was unloaded into.
func logUnloadReport(logger appLogger.Logger, typeName string, report unloadReport) {
	for _, property := range report.narrowed {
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
