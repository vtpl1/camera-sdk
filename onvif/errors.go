package onvif

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
)

// AdapterError wraps device communication errors with classification.
type AdapterError struct {
	Operation string
	Class     ErrorClass
	Cause     error
}

// ErrorClass classifies the type of device communication failure.
type ErrorClass string

const (
	ErrAuthFailed        ErrorClass = "auth_failed"
	ErrTimeout           ErrorClass = "timeout"
	ErrConnectionRefused ErrorClass = "connection_refused"
	ErrUnreachable       ErrorClass = "unreachable"
	ErrUnsupported       ErrorClass = "unsupported"
	ErrUnknown           ErrorClass = "unknown"
)

func (e *AdapterError) Error() string {
	return fmt.Sprintf("%s: %s (%s)", e.Operation, e.Class, e.Cause)
}

func (e *AdapterError) Unwrap() error { return e.Cause }

func classifyError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return &AdapterError{
		Operation: operation,
		Class:     classifyRawError(err),
		Cause:     err,
	}
}

func classifyRawError(err error) ErrorClass {
	errStr := strings.ToLower(err.Error())

	if strings.Contains(errStr, "401") ||
		strings.Contains(errStr, "unauthorized") ||
		strings.Contains(errStr, "authentication") ||
		strings.Contains(errStr, "not authorized") {
		return ErrAuthFailed
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return ErrTimeout
	}
	if strings.Contains(errStr, "timeout") ||
		strings.Contains(errStr, "deadline exceeded") {
		return ErrTimeout
	}

	if errors.Is(err, syscall.ECONNREFUSED) ||
		strings.Contains(errStr, "connection refused") {
		return ErrConnectionRefused
	}

	if errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EHOSTUNREACH) ||
		strings.Contains(errStr, "no route to host") ||
		strings.Contains(errStr, "network is unreachable") ||
		strings.Contains(errStr, "host is unreachable") {
		return ErrUnreachable
	}

	if strings.Contains(errStr, "not implemented") ||
		strings.Contains(errStr, "not supported") ||
		strings.Contains(errStr, "action not supported") {
		return ErrUnsupported
	}

	return ErrUnknown
}
