package script

import (
	"errors"
	"fmt"
)

var ErrEmpty = errors.New("script cannot be empty")

var (
	errTransformMissing      = errors.New("script must define a global 'transform' function")
	errTransformReturnObject = errors.New("transform function must return an object")
	errTransformAsync        = errors.New("transform function must be synchronous, async and generator functions are not supported")
	errHTTPOutsideTransform  = errors.New("http functions can only be called while transform is running")
	errHTTPUnavailable       = errors.New("http client is not available")
	errHTTPMethodEmpty       = errors.New("http method cannot be empty")
	errHTTPUnknownOption     = errors.New("unknown option")
	errJSONCycle             = errors.New("cannot encode a table that contains itself")
	errJSONDepth             = errors.New("cannot encode a table nested too deeply")
)

// ChainError is a failure of one script in the chain, named by its engine and index.
type ChainError struct {
	EngineType string
	Index      int
	Err        error
}

var _ error = ChainError{}

func newChainError(engineType string, index int, err error) ChainError {
	return ChainError{engineType, index, err}
}

func (e ChainError) Error() string {
	return fmt.Sprintf("%s script[%d]: %v", e.EngineType, e.Index, e.Err)
}

func (e ChainError) Unwrap() error {
	return e.Err
}
