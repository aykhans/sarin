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
