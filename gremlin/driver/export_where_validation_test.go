package driver

import (
	gremlingo "github.com/apache/tinkerpop/gremlin-go/v3/driver"
	appLogger "github.com/jbrusegaard/graph-struct-manager/log"
)

// ErrUnsupportedOperatorWhereValidationForTest exposes errUnsupportedOperator.
var ErrUnsupportedOperatorWhereValidationForTest = errUnsupportedOperator

// ErrContainsNotStringWhereValidationForTest exposes errContainsNotString.
var ErrContainsNotStringWhereValidationForTest = errContainsNotString

// ErrNilTraversalWhereValidationForTest exposes errNilTraversal.
var ErrNilTraversalWhereValidationForTest = errNilTraversal

// ErrNilPointerValueWhereValidationForTest exposes errNilPointerValue.
var ErrNilPointerValueWhereValidationForTest = errNilPointerValue

// NewOfflineDriverWhereValidationForTest returns a driver without a remote
// connection. Debug is on, so the logger records each traversal that a
// terminal method is about to send.
func NewOfflineDriverWhereValidationForTest(logger appLogger.Logger) *GremlinDriver {
	return &GremlinDriver{
		g:      gremlingo.NewDefaultGraphTraversalSource(),
		logger: logger,
		debug:  true,
	}
}

// TranslateWhereValidationForTest renders a traversal as a Gremlin string.
func TranslateWhereValidationForTest(traversal *gremlingo.GraphTraversal) (string, error) {
	return traversalTranslator.Translate(traversal.Bytecode)
}

// ErrEmptyValueListWhereValidationForTest exposes errEmptyValueList.
var ErrEmptyValueListWhereValidationForTest = errEmptyValueList
