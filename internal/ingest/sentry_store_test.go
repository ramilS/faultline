package ingest

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ramilS/faultline/internal/storage"
)

const storeEventPayload = `{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","level":"error","message":"boom"}`

func storeRequest(key string, body io.Reader) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/api/1/store/", body)
	request.SetPathValue("project_id", "1")
	if key != "" {
		request.Header.Set("X-Sentry-Auth", "Sentry sentry_version=7, sentry_client=raven-python/6.10.0, sentry_key="+key)
	}
	return request
}

func newStoreHandler(dispatch Dispatcher, observer Observer) *Handler {
	store := &fakeKeyStore{info: KeyInfo{ProjectID: 1, PublicKey: testPublicKey, RateLimitRPS: 1000, RateLimitBurst: 1000}}
	return NewHandlerWithOptions(HandlerOptions{Store: store, Now: (&testClock{now: cacheBase}).Now, Dispatch: dispatch, Observer: observer})
}

func responseID(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response %q: %v", recorder.Body, err)
	}
	id, _ := response["id"].(string)
	return id
}

func compress(t *testing.T, encoding, payload string) io.Reader {
	t.Helper()
	var buffer bytes.Buffer
	var writer io.WriteCloser
	switch encoding {
	case "gzip":
		writer = gzip.NewWriter(&buffer)
	case "deflate":
		writer = zlib.NewWriter(&buffer)
	default:
		return strings.NewReader(payload)
	}
	if _, err := writer.Write([]byte(payload)); err != nil {
		t.Fatalf("compress: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("compress close: %v", err)
	}
	return &buffer
}

func TestServeStoreDispatchesTheEventAndEchoesItsID(t *testing.T) {
	for _, encoding := range []string{"", "gzip", "deflate"} {
		t.Run("encoding "+encoding, func(t *testing.T) {
			dispatched := &dispatchRecorder{}
			observer := &recordingObserver{}
			request := storeRequest(testPublicKey, compress(t, encoding, storeEventPayload))
			if encoding != "" {
				request.Header.Set("Content-Encoding", encoding)
			}
			recorder := httptest.NewRecorder()

			newStoreHandler(dispatched.dispatch, observer).ServeStore(recorder, request)

			if recorder.Code != http.StatusOK || responseID(t, recorder) != "9ec79c33ec9942ab8353589fcb2e04dc" {
				t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
			}
			calls := dispatched.snapshot()
			if len(calls) != 1 || calls[0].projectID != 1 || hex.EncodeToString(calls[0].item.Row.EventID[:]) != "9ec79c33ec9942ab8353589fcb2e04dc" {
				t.Fatalf("dispatch calls = %+v", calls)
			}
			if len(observer.outcomes) != 1 || observer.outcomes[0].Events != 1 || len(observer.outcomes[0].Items) != 1 || observer.outcomes[0].Items[0].Type != ItemTypeEvent {
				t.Fatalf("observed = %+v", observer.outcomes)
			}
		})
	}
}

func TestServeStoreAssignsEachEventWithoutAnIDItsOwn(t *testing.T) {
	dispatched := &dispatchRecorder{}
	handler := newStoreHandler(dispatched.dispatch, nil)
	var ids []string
	for range 2 {
		recorder := httptest.NewRecorder()
		handler.ServeStore(recorder, storeRequest(testPublicKey, strings.NewReader(`{"message":"no id"}`)))
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", recorder.Code, recorder.Body)
		}
		ids = append(ids, responseID(t, recorder))
	}

	calls := dispatched.snapshot()
	if !isHexEventID(ids[0]) || ids[0] == ids[1] || len(calls) != 2 {
		t.Fatalf("ids = %v, dispatch calls = %d, want two distinct ids, both stored", ids, len(calls))
	}
	for index, call := range calls {
		if hex.EncodeToString(call.item.Row.EventID[:]) != ids[index] {
			t.Fatalf("event %d stored as %x, answered as %s", index, call.item.Row.EventID, ids[index])
		}
	}
}

func TestServeStoreTakesTheKeyFromTheQuery(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/1/store/?sentry_version=7&sentry_key="+testPublicKey, strings.NewReader(storeEventPayload))
	request.SetPathValue("project_id", "1")
	recorder := httptest.NewRecorder()

	newStoreHandler(nil, nil).ServeStore(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", recorder.Code, recorder.Body)
	}
}

func TestServeStoreMapsATransactionToSpans(t *testing.T) {
	var spans []storage.SpanRow
	store := &fakeKeyStore{info: KeyInfo{ProjectID: 1, PublicKey: testPublicKey, RateLimitRPS: 1000, RateLimitBurst: 1000}}
	dispatched := &dispatchRecorder{}
	handler := NewHandlerWithOptions(HandlerOptions{
		Store: store, Now: (&testClock{now: cacheBase}).Now, Dispatch: dispatched.dispatch,
		DispatchSpans: func(_ int64, rows []storage.SpanRow) { spans = append(spans, rows...) },
	})
	payload := `{"type":"transaction","event_id":"0123456789abcdef0123456789abcdef","transaction":"GET /cart","start_timestamp":1752580800,"timestamp":1752580801,` +
		`"contexts":{"trace":{"trace_id":"0123456789abcdef0123456789abcdef","span_id":"0123456789abcdef","op":"http.server"}}}`
	recorder := httptest.NewRecorder()

	handler.ServeStore(recorder, storeRequest(testPublicKey, strings.NewReader(payload)))

	if recorder.Code != http.StatusOK || responseID(t, recorder) != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body)
	}
	if len(spans) == 0 || len(dispatched.snapshot()) != 0 {
		t.Fatalf("spans = %d, events = %d, want spans and no error event", len(spans), len(dispatched.snapshot()))
	}
}

