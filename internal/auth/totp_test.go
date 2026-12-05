package auth

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

var rfc6238Secret = []byte("12345678901234567890")

// RFC 6238 Appendix B, SHA-1 column. The vectors are eight digits; a six-digit
// code is the same truncated value modulo 10^6, so it is their last six digits.
func TestTOTPCodeMatchesRFC6238Vectors(t *testing.T) {
	for _, vector := range []struct {
		unix int64
		code string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	} {
		if got := totpCode(rfc6238Secret, totpStep(time.Unix(vector.unix, 0))); got != vector.code {
			t.Errorf("totpCode at %d = %s, want %s", vector.unix, got, vector.code)
		}
	}
}

func TestMatchTOTPAcceptsOneStepOfSkewEitherWay(t *testing.T) {
	now := time.Unix(1111111111, 0)
	current := totpStep(now)
	for _, test := range []struct {
		name   string
		offset int64
		ok     bool
	}{
		{"two steps behind", -2, false},
		{"one step behind", -1, true},
		{"current step", 0, true},
		{"one step ahead", 1, true},
		{"two steps ahead", 2, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			step, ok := matchTOTP(rfc6238Secret, totpCode(rfc6238Secret, current+test.offset), now)
			if ok != test.ok {
				t.Fatalf("matchTOTP ok = %v, want %v", ok, test.ok)
			}
			if ok && step != current+test.offset {
				t.Fatalf("matchTOTP step = %d, want %d", step, current+test.offset)
			}
		})
	}
}

func TestMatchTOTPRejectsMalformedCodes(t *testing.T) {
	now := time.Unix(1111111111, 0)
	valid := totpCode(rfc6238Secret, totpStep(now))
	for _, code := range []string{"", valid[:5], valid + "0", "12345a", "１２３４５６"} {
		if _, ok := matchTOTP(rfc6238Secret, code, now); ok {
			t.Errorf("matchTOTP(%q) ok = true, want false", code)
		}
	}
}

func TestTOTPURICarriesTheSecretAndParameters(t *testing.T) {
	uri, err := url.Parse(totpURI("ann+ops@example.com", rfc6238Secret))
	if err != nil {
		t.Fatalf("parse uri: %v", err)
	}
	if uri.Scheme != "otpauth" || uri.Host != "totp" {
		t.Fatalf("uri = %s, want otpauth://totp/...", uri)
	}
	if label := strings.TrimPrefix(uri.Path, "/"); label != "Faultline:ann+ops@example.com" {
		t.Fatalf("label = %q", label)
	}
	query := uri.Query()
	want := map[string]string{
		"secret": "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", "issuer": "Faultline",
		"algorithm": "SHA1", "digits": "6", "period": "30",
	}
	for key, value := range want {
		if query.Get(key) != value {
			t.Errorf("%s = %q, want %q", key, query.Get(key), value)
		}
	}
}
