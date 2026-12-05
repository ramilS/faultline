package ingest

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
)

// MaxSecurityReportBytes caps a security report request body; it matches
// Relay's default max_event_size, which bounds Sentry's security endpoint.
const MaxSecurityReportBytes = 1 << 20

const (
	cspLogger          = "csp"
	reportTypeCSP      = "csp-violation"
	contentTypeCSP     = "application/csp-report"
	contentTypeJSON    = "application/json"
	contentTypeReports = "application/reports+json"
)

func (h *Handler) ServeSecurity(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	outcome := h.admitSecurity(w, r)
	outcome.Elapsed = time.Since(started)
	h.observer.EnvelopeServed(outcome)
}

func (h *Handler) admitSecurity(w http.ResponseWriter, r *http.Request) EnvelopeOutcome {
	projectID, ok := ProjectIDFromPath(r.PathValue("project_id"))
	publicKey := SentryKeyFromRequest(r)
	if !ok || publicKey == "" {
		writeSentryError(w, http.StatusUnauthorized, "invalid credentials")
		return EnvelopeOutcome{Rejection: RejectionAuth}
	}
	info, rejection, ok := h.admitSentryKey(w, r, publicKey, projectID)
	if !ok {
		return EnvelopeOutcome{Rejection: rejection}
	}
	if !isSecurityContentType(r.Header.Get("Content-Type")) {
		writeSentryError(w, http.StatusUnsupportedMediaType, "unsupported content type")
		return EnvelopeOutcome{Rejection: RejectionParse}
	}

	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxSecurityReportBytes))
	if err != nil {
		err = wrapDecodeError(err)
		writeSentryDecodeError(w, err)
		return EnvelopeOutcome{Rejection: decodeRejection(err)}
	}
	query := r.URL.Query()
	envelope, captured, err := DecodeSecurityReports(payload, SecurityReportContext{
		UserAgent:   r.Header.Get("User-Agent"),
		Environment: query.Get("sentry_environment"),
		Release:     query.Get("sentry_release"),
	})
	if err != nil {
		writeSentryDecodeError(w, err)
		return EnvelopeOutcome{Rejection: decodeRejection(err)}
	}
	return h.acceptSentryEnvelope(w, r, info, envelope, captured)
}

// isSecurityContentType accepts the media types Relay's security endpoint
// does: report-uri posts application/csp-report, report-to posts
// application/reports+json.
func isSecurityContentType(header string) bool {
	mediaType, _, err := mime.ParseMediaType(header)
	if err != nil {
		return false
	}
	switch mediaType {
	case contentTypeCSP, contentTypeJSON, contentTypeReports:
		return true
	}
	return false
}

type SecurityReportContext struct {
	UserAgent   string
	Environment string
	Release     string
}

type reportingAPIReport struct {
	Type      string          `json:"type"`
	URL       string          `json:"url"`
	UserAgent string          `json:"user_agent"`
	Body      json.RawMessage `json:"body"`
}

type legacyCSPReport struct {
	CSPReport json.RawMessage `json:"csp-report"`
	reportingAPIReport
}

type cspViolation struct {
	report    sentryCSP
	userAgent string
}

func DecodeSecurityReports(payload []byte, context SecurityReportContext) (SentryEnvelope, []byte, error) {
	violations, err := decodeViolations(bytes.TrimSpace(payload))
	if err != nil {
		return SentryEnvelope{}, nil, err
	}
	kept := violations[:0]
	for _, violation := range violations {
		if !isBrowserNoise(violation.report) {
			kept = append(kept, violation)
		}
	}
	if len(kept) > MaxEvents {
		return SentryEnvelope{}, nil, fmt.Errorf("%w: more than %d reports", ErrTooLarge, MaxEvents)
	}
	captured, err := securityEnvelopeBytes(kept, context)
	if err != nil {
		return SentryEnvelope{}, nil, err
	}
	envelope, err := parseSentryEnvelope(captured)
	if err != nil {
		return SentryEnvelope{}, nil, err
	}
	return envelope, captured, nil
}

func decodeViolations(payload []byte) ([]cspViolation, error) {
	if len(payload) == 0 {
		return nil, fmt.Errorf("%w: empty security report", ErrInvalidEnvelope)
	}
	if payload[0] == '[' {
		var batch []reportingAPIReport
		if err := json.Unmarshal(payload, &batch); err != nil {
			return nil, fmt.Errorf("%w: security report: %w", ErrInvalidEnvelope, err)
		}
		violations := make([]cspViolation, 0, len(batch))
		for _, entry := range batch {
			if entry.Type != reportTypeCSP {
				continue
			}
			if violation, err := entry.violation(); err == nil {
				violations = append(violations, violation)
			}
		}
		return violations, nil
	}
	var single legacyCSPReport
	if err := json.Unmarshal(payload, &single); err != nil {
		return nil, fmt.Errorf("%w: security report: %w", ErrInvalidEnvelope, err)
	}
	switch {
	case single.CSPReport != nil:
		report, err := decodeCSPBody(single.CSPReport)
		if err != nil {
			return nil, err
		}
		return []cspViolation{{report: report}}, nil
	case single.Type == reportTypeCSP:
		violation, err := single.violation()
		if err != nil {
			return nil, err
		}
		return []cspViolation{violation}, nil
	case single.Type != "":
		return nil, nil
	}
	return nil, fmt.Errorf("%w: not a security report", ErrInvalidEnvelope)
}

func (r reportingAPIReport) violation() (cspViolation, error) {
	report, err := decodeCSPBody(r.Body)
	if err != nil {
		return cspViolation{}, err
	}
	if report.DocumentURI == "" {
		report.DocumentURI = r.URL
	}
	return cspViolation{report: report, userAgent: r.UserAgent}, nil
}

type securityEvent struct {
	EventID     string            `json:"event_id"`
	Logger      string            `json:"logger"`
	Message     string            `json:"message"`
	Environment string            `json:"environment,omitempty"`
	Release     string            `json:"release,omitempty"`
	Tags        map[string]string `json:"tags"`
	Request     securityRequest   `json:"request"`
	CSP         sentryCSP         `json:"csp"`
}

type securityRequest struct {
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

func newSecurityEvent(violation cspViolation, context SecurityReportContext) securityEvent {
	report := violation.report
	headers := map[string]string{}
	if userAgent := cmp.Or(violation.userAgent, context.UserAgent); userAgent != "" {
		headers["User-Agent"] = userAgent
	}
	if report.Referrer != "" {
		headers["Referer"] = report.Referrer
	}
	id := uuid.New()
	return securityEvent{
		EventID:     hex.EncodeToString(id[:]),
		Logger:      cspLogger,
		Message:     cspMessage(report),
		Environment: context.Environment,
		Release:     context.Release,
		Tags:        cspTags(report),
		Request:     securityRequest{URL: report.DocumentURI, Headers: headers},
		CSP:         report,
	}
}

func securityEnvelopeBytes(violations []cspViolation, context SecurityReportContext) ([]byte, error) {
	var buffer bytes.Buffer
	buffer.WriteString("{}\n")
	for _, violation := range violations {
		payload, err := json.Marshal(newSecurityEvent(violation, context))
		if err != nil {
			return nil, errors.Join(ErrInvalidEnvelope, err)
		}
		buffer.WriteString(`{"type":"` + ItemTypeEvent + `","length":` + strconv.Itoa(len(payload)) + "}\n")
		buffer.Write(payload)
		buffer.WriteByte('\n')
	}
	return buffer.Bytes(), nil
}
