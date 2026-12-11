package driver

import (
	"errors"
	"fmt"
	"reflect"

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
}

// fitKind is the kind of reason in a notFitError.
type fitKind int

const (
	fitNoValue fitKind = iota
	fitCannotConvert
	fitLength
	fitElements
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

// recordSkipped adds a report entry when skipErr is not nil.
func (r *unloadReport) recordSkipped(property, field string, skipErr error) {
	if skipErr == nil {
		return
	}
	entry := skippedProperty{Property: property, Field: field, Reason: skipErr.Error()}
	if notFit, ok := errors.AsType[*notFitError](skipErr); ok {
		entry.kind = notFit.kind
		if notFit.stored != nil {
			entry.StoredType = notFit.stored.String()
		}
	}
	r.skipped = append(r.skipped, entry)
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
// the name of the struct type that the result was unloaded into. Take and ID
// use it, because they load one row.
func logUnloadReport(logger appLogger.Logger, typeName string, report unloadReport) {
	logRowWarnings(logger, typeName, report)
	for _, entry := range report.skipped {
		logSkipped(logger, typeName, entry, 1)
	}
}

// logRowWarnings writes the warnings of report that Find writes for each
// row: the narrowed properties and the preloaded vertices that did not load.
// The narrowing warning has the same text and frequency as before.
func logRowWarnings(logger appLogger.Logger, typeName string, report unloadReport) {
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
	for _, err := range report.relatedErrors {
		logger.Warnf("preloaded vertex for %s was skipped: %v", typeName, err)
	}
}

// logSkipped writes the warning for a skipped value. rows is the number of
// rows that skipped a value like entry; entry is the first of them.
func logSkipped(logger appLogger.Logger, typeName string, entry skippedProperty, rows int) {
	if rows == 1 {
		logger.Warnf(
			"gremlin property %q stored as %s does not fit field %s.%s and was skipped: %s",
			entry.Property, entry.StoredType, typeName, entry.Field, entry.Reason,
		)
		return
	}
	logger.Warnf(
		"gremlin property %q stored as %s does not fit field %s.%s and was skipped "+
			"in %d rows; first: %s",
		entry.Property, entry.StoredType, typeName, entry.Field, rows, entry.Reason,
	)
}

// skipKey groups the skipped values that differ only in the stored value.
type skipKey struct {
	property   string
	field      string
	storedType string
	kind       fitKind
}

// skipCount is the first skipped value of a skipKey and its number of rows.
type skipCount struct {
	first skippedProperty
	rows  int
}

// skipSummary counts the skipped values across the rows of one Find call.
// A column that does not fit in 1000 rows then gives one warning, not 1000.
type skipSummary struct {
	// order keeps the keys in the order of first appearance, so that the
	// log order is stable.
	order  []skipKey
	counts map[skipKey]*skipCount
}

func (s *skipSummary) add(entries []skippedProperty) {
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
		s.counts[key] = &skipCount{first: entry, rows: 1}
		s.order = append(s.order, key)
	}
}

func (s *skipSummary) log(logger appLogger.Logger, typeName string) {
	for _, key := range s.order {
		count := s.counts[key]
		logSkipped(logger, typeName, count.first, count.rows)
	}
}
