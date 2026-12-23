package sarin

import (
	"errors"
	"fmt"
)

var (
	errResponseBodyTooLarge    = errors.New("response body exceeds the body limit")
	errFileCacheNotInitialized = errors.New("file cache is not initialized")
	errFormDataOddArgs         = errors.New("body_FormData requires an even number of arguments (key-value pairs)")
	errJSONObjectOddArgs       = errors.New("json_Object requires an even number of arguments (key-value pairs)")
	errProxyNoContextDialer    = errors.New("SOCKS5 dialer does not support timeouts")
	errScriptHTTPURLInvalid    = errors.New("URL must be an absolute http or https URL")
	errCaptchaKeyEmpty         = errors.New("captcha API key cannot be empty")
	errCaptchaProcessing       = errors.New("captcha task still processing")
)

// LogWriteError is a runtime log line that could not be written, while the run itself finished.
type LogWriteError struct {
	Err error
}

var _ error = LogWriteError{}

func (e LogWriteError) Error() string {
	return e.Err.Error()
}

func (e LogWriteError) Unwrap() error {
	return e.Err
}

// captchaRequestError is a captcha API call that failed in transit, which the poll loop retries.
type captchaRequestError struct {
	Endpoint string
	Err      error
}

var _ error = captchaRequestError{}

func newCaptchaRequestError(endpoint string, err error) captchaRequestError {
	return captchaRequestError{endpoint, err}
}

func (e captchaRequestError) Error() string {
	return fmt.Sprintf("captcha %s request failed: %v", e.Endpoint, e.Err)
}

func (e captchaRequestError) Unwrap() error {
	return e.Err
}
