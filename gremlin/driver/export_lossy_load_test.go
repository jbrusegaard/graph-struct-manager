package driver

import (
	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	appLogger "github.com/jbrusegaard/graph-struct-manager/log"
)

// SkippedPropertyLossyLoad mirrors skippedProperty for external tests.
type SkippedPropertyLossyLoad struct {
	Property   string
	Field      string
	StoredType string
	Reason     string
}

// UnloadReportLossyLoad mirrors unloadReport for external tests.
type UnloadReportLossyLoad struct {
	Narrowed        []NarrowedProperty
	RelatedNarrowed []NarrowedProperty
	Skipped         []SkippedPropertyLossyLoad
	RelatedErrors   []string
}

// UnloadReportingForLossyLoadTest unloads data into v and returns the full
// internal report.
func UnloadReportingForLossyLoadTest(v any, data map[any]any) (UnloadReportLossyLoad, error) {
	report, err := unloadGremlinResultReporting(v, &gremlingo.Result{Data: data})
	out := UnloadReportLossyLoad{
		Narrowed:        report.narrowed,
		RelatedNarrowed: report.relatedNarrowed,
	}
	for _, entry := range report.skipped {
		out.Skipped = append(out.Skipped, SkippedPropertyLossyLoad{
			Property:   entry.Property,
			Field:      entry.Field,
			StoredType: entry.StoredType,
			Reason:     entry.Reason,
		})
	}
	for _, relatedErr := range report.relatedErrors {
		out.RelatedErrors = append(out.RelatedErrors, relatedErr.Error())
	}
	return out, err
}

// UnloadAndLogForLossyLoadTest runs the unload and log step of Take and ID on
// an offline driver that writes to logger.
func UnloadAndLogForLossyLoadTest[T any](logger appLogger.Logger, data map[any]any) (T, error) {
	db := &GremlinDriver{g: gremlingo.NewDefaultGraphTraversalSource(), logger: logger}
	var v T
	err := NewQuery[T](db).unloadResult(&v, &gremlingo.Result{Data: data})
	return v, err
}

// FindRowsForLossyLoadTest runs the unload and log step of Find for several
// rows on an offline driver that writes to logger.
func FindRowsForLossyLoadTest[T any](logger appLogger.Logger, rows []map[any]any) ([]T, error) {
	db := &GremlinDriver{g: gremlingo.NewDefaultGraphTraversalSource(), logger: logger}
	results := make([]*gremlingo.Result, 0, len(rows))
	for _, row := range rows {
		results = append(results, &gremlingo.Result{Data: row})
	}
	return NewQuery[T](db).unloadResults(results)
}
