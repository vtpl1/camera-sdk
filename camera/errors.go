package camera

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
)

func (e *AdapterError) Error() string {
	return fmt.Sprintf("%s: %s (%s)", e.Operation, e.Class, e.Cause)
}

func (e *AdapterError) Unwrap() error { return e.Cause }

// ClassifyError maps a raw error to a classified AdapterError.
func ClassifyError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return &AdapterError{
		Operation: operation,
		Class:     classifyRaw(err),
		Cause:     err,
	}
}

// IsAuthFailed returns true if the error is an authentication failure.
func IsAuthFailed(err error) bool {
	if ae, ok := errors.AsType[*AdapterError](err); ok {
		return ae.Class == ErrAuthFailed
	}
	return false
}

// IsTimeout returns true if the error is a timeout.
func IsTimeout(err error) bool {
	if ae, ok := errors.AsType[*AdapterError](err); ok {
		return ae.Class == ErrTimeout
	}
	return false
}

// IsConnectionRefused returns true if the error is a connection refusal.
func IsConnectionRefused(err error) bool {
	if ae, ok := errors.AsType[*AdapterError](err); ok {
		return ae.Class == ErrConnectionRefused
	}
	return false
}

// IsUnreachable returns true if the device is unreachable.
func IsUnreachable(err error) bool {
	if ae, ok := errors.AsType[*AdapterError](err); ok {
		return ae.Class == ErrUnreachable
	}
	return false
}

// IsUnsupported returns true if the operation is unsupported.
func IsUnsupported(err error) bool {
	if ae, ok := errors.AsType[*AdapterError](err); ok {
		return ae.Class == ErrUnsupported
	}
	return false
}

func classifyRaw(err error) ErrorClass {
	errStr := strings.ToLower(err.Error())

	if strings.Contains(errStr, "401") ||
		strings.Contains(errStr, "403") ||
		strings.Contains(errStr, "unauthorized") ||
		strings.Contains(errStr, "authentication") ||
		strings.Contains(errStr, "not authorized") ||
		strings.Contains(errStr, "invalid credentials") ||
		strings.Contains(errStr, "login failed") {
		return ErrAuthFailed
	}

	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return ErrTimeout
	}
	if strings.Contains(errStr, "timeout") ||
		strings.Contains(errStr, "deadline exceeded") ||
		strings.Contains(errStr, "i/o timeout") {
		return ErrTimeout
	}

	if errors.Is(err, syscall.ECONNREFUSED) ||
		strings.Contains(errStr, "connection refused") ||
		strings.Contains(errStr, "actively refused") {
		return ErrConnectionRefused
	}

	if errors.Is(err, syscall.ENETUNREACH) ||
		errors.Is(err, syscall.EHOSTUNREACH) ||
		strings.Contains(errStr, "no route to host") ||
		strings.Contains(errStr, "network is unreachable") ||
		strings.Contains(errStr, "host is unreachable") ||
		strings.Contains(errStr, "no such host") {
		return ErrUnreachable
	}

	if strings.Contains(errStr, "not implemented") ||
		strings.Contains(errStr, "not supported") ||
		strings.Contains(errStr, "action not supported") ||
		strings.Contains(errStr, "method not allowed") {
		return ErrUnsupported
	}

	return "unknown"
}
