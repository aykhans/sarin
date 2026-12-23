package config

import "errors"

var (
	errRequired    = errors.New("is required")
	errNotPositive = errors.New("must be greater than 0")

	errYAMLMultipleDocuments = errors.New("expected a single YAML document, but found more than one")
	errScriptSourceEmpty     = errors.New("script source cannot be empty after @")
	errScriptURLNoHost       = errors.New("script URL must have a host")
)

// Reasons for bad flag and env values, since the flag package says only "parse error".
var (
	errExpectedBool     = errors.New("expected true or false")
	errExpectedNumber   = errors.New("expected a whole number of 0 or more")
	errExpectedDuration = errors.New("expected a duration such as 10s or 1h30m")
)
