package onvif

import (
	"errors"
	"net"
	"strings"
	"syscall"
	"testing"
)

func TestParseSOAPFault(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		wantNil     bool
		wantSubcode string
		wantReason  string
	}{
		{
			name:    "empty body",
			body:    "",
			wantNil: true,
		},
		{
			name:    "no fault element",
			body:    `<env:Envelope><env:Body><GetCapabilitiesResponse/></env:Body></env:Envelope>`,
			wantNil: true,
		},
		{
			name: "env-prefixed NotAuthorized fault",
			body: `<env:Envelope xmlns:env="http://www.w3.org/2003/05/soap-envelope">
				<env:Body>
					<env:Fault>
						<env:Code>
							<env:Value>env:Sender</env:Value>
							<env:Subcode>
								<env:Value>ter:NotAuthorized</env:Value>
							</env:Subcode>
						</env:Code>
						<env:Reason>
							<env:Text xml:lang="en">Sender not authorized</env:Text>
						</env:Reason>
					</env:Fault>
				</env:Body>
			</env:Envelope>`,
			wantSubcode: "ter:NotAuthorized",
			wantReason:  "Sender not authorized",
		},
		{
			name: "SOAP-ENV-prefixed ActionNotSupported fault",
			body: `<SOAP-ENV:Envelope xmlns:SOAP-ENV="http://www.w3.org/2003/05/soap-envelope">
				<SOAP-ENV:Body>
					<SOAP-ENV:Fault>
						<SOAP-ENV:Code>
							<SOAP-ENV:Subcode>
								<SOAP-ENV:Value>ter:ActionNotSupported</SOAP-ENV:Value>
							</SOAP-ENV:Subcode>
						</SOAP-ENV:Code>
						<SOAP-ENV:Reason>
							<SOAP-ENV:Text>Action not implemented</SOAP-ENV:Text>
						</SOAP-ENV:Reason>
					</SOAP-ENV:Fault>
				</SOAP-ENV:Body>
			</SOAP-ENV:Envelope>`,
			wantSubcode: "ter:ActionNotSupported",
			wantReason:  "Action not implemented",
		},
		{
			name: "s-prefixed namespace fault",
			body: `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope">
				<s:Body>
					<s:Fault>
						<s:Code>
							<s:Subcode>
								<s:Value>ter:Namespace</s:Value>
							</s:Subcode>
						</s:Code>
						<s:Reason><s:Text>wrong namespace</s:Text></s:Reason>
					</s:Fault>
				</s:Body>
			</s:Envelope>`,
			wantSubcode: "ter:Namespace",
			wantReason:  "wrong namespace",
		},
		{
			name: "fault with subcode but no reason",
			body: `<env:Fault>
				<env:Code><env:Subcode><env:Value>ter:OperationProhibited</env:Value></env:Subcode></env:Code>
			</env:Fault>`,
			wantSubcode: "ter:OperationProhibited",
		},
		{
			name: "fault with reason but no subcode",
			body: `<env:Fault>
				<env:Reason><env:Text>generic error</env:Text></env:Reason>
			</env:Fault>`,
			wantReason: "generic error",
		},
		{
			name:    "fault marker but neither subcode nor reason parseable",
			body:    `<env:Fault></env:Fault>`,
			wantNil: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseSOAPFault(tt.body)
			if tt.wantNil {
				if got != nil {
					t.Fatalf("parseSOAPFault returned %+v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("parseSOAPFault returned nil, want non-nil")
			}
			if got.Subcode != tt.wantSubcode {
				t.Errorf("Subcode = %q, want %q", got.Subcode, tt.wantSubcode)
			}
			if got.Reason != tt.wantReason {
				t.Errorf("Reason = %q, want %q", got.Reason, tt.wantReason)
			}
		})
	}
}

func TestSOAPFaultErrorOperatorHint(t *testing.T) {
	tests := []struct {
		subcode string
		want    bool // whether a hint should be present
	}{
		{"ter:NotAuthorized", true},
		{"ter:NotSupported", true},
		{"ter:ActionNotSupported", true},
		{"ter:OperationProhibited", true},
		{"ter:Namespace", true},
		{"ter:CompletelyUnknown", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.subcode, func(t *testing.T) {
			f := &SOAPFaultError{Subcode: tt.subcode}
			hint := f.OperatorHint()
			if (hint != "") != tt.want {
				t.Errorf("OperatorHint() = %q, wantPresent=%v", hint, tt.want)
			}
		})
	}
}

