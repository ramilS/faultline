package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ramilS/faultline/internal/platform/netguard"
)

const (
	metadataFetchTimeout = 5 * time.Second
	metadataMaxBytes     = 64 << 10
	metadataCacheFor     = 24 * time.Hour
	maxClientNameRunes   = 200
	maxRedirectURIs      = 20
)

type MetadataFetcher interface {
	Fetch(ctx context.Context, documentURL string) ([]byte, error)
}

type HTTPMetadataFetcher struct {
	client *http.Client
}

func NewHTTPMetadataFetcher() *HTTPMetadataFetcher {
	return &HTTPMetadataFetcher{client: netguard.NewClient(netguard.Transport(netguard.Policy{}), metadataFetchTimeout)}
}

func (f *HTTPMetadataFetcher) Fetch(ctx context.Context, documentURL string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, documentURL, http.NoBody)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := f.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", documentURL, response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, metadataMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > metadataMaxBytes {
		return nil, fmt.Errorf("document exceeds %d bytes", metadataMaxBytes)
	}
	return body, nil
}

func isMetadataDocumentClientID(clientID string) bool {
	return strings.HasPrefix(clientID, "https://")
}

func validMetadataDocumentURL(clientID string) (*url.URL, bool) {
	parsed, err := url.Parse(clientID)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
		parsed.Fragment != "" || parsed.Path == "" || parsed.Path == "/" {
		return nil, false
	}
	return parsed, true
}

type metadataDocument struct {
	ClientID                string   `json:"client_id"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

func parseMetadataDocument(clientID string, body []byte) (Client, error) {
	var document metadataDocument
	if err := json.Unmarshal(body, &document); err != nil {
		return Client{}, fmt.Errorf("%w: not a JSON object", errClientMetadataUnusable)
	}
	if document.ClientID != clientID {
		return Client{}, fmt.Errorf("%w: client_id does not equal the document URL", errClientMetadataUnusable)
	}
	if document.TokenEndpointAuthMethod != "" && document.TokenEndpointAuthMethod != "none" {
		return Client{}, fmt.Errorf("%w: only public clients are supported", errClientMetadataUnusable)
	}
	if err := checkRedirectURIs(document.RedirectURIs); err != nil {
		return Client{}, fmt.Errorf("%w: %w", errClientMetadataUnusable, err)
	}
	parsed, _ := validMetadataDocumentURL(clientID)
	return Client{
		ClientID:     clientID,
		Kind:         ClientKindMetadataDocument,
		Name:         clientName(document.ClientName, parsed.Hostname()),
		RedirectURIs: document.RedirectURIs,
	}, nil
}

func checkRedirectURIs(uris []string) error {
	if len(uris) == 0 || len(uris) > maxRedirectURIs {
		return fmt.Errorf("%w: 1 to %d redirect_uris are required", ErrInvalidRedirectURI, maxRedirectURIs)
	}
	for _, uri := range uris {
		if !validRedirectURI(uri) {
			return fmt.Errorf("%w: redirect URIs must be https, or http on a loopback address", ErrInvalidRedirectURI)
		}
	}
	return nil
}

func clientName(name, fallback string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return fallback
	}
	if utf8.RuneCountInString(name) > maxClientNameRunes {
		return string([]rune(name)[:maxClientNameRunes])
	}
	return name
}

func (s *Service) metadataClient(ctx context.Context, clientID string) (Client, error) {
	if _, ok := validMetadataDocumentURL(clientID); !ok {
		return Client{}, fmt.Errorf("%w: client_id must be an https URL with a path", errClientMetadataUnusable)
	}
	cached, err := s.repository.FindClient(ctx, clientID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Client{}, err
	}
	if err == nil && cached.Kind == ClientKindMetadataDocument && cached.FetchedAt != nil && s.now().Sub(*cached.FetchedAt) < metadataCacheFor {
		return cached, nil
	}
	body, err := s.fetcher.Fetch(ctx, clientID)
	if err != nil {
		return Client{}, fmt.Errorf("%w: %w", errClientMetadataUnfetched, err)
	}
	client, err := parseMetadataDocument(clientID, body)
	if err != nil {
		return Client{}, err
	}
	fetchedAt := s.now().UTC()
	client.FetchedAt = &fetchedAt
	saved, err := s.repository.SaveMetadataClient(ctx, client)
	if err != nil {
		return Client{}, fmt.Errorf("save client metadata: %w", err)
	}
	return saved, nil
}
