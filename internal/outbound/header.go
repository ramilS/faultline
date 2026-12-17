// Package outbound holds the rules shared by everything that sends a request to
// an address a user entered: which URLs and headers are accepted, how a body
// template is rendered, and which parts of an answer may be shown.
package outbound

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	maxHeaders          = 10
	maxHeaderValueBytes = 1024
)

var (
	headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]{1,64}$")
	// reservedHeaders are set by the HTTP client or by Faultline itself.
	reservedHeaders = []string{"host", "content-length", "transfer-encoding", "connection", "keep-alive", "upgrade", "te", "trailer", "user-agent", "proxy-authorization", "proxy-connection"}
)

// Header is a custom request header. Its value is stored like a secret.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// HeaderInput is a header as saved from the dashboard. A nil Value on update
// keeps the value stored under the same name.
type HeaderInput struct {
	Name  string
	Value *string
}

func SendsJSON(headers []Header) bool {
	for _, header := range headers {
		if strings.EqualFold(header.Name, "Content-Type") {
			return strings.Contains(strings.ToLower(header.Value), "json")
		}
	}
	return true
}

// ResolveHeaders fills each header saved without a value from the stored
// header of the same name, and returns the headers that will be sent.
// A stored value is never carried to a new URL: it may be a credential for
// the old one.
func ResolveHeaders(inputs []HeaderInput, stored []Header, targetChanged bool) ([]HeaderInput, []Header, error) {
	if inputs == nil {
		if targetChanged && len(stored) > 0 {
			return nil, nil, errors.New("enter the header values again when changing the URL")
		}
		return nil, stored, nil
	}
	if len(inputs) > maxHeaders {
		return nil, nil, fmt.Errorf("at most %d headers", maxHeaders)
	}
	resolved := make([]HeaderInput, 0, len(inputs))
	effective := make([]Header, 0, len(inputs))
	for _, header := range inputs {
		name := strings.TrimSpace(header.Name)
		if err := validateHeaderName(name, effective); err != nil {
			return nil, nil, err
		}
		value, err := headerValue(name, header.Value, stored, targetChanged)
		if err != nil {
			return nil, nil, err
		}
		resolved = append(resolved, HeaderInput{Name: name, Value: &value})
		effective = append(effective, Header{Name: name, Value: value})
	}
	return resolved, effective, nil
}

func validateHeaderName(name string, earlier []Header) error {
	if !headerName.MatchString(name) {
		return fmt.Errorf("header name %q is not a valid HTTP header name", name)
	}
	lower := strings.ToLower(name)
	if slices.Contains(reservedHeaders, lower) || strings.HasPrefix(lower, "x-faultline-") {
		return fmt.Errorf("header %s is set by Faultline and cannot be overridden", name)
	}
	for _, header := range earlier {
		if strings.EqualFold(header.Name, name) {
			return fmt.Errorf("header %s is listed twice", name)
		}
	}
	return nil
}

func headerValue(name string, value *string, stored []Header, targetChanged bool) (string, error) {
	if value != nil {
		trimmed := strings.TrimSpace(*value)
		if len(trimmed) > maxHeaderValueBytes {
			return "", fmt.Errorf("header %s must be at most %d bytes", name, maxHeaderValueBytes)
		}
		if strings.ContainsFunc(trimmed, func(r rune) bool { return (r < 0x20 && r != '\t') || r == 0x7f }) {
			return "", fmt.Errorf("header %s must not contain control characters", name)
		}
		return trimmed, nil
	}
	if targetChanged {
		return "", fmt.Errorf("enter the value of header %s again when changing the URL", name)
	}
	for _, header := range stored {
		if strings.EqualFold(header.Name, name) {
			return header.Value, nil
		}
	}
	return "", fmt.Errorf("header %s needs a value", name)
}

// EditHeaders applies a change to the headers stored under names, whose values
// stay as they are. It returns nil when nothing changes.
func EditHeaders(names []string, set []Header, remove []string) []HeaderInput {
	named := func(name string) func(string) bool {
		return func(other string) bool { return strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(other)) }
	}
	headers := make([]HeaderInput, 0, len(names)+len(set))
	for _, name := range names {
		replaced := slices.ContainsFunc(set, func(header Header) bool { return named(name)(header.Name) })
		if !replaced && !slices.ContainsFunc(remove, named(name)) {
			headers = append(headers, HeaderInput{Name: name})
		}
	}
	if len(headers) == len(names) && len(set) == 0 {
		return nil
	}
	for _, header := range set {
		headers = append(headers, HeaderInput{Name: header.Name, Value: &header.Value})
	}
	return headers
}
