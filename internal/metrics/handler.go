package metrics

import (
	"crypto/subtle"
	"net/http"

	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const bearerPrefix = "Bearer "

// HandlerOptions configures the metrics listener's handler. An empty Token
// serves the endpoint to anyone who can reach the listener.
type HandlerOptions struct {
	Token       string
	ReportError func(error)
}

type errorLog func(error)

func (log errorLog) Println(values ...any) {
	for _, value := range values {
		if err, ok := value.(error); ok {
			log(err)
		}
	}
}

func (r *Registry) Handler(options HandlerOptions) http.Handler {
	opts := promhttp.HandlerOpts{ErrorHandling: promhttp.ContinueOnError, Registry: r.registry}
	if options.ReportError != nil {
		opts.ErrorLog = errorLog(options.ReportError)
	}
	exposition := promhttp.HandlerFor(r.registry, opts)
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", requireBearer(options.Token, exposition))
	return mux
}

func requireBearer(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	want := []byte(bearerPrefix + token)
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		got := []byte(request.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="faultline-metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, request)
	})
}
