package onvif

import (
	"errors"
	"fmt"
	"net"
	"regexp"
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

// SOAPFaultError represents an env:Fault element extracted from an ONVIF SOAP
// response. It is returned as the error from operations whose response
// reached the camera but was rejected at the SOAP layer (auth failures,
// unsupported actions, namespace mismatches), so callers can distinguish
// "camera said no" from "couldn't reach the camera".
type SOAPFaultError struct {
	// Subcode is the dotted ONVIF error code, e.g. "ter:NotAuthorized".
	Subcode string
	// Reason is the human-readable Text from the env:Reason element.
	Reason string
}

// Error returns a single-line description suitable for logging. When the
// subcode is one of the well-known ONVIF errors, an operator hint is
// appended explaining how to resolve it.
func (f *SOAPFaultError) Error() string {
	msg := "soap fault " + f.Subcode
	if f.Reason != "" {
		msg += ": " + f.Reason
	}
	if hint := f.OperatorHint(); hint != "" {
		msg += " — " + hint
	}
	return msg
}

// OperatorHint returns a short, human-readable suggestion for resolving
// the most common ONVIF SOAP faults. Returns "" for unrecognized codes.
func (f *SOAPFaultError) OperatorHint() string {
	switch f.Subcode {
	case "ter:NotAuthorized":
		return "camera rejected the supplied ONVIF credentials; many vendors (Axis, i-PRO, Hikvision OEMs) keep ONVIF user accounts separate from the web admin login — create one in the camera's user management page and use that user/password"
	case "ter:NotSupported", "ter:ActionNotSupported":
		return "camera firmware does not implement this ONVIF action"
	case "ter:OperationProhibited":
		return "camera policy denies this operation for the supplied user"
	case "ter:Namespace":
		return "camera rejected the SOAP namespace; the request element shape is wrong for this firmware"
	}
	return ""
}

var (
	faultSubcodeRe = regexp.MustCompile(`(?s)<[a-zA-Z][\w-]*:?Subcode[^>]*>\s*<[a-zA-Z][\w-]*:?Value[^>]*>\s*([^<\s][^<]*?)\s*</[a-zA-Z][\w-]*:?Value>`)
	faultReasonRe  = regexp.MustCompile(`(?s)<[a-zA-Z][\w-]*:?Reason[^>]*>.*?<[a-zA-Z][\w-]*:?Text[^>]*>([^<]+)</`)
)

// parseSOAPFault returns a *SOAPFaultError if data contains a SOAP env:Fault
// element, otherwise nil. The parser is regex-based and namespace-agnostic
// so it works across the wide variety of SOAP envelope styles different
// camera firmwares emit (env:, SOAP-ENV:, s:, etc.).
func parseSOAPFault(data string) *SOAPFaultError {
	if !strings.Contains(data, ":Fault") && !strings.Contains(data, "<Fault") {
		return nil
	}
	fault := &SOAPFaultError{}
	if m := faultSubcodeRe.FindStringSubmatch(data); len(m) > 1 {
		fault.Subcode = strings.TrimSpace(m[1])
	}
	if m := faultReasonRe.FindStringSubmatch(data); len(m) > 1 {
		fault.Reason = strings.TrimSpace(m[1])
	}
	if fault.Subcode == "" && fault.Reason == "" {
		return nil
	}
	return fault
}
