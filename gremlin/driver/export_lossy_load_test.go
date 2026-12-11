package driver

import (
	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	appLogger "github.com/jbrusegaard/graph-struct-manager/log"
)

// UnloadAndLogForLossyLoadTest runs the unload and log step of Find, Take and
// ID on an offline driver that writes to logger.
func UnloadAndLogForLossyLoadTest[T any](logger appLogger.Logger, data map[any]any) (T, error) {
	db := &GremlinDriver{g: gremlingo.NewDefaultGraphTraversalSource(), logger: logger}
	var v T
	err := NewQuery[T](db).unloadResult(&v, &gremlingo.Result{Data: data})
	return v, err
}
