package helpers

import (
	"strconv"
	"time"
)

// ParseString parses rawValue into T, numbers in base 10.
func ParseString[T bool | uint | uint64 | time.Duration](rawValue string) (T, error) {
	var value T

	switch any(value).(type) {
	case bool:
		b, err := strconv.ParseBool(rawValue)
		if err != nil {
			return value, err
		}
		value = any(b).(T)
	case uint:
		u, err := strconv.ParseUint(rawValue, 10, 0)
		if err != nil {
			return value, err
		}
		value = any(uint(u)).(T)
	case uint64:
		u, err := strconv.ParseUint(rawValue, 10, 64)
		if err != nil {
			return value, err
		}
		value = any(u).(T)
	case time.Duration:
		d, err := time.ParseDuration(rawValue)
		if err != nil {
			return value, err
		}
		value = any(d).(T)
	}

	return value, nil
}
