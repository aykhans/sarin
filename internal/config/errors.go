package config

import "errors"

// Reasons for bad flag and env values, since the flag package says only "parse error".
var (
	errExpectedBool     = errors.New("expected true or false")
	errExpectedNumber   = errors.New("expected a whole number of 0 or more")
	errExpectedDuration = errors.New("expected a duration such as 10s or 1h30m")
)
