package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

// conflictPause returns how long to wait before the one retry after a conflict: a random 100 to 300 ms, so the retry
// doesn't meet the same competing write again. Tests replace it to wait no time.
var conflictPause = func() time.Duration {
	return 100*time.Millisecond + rand.N(200*time.Millisecond)
}

// retryOnConflict is an http.RoundTripper that sends a request once more, after a short pause, when the API answers
// it with 409 and the key "conflict". Nothing was stored then, so sending the same request again is safe. The answer to
// the second request is returned as it is, so a second conflict reaches the command. Any other answer, and a request
// whose body can't be replayed, is passed through untouched.
type retryOnConflict struct {
	next http.RoundTripper
}

func (r retryOnConflict) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusConflict {
		return resp, err
	}
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if readErr != nil || !isConflict(body) {
		return resp, nil
	}
	again, ok := replay(req)
	if !ok {
		return resp, nil
	}
	timer := time.NewTimer(conflictPause())
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	return r.next.RoundTrip(again)
}

// replay is a copy of the request with a fresh body, or false if the body can't be read again.
func replay(req *http.Request) (*http.Request, bool) {
	again := req.Clone(req.Context())
	if req.Body == nil || req.Body == http.NoBody {
		return again, true
	}
	if req.GetBody == nil {
		return nil, false
	}
	body, err := req.GetBody()
	if err != nil {
		return nil, false
	}
	again.Body = body
	return again, true
}

// isConflict reports whether a 409 body is the API's IExceptionInfo with the key "conflict".
func isConflict(body []byte) bool {
	var info api.IExceptionInfo
	return json.Unmarshal(body, &info) == nil && info.Key != nil && *info.Key == api.IExceptionInfoKeyConflict
}
