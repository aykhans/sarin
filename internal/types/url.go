package types

import (
	"errors"
	"net/url"
)

// ParseURL is url.Parse, but its error leaves out the input, which the caller already shows.
// For "::" url.Parse returns: `parse "::": missing protocol scheme`, ParseURL returns: `missing protocol scheme`.
func ParseURL(rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(rawURL)
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		return nil, urlErr.Err
	}
	return parsed, err
}
