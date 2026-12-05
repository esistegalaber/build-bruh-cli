package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// stubTransport answers each request with the next status, and records the requests with their bodies.
type stubTransport struct {
	statuses []int
	body     string
	bodies   []string
	err      error
}

func (s *stubTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		b, _ := io.ReadAll(req.Body)
		s.bodies = append(s.bodies, string(b))
	} else {
		s.bodies = append(s.bodies, "")
	}
	if s.err != nil {
		return nil, s.err
	}
	status := s.statuses[len(s.bodies)-1]
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(s.body))}, nil
}

func noPause(t *testing.T) {
	t.Helper()
	old := conflictPause
	conflictPause = func() time.Duration { return 0 }
	t.Cleanup(func() { conflictPause = old })
}

func TestConflictPauseIsBetween100And300Milliseconds(t *testing.T) {
	for range 100 {
		if d := conflictPause(); d < 100*time.Millisecond || d >= 300*time.Millisecond {
			t.Fatalf("got %s, want 100 to 300 ms", d)
		}
	}
}

func TestRetryOnConflictReplaysTheBodyAndReturnsTheSecondAnswer(t *testing.T) {
	noPause(t)
	stub := &stubTransport{statuses: []int{409, 200}, body: conflictBody}
	req, _ := http.NewRequest("POST", "http://bruh.test/x", strings.NewReader("payload"))

	resp, err := retryOnConflict{next: stub}.RoundTrip(req)

	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("got %v, %v", resp, err)
	}
	if len(stub.bodies) != 2 || stub.bodies[0] != "payload" || stub.bodies[1] != "payload" {
		t.Errorf("got bodies %q", stub.bodies)
	}
}

func TestRetryOnConflictRetriesARequestWithoutABody(t *testing.T) {
	noPause(t)
	stub := &stubTransport{statuses: []int{409, 200}, body: conflictBody}
	req, _ := http.NewRequest("GET", "http://bruh.test/x", nil)

	resp, err := retryOnConflict{next: stub}.RoundTrip(req)

	if err != nil || resp.StatusCode != 200 || len(stub.bodies) != 2 {
		t.Fatalf("got %v, %v, %d requests", resp, err, len(stub.bodies))
	}
}

func TestRetryOnConflictKeepsTheBodyOfTheSecondConflict(t *testing.T) {
	noPause(t)
	stub := &stubTransport{statuses: []int{409, 409}, body: conflictBody}
	req, _ := http.NewRequest("POST", "http://bruh.test/x", strings.NewReader("payload"))

	resp, err := retryOnConflict{next: stub}.RoundTrip(req)

	if err != nil || resp.StatusCode != 409 || len(stub.bodies) != 2 {
		t.Fatalf("got %v, %v, %d requests", resp, err, len(stub.bodies))
	}
	if got, _ := io.ReadAll(resp.Body); string(got) != conflictBody {
		t.Errorf("got body %q", got)
	}
}

func TestRetryOnConflictDoesNotRetryABodyItCannotReplay(t *testing.T) {
	noPause(t)
	stub := &stubTransport{statuses: []int{409, 200}, body: conflictBody}
	req, _ := http.NewRequest("POST", "http://bruh.test/x", io.NopCloser(strings.NewReader("payload")))

	resp, err := retryOnConflict{next: stub}.RoundTrip(req)

	if err != nil || resp.StatusCode != 409 || len(stub.bodies) != 1 {
		t.Fatalf("got %v, %v, %d requests", resp, err, len(stub.bodies))
	}
	if got, _ := io.ReadAll(resp.Body); string(got) != conflictBody {
		t.Errorf("got body %q", got)
	}
}

func TestRetryOnConflictDoesNotRetryABodyThatFailsToReopen(t *testing.T) {
	noPause(t)
	stub := &stubTransport{statuses: []int{409, 200}, body: conflictBody}
	req, _ := http.NewRequest("POST", "http://bruh.test/x", strings.NewReader("payload"))
	req.GetBody = func() (io.ReadCloser, error) { return nil, errors.New("gone") }

	resp, err := retryOnConflict{next: stub}.RoundTrip(req)

	if err != nil || resp.StatusCode != 409 || len(stub.bodies) != 1 {
		t.Fatalf("got %v, %v, %d requests", resp, err, len(stub.bodies))
	}
}

func TestRetryOnConflictPassesATransportErrorThrough(t *testing.T) {
	noPause(t)
	boom := errors.New("boom")
	stub := &stubTransport{err: boom}
	req, _ := http.NewRequest("GET", "http://bruh.test/x", nil)

	if _, err := (retryOnConflict{next: stub}).RoundTrip(req); !errors.Is(err, boom) || len(stub.bodies) != 1 {
		t.Fatalf("got %v, %d requests", err, len(stub.bodies))
	}
}

func TestRetryOnConflictStopsWaitingWhenTheRequestIsCancelled(t *testing.T) {
	old := conflictPause
	conflictPause = func() time.Duration { return time.Hour }
	t.Cleanup(func() { conflictPause = old })
	stub := &stubTransport{statuses: []int{409, 200}, body: conflictBody}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://bruh.test/x", nil)

	_, err := retryOnConflict{next: stub}.RoundTrip(req)

	if !errors.Is(err, context.DeadlineExceeded) || len(stub.bodies) != 1 {
		t.Fatalf("got %v, %d requests", err, len(stub.bodies))
	}
}

func TestIsConflict(t *testing.T) {
	tests := map[string]bool{
		conflictBody:                true,
		`{"key":"invalid-request"}`: false,
		`{"message":"no key"}`:      false,
		"<h1>Conflict</h1>":         false,
		"":                          false,
	}
	for body, want := range tests {
		if got := isConflict([]byte(body)); got != want {
			t.Errorf("isConflict(%q) = %t, want %t", body, got, want)
		}
	}
}
