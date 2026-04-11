// Package httpx provides bounded HTTP response helpers for camera protocol
// adapters. Camera devices must not be able to exhaust process memory by
// returning an oversized body, so every adapter reads through ReadAll rather
// than calling io.ReadAll directly.
package httpx

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
)

// MaxResponseBytes is the upper bound on an accepted HTTP response body.
// Camera management protocols (ONVIF SOAP, ISAPI, CGI, JSON-RPC) return small
// payloads; anything larger than this is treated as malformed.
const MaxResponseBytes = 1 << 20 // 1 MiB

// ReadAll reads up to MaxResponseBytes+1 bytes from r and returns the first
// MaxResponseBytes bytes, or an error if the body exceeds that limit.
func ReadAll(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read response body: %w", err)
	}
	if len(data) > MaxResponseBytes {
		return nil, fmt.Errorf("response body exceeds %d bytes", MaxResponseBytes)
	}
	return data, nil
}

// DecodeXML reads an HTTP response body (bounded by MaxResponseBytes) and
// decodes it as XML into v. The caller retains responsibility for closing
// resp.Body.
func DecodeXML(resp *http.Response, v any) error {
	data, err := ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if err := xml.Unmarshal(data, v); err != nil {
		return fmt.Errorf("decode xml: %w", err)
	}
	return nil
}

// DecodeJSON reads an HTTP response body (bounded by MaxResponseBytes) and
// decodes it as JSON into v. The caller retains responsibility for closing
// resp.Body.
func DecodeJSON(resp *http.Response, v any) error {
	data, err := ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("decode json: %w", err)
	}
	return nil
}
