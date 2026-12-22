package types

import (
	"errors"
	"fmt"
	"net/url"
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

// ======================================== General I/O ========================================

// HTTPFetchError is a GET that could not complete, rendered like the error net/http returns.
type HTTPFetchError struct {
	URL string
	Err error
}

var _ error = HTTPFetchError{}

// NewHTTPFetchError keeps the cause without the *url.Error wrapper, whose text already names the URL.
func NewHTTPFetchError(rawURL string, err error) HTTPFetchError {
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		err = urlErr.Err
	}
	if err == nil {
		err = errNoError
	}
	return HTTPFetchError{rawURL, err}
}

func (e HTTPFetchError) Error() string {
	return fmt.Sprintf("Get %q: %v", e.URL, e.Err)
}

func (e HTTPFetchError) Unwrap() error {
	return e.Err
}

// HTTPStatusError is a GET answered with a status other than 200 OK.
type HTTPStatusError struct {
	URL        string
	StatusCode int
	Status     string
}

var _ error = HTTPStatusError{}

func NewHTTPStatusError(rawURL string, statusCode int, status string) HTTPStatusError {
	return HTTPStatusError{rawURL, statusCode, status}
}

func (e HTTPStatusError) Error() string {
	return fmt.Sprintf("Get %q: %s", e.URL, e.Status)
}

// ======================================== Template ========================================

var (
	ErrFileCacheNotInitialized = errors.New("file cache is not initialized")
	ErrFormDataOddArgs         = errors.New("body_FormData requires an even number of arguments (key-value pairs)")
	ErrJSONObjectOddArgs       = errors.New("json_Object requires an even number of arguments (key-value pairs)")
)

type JSONObjectKeyError struct {
	Index int
	Value any
}

var _ error = JSONObjectKeyError{}

func NewJSONObjectKeyError(index int, value any) JSONObjectKeyError {
	return JSONObjectKeyError{Index: index, Value: value}
}

func (e JSONObjectKeyError) Error() string {
	return fmt.Sprintf("json_Object key at index %d must be a string, got %T", e.Index, e.Value)
}

type JSONEncodeError struct {
	Err error
}

var _ error = JSONEncodeError{}

func NewJSONEncodeError(err error) JSONEncodeError {
	if err == nil {
		err = errNoError
	}
	return JSONEncodeError{Err: err}
}

func (e JSONEncodeError) Error() string {
	return "json_Encode: " + e.Err.Error()
}

func (e JSONEncodeError) Unwrap() error {
	return e.Err
}

type TemplateRenderError struct {
	Err error
}

var _ error = TemplateRenderError{}

func NewTemplateRenderError(err error) TemplateRenderError {
	if err == nil {
		err = errNoError
	}
	return TemplateRenderError{err}
}

func (e TemplateRenderError) Error() string {
	return "template rendering: " + e.Err.Error()
}

func (e TemplateRenderError) Unwrap() error {
	return e.Err
}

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

type ProxyUnsupportedSchemeError struct {
	Scheme string
}

var _ error = ProxyUnsupportedSchemeError{}

func NewProxyUnsupportedSchemeError(scheme string) ProxyUnsupportedSchemeError {
	return ProxyUnsupportedSchemeError{scheme}
}

func (e ProxyUnsupportedSchemeError) Error() string {
	return "unsupported proxy scheme: " + e.Scheme
}

type ProxyConnectError struct {
	Status string
}

var _ error = ProxyConnectError{}

func NewProxyConnectError(status string) ProxyConnectError {
	return ProxyConnectError{status}
}

func (e ProxyConnectError) Error() string {
	return "proxy CONNECT: " + e.Status
}

type ProxyResolveError struct {
	Host string
}

var _ error = ProxyResolveError{}

func NewProxyResolveError(host string) ProxyResolveError {
	return ProxyResolveError{host}
}

func (e ProxyResolveError) Error() string {
	return "no IP addresses found for host: " + e.Host
}

type ProxyDialError struct {
	Proxy string
	Err   error
}

var _ error = ProxyDialError{}

func NewProxyDialError(proxy string, err error) ProxyDialError {
	if err == nil {
		err = errNoError
	}
	return ProxyDialError{proxy, err}
}

func (e ProxyDialError) Error() string {
	return "proxy \"" + e.Proxy + "\": " + e.Err.Error()
}

func (e ProxyDialError) Unwrap() error {
	return e.Err
}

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

type ScriptTypeError struct {
	Expected string
	Got      string
}

var _ error = ScriptTypeError{}

func NewScriptTypeError(expected, got string) ScriptTypeError {
	return ScriptTypeError{expected, got}
}

func (e ScriptTypeError) Error() string {
	return fmt.Sprintf("expected %s, got %s", e.Expected, e.Got)
}

