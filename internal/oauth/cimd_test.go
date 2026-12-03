package oauth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ramilS/faultline/internal/platform/netguard"
)

func TestMetadataFetcherReachesPublicAddressesOnly(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	for _, target := range []string{server.URL + "/client.json", "https://10.0.0.1/client.json", "https://169.254.169.254/client.json"} {
		_, err := NewHTTPMetadataFetcher().Fetch(t.Context(), target)
		if !errors.Is(err, netguard.ErrDestinationNotAllowed) {
			t.Errorf("Fetch(%s) = %v, want a refused destination", target, err)
		}
	}
}
