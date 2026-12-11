package driver

import (
	"fmt"
	"strings"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
)

// SaveClearsNilCaptureTraversal runs save against an offline driver and
// returns the translated traversal that the driver logs before it runs it.
// dbDriver sets the database mode. dropNil has the same effect as
// Config.DropNilPointers.
func SaveClearsNilCaptureTraversal(
	dbDriver DatabaseDriver, dropNil bool, save func(db *GremlinDriver) error,
) (string, error) {
	logger := &captureLogger{}
	db := &GremlinDriver{
		g:        gremlingo.NewDefaultGraphTraversalSource(),
		logger:   logger,
		dbDriver: dbDriver,
		dropNil:  dropNil,
		debug:    true,
	}
	func() {
		// The offline traversal source has no remote connection, so
		// gremlin-go panics when the traversal runs. The driver logs the
		// traversal before it runs it, so the log has the complete traversal.
		defer func() { _ = recover() }()
		_ = save(db)
	}()
	if len(logger.infoLines) != 1 {
		return "", fmt.Errorf("expected 1 logged traversal, got %d: %v",
			len(logger.infoLines), logger.infoLines)
	}
	return strings.TrimPrefix(logger.infoLines[0], "Running Query: "), nil
}

// SaveClearsNilParseDropNilForTest reports whether parseGremlinTag sets the
// dropnil option for tag.
func SaveClearsNilParseDropNilForTest(tag string) bool {
	return parseGremlinTag(tag).dropNil
}