func TestServeStoreSpillsAnEnvelopeTheFeederCanDecode(t *testing.T) {
	spiller := &spySpiller{}
	store := &fakeKeyStore{info: KeyInfo{ProjectID: 1, PublicKey: testPublicKey, RateLimitRPS: 1000, RateLimitBurst: 1000}}
	handler := NewHandlerWithOptions(HandlerOptions{Store: store, Now: (&testClock{now: cacheBase}).Now, Spiller: spiller, Durable: true})
	recorder := httptest.NewRecorder()

	handler.ServeStore(recorder, storeRequest(testPublicKey, strings.NewReader(storeEventPayload)))

	if recorder.Code != http.StatusOK || len(spiller.appends) != 1 {
		t.Fatalf("status = %d, appends = %d", recorder.Code, len(spiller.appends))
	}
	replayed, _, err := DecodeSentryEnvelope(bytes.NewReader(spiller.appends[0]), RequestOptions{})
	if err != nil {
		t.Fatalf("replay decode: %v", err)
	}
	parsed, err := EnvelopeFromSentryItems(replayed, cacheBase)
	if err != nil || len(parsed.Events) != 1 || string(replayed.Items[0].Payload) != storeEventPayload {
		t.Fatalf("replayed = %+v, %v", replayed, err)
	}
}

func TestServeStoreRefusals(t *testing.T) {
	for _, tc := range []struct {
		name      string
		key       string
		encoding  string
		origin    string
		body      string
		status    int
		rejection Rejection
	}{
		{name: "no key", body: storeEventPayload, status: http.StatusUnauthorized, rejection: RejectionAuth},
		{name: "unknown key", key: "ghost", body: storeEventPayload, status: http.StatusUnauthorized, rejection: RejectionAuth},
		{name: "unlisted origin", key: testPublicKey, origin: "https://copied-dsn.test", body: storeEventPayload, status: http.StatusForbidden, rejection: RejectionOrigin},
		{name: "unsupported encoding", key: testPublicKey, encoding: "br", body: storeEventPayload, status: http.StatusUnsupportedMediaType, rejection: RejectionParse},
		{name: "not an object", key: testPublicKey, body: `["boom"]`, status: http.StatusBadRequest, rejection: RejectionParse},
		{name: "null", key: testPublicKey, body: `null`, status: http.StatusBadRequest, rejection: RejectionParse},
		{name: "malformed json", key: testPublicKey, body: `{"message":`, status: http.StatusBadRequest, rejection: RejectionParse},
		{name: "bad event id", key: testPublicKey, body: `{"event_id":"nope"}`, status: http.StatusBadRequest, rejection: RejectionParse},
		{name: "corrupt deflate", key: testPublicKey, encoding: "deflate", body: storeEventPayload, status: http.StatusBadRequest, rejection: RejectionParse},
		{name: "too large", key: testPublicKey, body: `{"message":"` + strings.Repeat("a", MaxDecompressedBytes) + `"}`, status: http.StatusRequestEntityTooLarge, rejection: RejectionSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observer := &recordingObserver{}
			store := &fakeKeyStore{info: KeyInfo{ProjectID: 1, PublicKey: testPublicKey, RateLimitRPS: 1000, RateLimitBurst: 1000}}
			if tc.key == "ghost" {
				store = &fakeKeyStore{err: ErrKeyNotFound}
			}
			if tc.origin != "" {
				store.info.AllowedDomains = []string{"app.example.com"}
			}
			dispatched := &dispatchRecorder{}
			handler := NewHandlerWithOptions(HandlerOptions{Store: store, Now: (&testClock{now: cacheBase}).Now, Dispatch: dispatched.dispatch, Observer: observer})
			request := storeRequest(tc.key, strings.NewReader(tc.body))
			request.Header.Set("Content-Encoding", tc.encoding)
			request.Header.Set("Origin", tc.origin)
			recorder := httptest.NewRecorder()

			handler.ServeStore(recorder, request)

			if recorder.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, tc.status, recorder.Body)
			}
			if !strings.Contains(recorder.Body.String(), `"detail":`) || len(dispatched.snapshot()) != 0 {
				t.Fatalf("body = %s, dispatch calls = %d", recorder.Body, len(dispatched.snapshot()))
			}
			if len(observer.outcomes) != 1 || observer.outcomes[0].Rejection != tc.rejection {
				t.Fatalf("observed = %+v, want rejection %q", observer.outcomes, tc.rejection)
			}
		})
	}
}

func TestServeStoreSharesTheKeysRateLimitWithEnvelopes(t *testing.T) {
	handler := newTestSentryHandlerWithRateLimit(t, 1, 1)

	envelope := httptest.NewRecorder()
	handler.ServeSentry(envelope, sentryRequest("1", testPublicKey, sentryEnvelopeBody()))
	stored := httptest.NewRecorder()
	handler.ServeStore(stored, storeRequest(testPublicKey, strings.NewReader(storeEventPayload)))

	if envelope.Code != http.StatusOK || stored.Code != http.StatusTooManyRequests {
		t.Fatalf("envelope status = %d, store status = %d, want 200 then 429", envelope.Code, stored.Code)
	}
	if stored.Header().Get("Retry-After") == "" || stored.Header().Get("X-Sentry-Rate-Limits") == "" {
		t.Fatalf("headers = %v", stored.Header())
	}
}
