package auth

import (
	"crypto/hmac"
	"crypto/sha1" //nolint:gosec // G505: RFC 6238 TOTP is HMAC-SHA1, the only algorithm authenticator apps support universally.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"time"
)

const (
	totpPeriod      = 30 * time.Second
	totpDigits      = 6
	totpModulus     = 1_000_000
	totpSkewSteps   = 1
	totpSecretBytes = 20
	totpIssuer      = "Faultline"
)

var totpSecretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func totpStep(now time.Time) int64 {
	return now.Unix() / int64(totpPeriod/time.Second)
}

func totpCode(secret []byte, step int64) string {
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(step))
	mac := hmac.New(sha1.New, secret)
	_, _ = mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, value%totpModulus)
}

// matchTOTP returns the step whose code equals code, within ±totpSkewSteps of
// now. Every candidate is compared so the time taken does not reveal which
// step matched.
func matchTOTP(secret []byte, code string, now time.Time) (int64, bool) {
	if !isTOTPCode(code) {
		return 0, false
	}
	current := totpStep(now)
	var matched int64
	found := false
	for offset := int64(-totpSkewSteps); offset <= totpSkewSteps; offset++ {
		step := current + offset
		if subtle.ConstantTimeCompare([]byte(totpCode(secret, step)), []byte(code)) == 1 {
			matched, found = step, true
		}
	}
	return matched, found
}

func isTOTPCode(code string) bool {
	if len(code) != totpDigits {
		return false
	}
	for _, character := range code {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

func totpURI(account string, secret []byte) string {
	query := url.Values{}
	query.Set("secret", totpSecretEncoding.EncodeToString(secret))
	query.Set("issuer", totpIssuer)
	query.Set("algorithm", "SHA1")
	query.Set("digits", fmt.Sprint(totpDigits))
	query.Set("period", fmt.Sprint(int(totpPeriod/time.Second)))
	label := url.PathEscape(totpIssuer + ":" + account)
	return "otpauth://totp/" + label + "?" + query.Encode()
}
