package types

import (
	"errors"
	"fmt"
)

// ======================================== General ========================================

var (
	errNoError = errors.New("no error (internal)")

	ErrByteSizeInvalid = errors.New(
		"expected a whole number of bytes or a whole number with a unit: " +
			"B, KB, MB, GB, TB (1000 based) or KiB, MiB, GiB, TiB (1024 based), e.g. 1048576, 10MiB, 2MB",
	)

	ErrRemoteFileTooLarge = errors.New("remote file exceeds " + FormatByteSize(RemoteFetchLimit))

	ErrResponseBodyTooLarge = errors.New("response body exceeds the body limit")

	ErrYAMLMultipleDocuments = errors.New("expected a single YAML document, but found more than one")
)

// FileError is an error in the content of a config file, at Line when it is known.
// It renders the way compilers do, "config.yaml:3: unknown key".
type FileError struct {
	Path string
	Line int
	Err  error
}

var _ error = FileError{}

func NewFileError(path string, line int, err error) FileError {
	if err == nil {
		err = errNoError
	}
	return FileError{path, line, err}
}

func (e FileError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s:%d: %v", e.Path, e.Line, e.Err)
	}
	return e.Path + ": " + e.Err.Error()
}

func (e FileError) Unwrap() error {
	return e.Err
}

// ======================================== Template ========================================

var (
	ErrFileCacheNotInitialized = errors.New("file cache is not initialized")
	ErrFormDataOddArgs         = errors.New("body_FormData requires an even number of arguments (key-value pairs)")
	ErrJSONObjectOddArgs       = errors.New("json_Object requires an even number of arguments (key-value pairs)")
)

// ======================================== CLI ========================================

// UsageError is a command line the parser rejected, which exits with status 2.
type UsageError struct {
	Err error
}

var _ error = UsageError{}

func NewUsageError(err error) UsageError {
	if err == nil {
		err = errNoError
	}
	return UsageError{err}
}

func (e UsageError) Error() string {
	return e.Err.Error()
}

func (e UsageError) Unwrap() error {
	return e.Err
}

// ======================================== Proxy ========================================

var ErrProxyNoContextDialer = errors.New("SOCKS5 dialer does not support timeouts")

// ======================================== Script ========================================

var (
	ErrScriptEmpty                 = errors.New("script cannot be empty")
	ErrScriptSourceEmpty           = errors.New("script source cannot be empty after @")
	ErrScriptTransformMissing      = errors.New("script must define a global 'transform' function")
	ErrScriptTransformReturnObject = errors.New("transform function must return an object")
	ErrScriptTransformAsync        = errors.New("transform function must be synchronous, async and generator functions are not supported")
	ErrScriptURLNoHost             = errors.New("script URL must have a host")
	ErrScriptHTTPOutsideTransform  = errors.New("http functions can only be called while transform is running")
	ErrScriptHTTPUnavailable       = errors.New("http client is not available")
	ErrScriptHTTPMethodEmpty       = errors.New("http method cannot be empty")
	ErrScriptHTTPURLInvalid        = errors.New("URL must be an absolute http or https URL")
	ErrScriptHTTPUnknownOption     = errors.New("unknown option")
	ErrScriptJSONCycle             = errors.New("cannot encode a table that contains itself")
	ErrScriptJSONDepth             = errors.New("cannot encode a table nested too deeply")
)

type ScriptChainError struct {
	EngineType string
	Index      int
	Err        error
}

var _ error = ScriptChainError{}

func NewScriptChainError(engineType string, index int, err error) ScriptChainError {
	if err == nil {
		err = errNoError
	}
	return ScriptChainError{engineType, index, err}
}

func (e ScriptChainError) Error() string {
	return fmt.Sprintf("%s script[%d]: %v", e.EngineType, e.Index, e.Err)
}

func (e ScriptChainError) Unwrap() error {
	return e.Err
}

// ======================================== Captcha ========================================

var (
	ErrCaptchaKeyEmpty = errors.New("captcha API key cannot be empty")
	// ErrCaptchaProcessing is an internal sentinel returned by the captcha solver polling
	// code to signal that a task is not yet solved and polling should continue.
	// It should never be surfaced to callers outside of the captcha poll loop.
	ErrCaptchaProcessing = errors.New("captcha task still processing")
)

type CaptchaRequestError struct {
	Endpoint string
	Err      error
}

var _ error = CaptchaRequestError{}

func NewCaptchaRequestError(endpoint string, err error) CaptchaRequestError {
	if err == nil {
		err = errNoError
	}
	return CaptchaRequestError{Endpoint: endpoint, Err: err}
}

func (e CaptchaRequestError) Error() string {
	return fmt.Sprintf("captcha %s request failed: %v", e.Endpoint, e.Err)
}

func (e CaptchaRequestError) Unwrap() error {
	return e.Err
}