func TestSOAPFaultErrorString(t *testing.T) {
	f := &SOAPFaultError{Subcode: "ter:NotAuthorized", Reason: "bad creds"}
	got := f.Error()
	if !strings.Contains(got, "ter:NotAuthorized") || !strings.Contains(got, "bad creds") {
		t.Errorf("Error() = %q, want subcode and reason", got)
	}
	// Recognized subcode should also include the operator hint.
	if !strings.Contains(got, "credentials") {
		t.Errorf("Error() = %q, want operator hint for known subcode", got)
	}
}

func TestClassifyRawError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want ErrorClass
	}{
		{"401 status text", errors.New("got status 401"), ErrAuthFailed},
		{"unauthorized literal", errors.New("HTTP unauthorized"), ErrAuthFailed},
		{"net.Error timeout", &timeoutError{}, ErrTimeout},
		{"context deadline string", errors.New("context deadline exceeded"), ErrTimeout},
		{"econnrefused syscall", syscall.ECONNREFUSED, ErrConnectionRefused},
		{"connection refused string", errors.New("dial tcp: connection refused"), ErrConnectionRefused},
		{"enetunreach syscall", syscall.ENETUNREACH, ErrUnreachable},
		{"no route to host", errors.New("no route to host"), ErrUnreachable},
		{"action not supported", errors.New("action not supported"), ErrUnsupported},
		{"unknown junk", errors.New("something else"), ErrUnknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := classifyRawError(tt.err); got != tt.want {
				t.Errorf("classifyRawError(%v) = %s, want %s", tt.err, got, tt.want)
			}
		})
	}
}

func TestClassifyError(t *testing.T) {
	if err := classifyError("op", nil); err != nil {
		t.Errorf("classifyError(_, nil) = %v, want nil", err)
	}
	wrapped := classifyError("DeviceInfo", syscall.ECONNREFUSED)
	var ae *AdapterError
	if !errors.As(wrapped, &ae) {
		t.Fatalf("classifyError did not return *AdapterError, got %T", wrapped)
	}
	if ae.Operation != "DeviceInfo" {
		t.Errorf("Operation = %q, want %q", ae.Operation, "DeviceInfo")
	}
	if ae.Class != ErrConnectionRefused {
		t.Errorf("Class = %s, want %s", ae.Class, ErrConnectionRefused)
	}
	if !errors.Is(wrapped, syscall.ECONNREFUSED) {
		t.Errorf("Unwrap chain does not preserve original error")
	}
}

// FuzzParseSOAPFault exercises the regex-based SOAP fault parser against
// arbitrary inputs. Invariant: parseSOAPFault must never panic and any
// returned *SOAPFaultError must have at least one of Subcode/Reason set.
func FuzzParseSOAPFault(f *testing.F) {
	seeds := []string{
		"",
		"<env:Fault/>",
		`<env:Fault><env:Code><env:Subcode><env:Value>ter:NotAuthorized</env:Value></env:Subcode></env:Code></env:Fault>`,
		`<s:Fault><s:Reason><s:Text>boom</s:Text></s:Reason></s:Fault>`,
		`<SOAP-ENV:Fault><SOAP-ENV:Code><SOAP-ENV:Subcode><SOAP-ENV:Value>ter:Namespace</SOAP-ENV:Value></SOAP-ENV:Subcode></SOAP-ENV:Code></SOAP-ENV:Fault>`,
		`<Fault><Subcode><Value>x</Value></Subcode></Fault>`,
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, data string) {
		got := parseSOAPFault(data)
		if got == nil {
			return
		}
		if got.Subcode == "" && got.Reason == "" {
			t.Errorf("parseSOAPFault returned non-nil with empty subcode and reason: %+v", got)
		}
		// Error() and OperatorHint() must also be panic-free for any parsed fault.
		_ = got.Error()
		_ = got.OperatorHint()
	})
}

// timeoutError satisfies net.Error with Timeout()=true so we can exercise the
// errors.As branch in classifyRawError without needing a real syscall.
type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return false }

// Compile-time check that timeoutError satisfies net.Error.
var _ net.Error = timeoutError{}
