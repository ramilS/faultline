package ingest

import "net/http"

// CORS values for the public ingestion edge. The origin is a wildcard: the
// endpoint authenticates on the ingest key alone, reads no cookie, and that key
// is meant to ship inside a browser bundle. A project's allowed domains narrow
// it per key (Handler.admitSentryKey, Handler.RefusesOrigin), which keeps other
// sites that copied the DSN out, not a non-browser caller that sends no Origin.
const (
	corsAllowOrigin   = "*"
	corsAllowMethods  = "POST, OPTIONS"
	corsAllowHeaders  = "Content-Type, Content-Encoding, X-Sentry-Auth"
	corsExposeHeaders = "Retry-After, X-Sentry-Rate-Limits"
	corsMaxAge        = "86400"
)

// OriginGate reports whether a preflight request's origin is refused.
type OriginGate func(*http.Request) bool

// WithCORS lets a browser page post envelopes to next, answering the preflight
// itself. A preflight whose origin refuses reports is answered 403 without any
// CORS grant, so the browser never sends the request; a nil refuses refuses
// nothing. Apply it only to the ingestion endpoints: every other route
// authenticates with an ambient session cookie, for which a wildcard origin
// would be an exfiltration hole.
func WithCORS(next http.Handler, refuses OriginGate) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			if refuses != nil && refuses(r) {
				writeSentryError(w, http.StatusForbidden, "origin not allowed")
				return
			}
			header := w.Header()
			header.Set("Access-Control-Allow-Origin", corsAllowOrigin)
			header.Set("Access-Control-Allow-Methods", corsAllowMethods)
			header.Set("Access-Control-Allow-Headers", corsAllowHeaders)
			header.Set("Access-Control-Max-Age", corsMaxAge)
			w.WriteHeader(http.StatusNoContent)
			return
		}

		header := w.Header()
		header.Set("Access-Control-Allow-Origin", corsAllowOrigin)
		// Neither rate-limit header is on the CORS response-header safelist, so a
		// cross-origin caller reads null for both unless they are exposed — which
		// silently degrades the SDK's backoff to a blind fixed interval, and only
		// under load.
		header.Set("Access-Control-Expose-Headers", corsExposeHeaders)
		next.ServeHTTP(w, r)
	})
}
