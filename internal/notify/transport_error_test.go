package notify

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func rawAnswer(t *testing.T, answer string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			request, err := http.ReadRequest(bufio.NewReader(connection))
			if err == nil {
				_, _ = io.Copy(io.Discard, request.Body)
				_, _ = io.WriteString(connection, strings.ReplaceAll(answer, "{path}", request.URL.Path))
			}
			_ = connection.Close()
		}
	}()
	return "http://" + listener.Addr().String()
}

func TestAnAnswerThatIsNotHTTPIsNeverQuoted(t *testing.T) {
	for name, answer := range map[string]string{
		"no status line":  "{path} TypeError: checkout\r\n\r\n",
		"bad status code": "HTTP/1.1 {path} TypeError\r\n\r\n",
		"bad header":      "HTTP/1.1 200 OK\r\n{path} TypeError\r\n\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			target := rawAnswer(t, answer) + "/services/s3cretXYZ9"

			_, err := loopbackSender(SenderOptions{}).Send(t.Context(), Destination{Kind: KindSlack, Target: target}, sampleNotification, 1)

			failure, ok := errors.AsType[*SendError](err)
			if !ok || failure.Permanent || failure.Message != "slack: the destination did not answer with valid HTTP" {
				t.Fatalf("Send = %v, want a general message", err)
			}
		})
	}
}

func TestAProxyThatRefusesTheTunnelIsNamedWithoutItsText(t *testing.T) {
	proxy := rawAnswer(t, "HTTP/1.1 407 TypeError\r\n\r\n")
	sender := directProxySender()
	sender.telegramAPI = "https://api.telegram.test"

	_, err := sender.Send(t.Context(), telegramDestinationVia(proxy), sampleNotification, 1)

	if err == nil || err.Error() != "telegram: the proxy answered HTTP 407" {
		t.Fatalf("Send = %v, want the proxy's status", err)
	}
}

func TestAnUntrustedCertificateIsExplained(t *testing.T) {
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)

	_, err := NewSender(SenderOptions{Client: &http.Client{Transport: &http.Transport{}}}).
		Send(t.Context(), Destination{Kind: KindWebhook, Target: server.URL}, sampleNotification, 1)

	if err == nil || !strings.HasPrefix(err.Error(), "webhook: tls: failed to verify certificate") {
		t.Fatalf("Send = %v, want the certificate error", err)
	}
}

type slowError struct{}

func (slowError) Error() string   { return `malformed "TypeError" (Client.Timeout exceeded)` }
func (slowError) Timeout() bool   { return true }
func (slowError) Temporary() bool { return true }

func TestTransportErrorKeepsWhatHelpsAndBlanksTheSecrets(t *testing.T) {
	destination := Destination{Kind: KindSlack, Target: "https://hooks.example/services/s3cretXYZ9"}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"connection refused": {&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, "dial tcp: connection refused"},
		"wrapped by text that quotes": {fmt.Errorf("quoted TypeError: %w", &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")}),
			"read tcp: connection reset by peer"},
		"unknown host": {&net.DNSError{Err: "no such host", Name: "hooks.example"}, "lookup hooks.example: no such host"},
		"not TLS":      {tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}, "tls: first record does not look like a TLS handshake"},
		"plain HTTP":   {http.ErrSchemeMismatch, http.ErrSchemeMismatch.Error()},
		"timeout":      {slowError{}, "timed out waiting for the destination"},
		"canceled":     {context.Canceled, "context canceled"},
		"closed":       {io.EOF, "the destination closed the connection before it finished its answer"},
		"cut short":    {io.ErrUnexpectedEOF, "the destination closed the connection before it finished its answer"},
		"a secret":     {&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("no route to s3cretXYZ9")}, "dial tcp: no route to [redacted]"},
	} {
		t.Run(name, func(t *testing.T) {
			got := transportError("slack", destination, &url.Error{Op: "Post", URL: destination.Target, Err: tc.err})

			if got.Message != "slack: "+tc.want || got.Permanent {
				t.Fatalf("transportError = %+v, want %q", got, tc.want)
			}
		})
	}
}