type ScriptHTTPOptionError struct {
	Option string
	Err    error
}

var _ error = ScriptHTTPOptionError{}

func NewScriptHTTPOptionError(option string, err error) ScriptHTTPOptionError {
	if err == nil {
		err = errNoError
	}
	return ScriptHTTPOptionError{option, err}
}

func (e ScriptHTTPOptionError) Error() string {
	return fmt.Sprintf("http option %q: %v", e.Option, e.Err)
}

func (e ScriptHTTPOptionError) Unwrap() error {
	return e.Err
}

type ScriptHTTPRequestError struct {
	Method string
	URL    string
	Err    error
}

var _ error = ScriptHTTPRequestError{}

func NewScriptHTTPRequestError(method, url string, err error) ScriptHTTPRequestError {
	if err == nil {
		err = errNoError
	}
	return ScriptHTTPRequestError{method, url, err}
}

func (e ScriptHTTPRequestError) Error() string {
	return fmt.Sprintf("http %s %s: %v", e.Method, e.URL, e.Err)
}

func (e ScriptHTTPRequestError) Unwrap() error {
	return e.Err
}

type ScriptJSONError struct {
	Op  string
	Err error
}

var _ error = ScriptJSONError{}

func NewScriptJSONError(op string, err error) ScriptJSONError {
	if err == nil {
		err = errNoError
	}
	return ScriptJSONError{op, err}
}

func (e ScriptJSONError) Error() string {
	return fmt.Sprintf("json.%s: %v", e.Op, e.Err)
}

func (e ScriptJSONError) Unwrap() error {
	return e.Err
}

type ScriptExecutionError struct {
	EngineType string
	Err        error
}

var _ error = ScriptExecutionError{}

func NewScriptExecutionError(engineType string, err error) ScriptExecutionError {
	if err == nil {
		err = errNoError
	}
	return ScriptExecutionError{engineType, err}
}

func (e ScriptExecutionError) Error() string {
	return fmt.Sprintf("%s script error: %v", e.EngineType, e.Err)
}

func (e ScriptExecutionError) Unwrap() error {
	return e.Err
}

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

type ScriptUnknownEngineError struct {
	EngineType string
}

var _ error = ScriptUnknownEngineError{}

func NewScriptUnknownEngineError(engineType string) ScriptUnknownEngineError {
	return ScriptUnknownEngineError{engineType}
}

func (e ScriptUnknownEngineError) Error() string {
	return "unknown engine type: " + e.EngineType
}

// ======================================== Captcha ========================================

var (
	ErrCaptchaKeyEmpty = errors.New("captcha API key cannot be empty")
	// ErrCaptchaProcessing is an internal sentinel returned by the captcha solver polling
	// code to signal that a task is not yet solved and polling should continue.
	// It should never be surfaced to callers outside of the captcha poll loop.
	ErrCaptchaProcessing = errors.New("captcha task still processing")
)

type CaptchaAPIError struct {
	Endpoint    string
	Code        string
	Description string
}

var _ error = CaptchaAPIError{}

func NewCaptchaAPIError(endpoint, code, description string) CaptchaAPIError {
	return CaptchaAPIError{Endpoint: endpoint, Code: code, Description: description}
}

func (e CaptchaAPIError) Error() string {
	return fmt.Sprintf("captcha %s error: %s (%s)", e.Endpoint, e.Code, e.Description)
}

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

type CaptchaDecodeError struct {
	Endpoint string
	Err      error
}

var _ error = CaptchaDecodeError{}

func NewCaptchaDecodeError(endpoint string, err error) CaptchaDecodeError {
	if err == nil {
		err = errNoError
	}
	return CaptchaDecodeError{Endpoint: endpoint, Err: err}
}

func (e CaptchaDecodeError) Error() string {
	return fmt.Sprintf("captcha %s decode failed: %v", e.Endpoint, e.Err)
}

func (e CaptchaDecodeError) Unwrap() error {
	return e.Err
}

type CaptchaPollTimeoutError struct {
	TaskID string
}

var _ error = CaptchaPollTimeoutError{}

func NewCaptchaPollTimeoutError(taskID string) CaptchaPollTimeoutError {
	return CaptchaPollTimeoutError{TaskID: taskID}
}

func (e CaptchaPollTimeoutError) Error() string {
	return fmt.Sprintf("captcha solving timed out (taskId: %s)", e.TaskID)
}

type CaptchaSolutionKeyError struct {
	Key string
}

var _ error = CaptchaSolutionKeyError{}

func NewCaptchaSolutionKeyError(key string) CaptchaSolutionKeyError {
	return CaptchaSolutionKeyError{Key: key}
}

func (e CaptchaSolutionKeyError) Error() string {
	return fmt.Sprintf("captcha solution missing expected key %q", e.Key)
}
