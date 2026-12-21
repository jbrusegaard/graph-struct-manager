package driver

import (
	"errors"
	"fmt"
	"strings"

	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
)

// NewOfflineDriverSliceCardinality returns a driver without a remote
// connection. Debug output is on, so that each traversal is recorded before
// the driver tries to send it.
func NewOfflineDriverSliceCardinality(mode DatabaseDriver) *GremlinDriver {
	return &GremlinDriver{
		g:        gremlingo.NewDefaultGraphTraversalSource(),
		logger:   &captureLogger{},
		dbDriver: mode,
		debug:    true,
	}
}

// CaptureTraversalSliceCardinality runs write on a driver from
// NewOfflineDriverSliceCardinality and returns the Gremlin string from the
// debug output. The driver logs the traversal before it sends it. Without a
// connection, Next() panics in gremlin-go and Iterate() returns an error.
// Both results are expected, so this function ignores them.
func CaptureTraversalSliceCardinality(
	db *GremlinDriver, write func() error,
) (string, error) {
	logger, ok := db.logger.(*captureLogger)
	if !ok {
		return "", errors.New("driver is not from NewOfflineDriverSliceCardinality")
	}
	logger.infoLines = nil
	func() {
		defer func() { _ = recover() }()
		_ = write()
	}()
	if len(logger.infoLines) != 1 {
		return "", fmt.Errorf("expected one logged traversal, got %v", logger.infoLines)
	}
	translated, found := strings.CutPrefix(logger.infoLines[0], "Running Query: ")
	if !found {
		return "", fmt.Errorf("unexpected debug line %q", logger.infoLines[0])
	}
	return translated, nil
}
