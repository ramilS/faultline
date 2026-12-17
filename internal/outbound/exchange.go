package outbound

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"

	"github.com/ramilS/faultline/internal/platform/netguard"
)

const (
	ContentTypeJSON = "application/json"
	// maxResponseBytes bounds how much of a destination's reply is read.
	maxResponseBytes = 64 << 10
)

type Request struct {
	Method      string
	URL         string
	Body        []byte
	ContentType string
	Headers     http.Header
	UserAgent   string
}

type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Exchange sends request and reads the start of the reply. Its error can quote
// the URL or the reply; show TransportReason instead.
func Exchange(ctx context.Context, client *http.Client, request Request) (Response, error) {
	outgoing, err := http.NewRequestWithContext(ctx, request.Method, request.URL, bytes.NewReader(request.Body))
	if err != nil {
		return Response{}, err
	}
	maps.Copy(outgoing.Header, request.Headers)
	outgoing.Header.Set("Content-Type", request.ContentType)
	outgoing.Header.Set("User-Agent", request.UserAgent)
	response, err := client.Do(outgoing)
	if err != nil {
		return Response{}, err
	}
	reply, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	closeErr := response.Body.Close()
	if err != nil {
		return Response{}, err
	}
	if closeErr != nil {
		return Response{}, closeErr
	}
	return Response{Status: response.StatusCode, Header: response.Header, Body: reply}, nil
}

// TransportReason returns the text only of errors that cannot quote what the
// destination sent: net/http puts a reply it cannot parse into its message, and
// that reply can echo the request.
func TransportReason(err error) string {
	if refused, ok := errors.AsType[*netguard.RefusedDestinationError](err); ok {
		return refused.Error()
	}
	if network, ok := errors.AsType[*net.OpError](err); ok {
		return network.Error()
	}
	if lookup, ok := errors.AsType[*net.DNSError](err); ok {
		return lookup.Error()
	}
	if certificate, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return certificate.Error()
	}
	if record, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return record.Error()
	}
	if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
		return "timed out waiting for the destination"
	}
	switch {
	case errors.Is(err, http.ErrSchemeMismatch):
		return http.ErrSchemeMismatch.Error()
	case errors.Is(err, context.Canceled):
		return context.Canceled.Error()
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "the destination closed the connection before it finished its answer"
	default:
		return "the destination did not answer with valid HTTP"
	}
}
