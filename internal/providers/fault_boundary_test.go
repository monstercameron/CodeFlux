package providers

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
)

// TestAUDIT027_APartialStreamThenFailureIsReportedAndLeavesNoTornState
// covers the provider half of AUDIT-027, reconciling part of M22-036 through
// M22-050 and M22-G03.
//
// internal/providers is reachable but run-live is denied for this packet, so
// this injects at the real transport/adapter seam -- TransportOptions.
// HTTPClient, the seam every adapter already goes through -- with a fake
// http.RoundTripper rather than a real network call. It reproduces
// internal/testfixtures' declared "provider-partial-stream-then-failure"
// scenario: a real SSE event arrives, then the connection fails, entirely
// in-process.
//
// PIPE-035's rule applies here as everywhere else: a returned error alone is
// not the whole assertion. The state this boundary can leave torn is the
// event count and the connection itself -- a stream that silently drops the
// one real event it already delivered, or leaks the response body, would be
// corruption dressed as a clean failure.
func TestAUDIT027_APartialStreamThenFailureIsReportedAndLeavesNoTornState(t *testing.T) {
	const partialSSE = "event: message\ndata: {\"type\":\"content_block_delta\"}\n\n"
	simulatedFailure := errors.New("simulated connection reset mid-stream")
	body := &failAfterPartialBody{
		remaining: bytes.NewReader([]byte(partialSSE)),
		failure:   simulatedFailure,
	}

	transport, err := NewHTTPTransport(TransportOptions{
		HTTPClient: &http.Client{
			Transport: partialThenFailureRoundTripper{body: body},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var mutex sync.Mutex
	var delivered []SSEEvent
	deliver := func(event SSEEvent) error {
		mutex.Lock()
		defer mutex.Unlock()
		delivered = append(delivered, event)
		return nil
	}

	result, streamErr := transport.StreamSSE(context.Background(), HTTPRequest{
		Method:   http.MethodPost,
		Endpoint: "http://127.0.0.1:1/v1/fault-boundary-probe",
		Header:   http.Header{"Content-Type": []string{"application/json"}},
		Body:     []byte(`{}`),
	}, deliver)

	// Reported: the injected fault surfaced as a returned error, not a
	// silently truncated success.
	if streamErr == nil || !errors.Is(streamErr, simulatedFailure) {
		t.Fatalf("StreamSSE returned %v, want the injected connection failure", streamErr)
	}

	// STATE INTACT. The one real event that arrived before the fault was
	// delivered exactly once -- not dropped, not duplicated -- and the
	// transport's own count of what it delivered agrees with what the
	// callback actually received.
	if len(delivered) != 1 {
		t.Fatalf("callback received %d events, want exactly 1 (the one that arrived before the fault)",
			len(delivered))
	}
	if result.EventsDelivered != 1 {
		t.Fatalf("result.EventsDelivered = %d, want 1, want it to match what the callback received",
			result.EventsDelivered)
	}
	if delivered[0].Event != "message" {
		t.Fatalf("delivered event = %#v, want the real pre-fault event", delivered[0])
	}

	// No fabricated bytes: the transport's own accounting of what it read
	// matches exactly what the fake connection actually offered before
	// failing, not the full response the fault interrupted.
	if result.ResponseBytes != int64(len(partialSSE)) {
		t.Fatalf("result.ResponseBytes = %d, want exactly %d (only what was actually read before the fault)",
			result.ResponseBytes, len(partialSSE))
	}

	// No orphaned connection: StreamSSE's own defer closes the response body
	// on every return path, including this one.
	if !body.closed {
		t.Fatal("the response body was not closed after the injected fault -- a leaked provider connection")
	}
}

// partialThenFailureRoundTripper is a fake transport: no DNS, no dial, no
// real provider is ever contacted. It hands back a real HTTP 200 response
// whose body is engineered to fail partway through being read.
type partialThenFailureRoundTripper struct {
	body *failAfterPartialBody
}

func (fake partialThenFailureRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Proto:      "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header:  http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:    fake.body,
		Request: request,
	}, nil
}

// failAfterPartialBody delivers real bytes until they are exhausted, then
// fails every subsequent read with a fixed error -- modelling a connection
// that genuinely delivered part of a stream before dying, rather than one
// that never sent anything.
type failAfterPartialBody struct {
	remaining *bytes.Reader
	failure   error
	closed    bool
}

func (body *failAfterPartialBody) Read(destination []byte) (int, error) {
	if body.remaining.Len() > 0 {
		return body.remaining.Read(destination)
	}
	return 0, body.failure
}

func (body *failAfterPartialBody) Close() error {
	body.closed = true
	return nil
}
