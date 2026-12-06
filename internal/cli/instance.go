package cli

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

// instance is a Build Bruh instance to call, set up from the flags by options.connect.
type instance struct {
	client      *api.ClientWithResponses
	url         string
	timeout     time.Duration
	output      string
	commandPath string
}

// response is what every generated response type offers.
type response interface {
	GetBody() []byte
	StatusCode() int
}

// check turns what a call returned into the typed errors with the exit codes: nil if the API answered 200.
func (in *instance) check(resp response, err error) error {
	if err != nil {
		return in.callError(err)
	}
	status := resp.StatusCode()
	switch {
	case status == http.StatusOK:
		return nil
	case status == http.StatusConflict && isConflict(resp.GetBody()):
		// The transport has already sent the request twice: a retry by the pipeline may well succeed.
		return unavailable("%s", exceptionInfo(resp.GetBody()))
	case status >= 400 && status < 500:
		if info := exceptionInfo(resp.GetBody()); info != "" {
			return refused("%s", info)
		}
		return refused("%s answered %s", in.url, statusLine(status))
	case status >= 500:
		return unavailable("%s answered %s", in.url, statusLine(status))
	default:
		return refused("unexpected response from %s: %s", in.url, statusLine(status))
	}
}

// statusLine is "404 Not Found". It doesn't take the response's own line, which lacks the text over HTTP/2
// and with some servers.
func statusLine(status int) string {
	return strings.TrimSpace(fmt.Sprintf("%d %s", status, http.StatusText(status)))
}

// exceptionInfo is "<message> (<description>)" from the API's IExceptionInfo, or "" if the body isn't one.
func exceptionInfo(body []byte) string {
	var info api.IExceptionInfo
	if json.Unmarshal(body, &info) != nil || info.Message == nil || *info.Message == "" {
		return ""
	}
	if info.Description == nil || *info.Description == "" {
		return *info.Message
	}
	return fmt.Sprintf("%s (%s)", *info.Message, *info.Description)
}

// callError classifies an error from the client: a certificate that is rejected is a configuration problem (2),
// a connection that fails or times out is unavailable (3), and a response that can't be read is refused (1).
func (in *instance) callError(err error) error {
	var unknownAuthority x509.UnknownAuthorityError
	var invalidCert x509.CertificateInvalidError
	var hostname x509.HostnameError
	var verification *tls.CertificateVerificationError
	if errors.As(err, &unknownAuthority) || errors.As(err, &invalidCert) || errors.As(err, &hostname) ||
		errors.As(err, &verification) {
		return usageError(in.commandPath, "%s presented a certificate that isn't trusted: %s (--ca-cert adds a CA)",
			in.url, cause(err))
	}
	var netErr net.Error
	var urlErr *url.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return unavailable("cannot reach %s: timed out after %s", in.url, in.timeout)
	case errors.As(err, &urlErr) || errors.As(err, &netErr) || errors.Is(err, io.ErrUnexpectedEOF):
		return unavailable("cannot reach %s: %s", in.url, cause(err))
	default:
		return refused("unexpected response from %s: %s", in.url, err)
	}
}

// cause is the error without the request, which url.Error prints first.
func cause(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

// printJSON writes a response body, indented, for -o json.
func printJSON(out io.Writer, body []byte) error {
	var indented bytes.Buffer
	if err := json.Indent(&indented, body, "", "  "); err != nil {
		return refused("the response isn't JSON: %s", err)
	}
	indented.WriteByte('\n')
	_, err := out.Write(indented.Bytes())
	return err
}
