package driver

import (
	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	appLogger "github.com/jbrusegaard/graph-struct-manager/log"
)

// ResolveEndpointIDForEndpointByValueTest exposes resolveEndpointID for
// external tests.
func ResolveEndpointIDForEndpointByValueTest(endpoint any) (any, error) {
	return resolveEndpointID(endpoint)
}

// NewOfflineDriverForEndpointByValueTest returns a driver without a remote
// connection. Tests use it to build traversals and translate them offline.
func NewOfflineDriverForEndpointByValueTest() *GremlinDriver {
	return &GremlinDriver{
		g:      gremlingo.NewDefaultGraphTraversalSource(),
		logger: appLogger.InitializeLogger(),
	}
}

// TranslateForEndpointByValueTest renders a traversal as a Gremlin string.
func TranslateForEndpointByValueTest(traversal *gremlingo.GraphTraversal) (string, error) {
	return traversalTranslator.Translate(traversal.Bytecode)
}
