package cli

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/esistegalaber/build-bruh-cli/internal/api"
)

// Output formats of -o/--output.
const (
	outputText = "text"
	outputJSON = "json"
)

// options are the persistent flags of the root command, shared by every command.
type options struct {
	url    string
	output string
	caCert string
	// tokenFile is the file with the Team's token. The token itself is never a flag value, because a flag shows up in
	// ps, in the shell history and in CI logs.
	tokenFile string
	timeout   time.Duration
}

func (o *options) addFlags(root *cobra.Command) {
	flags := root.PersistentFlags()
	flags.StringVar(&o.url, "url", "", "root URL of the Build Bruh instance, e.g. https://bruh.example.com (or $"+envURL+")")
	flags.StringVarP(&o.output, "output", "o", outputText, "output format: text or json")
	flags.StringVar(&o.caCert, "ca-cert", "", "PEM file with a CA certificate to trust in addition to the system's (or $"+envCACert+")")
	flags.StringVar(&o.tokenFile, "token-file", "", "file with the Team's token, sent as a Bearer token (or set $"+envToken+" to the token)")
	flags.DurationVar(&o.timeout, "timeout", defaultTimeout, "how long to wait for the API before giving up (exit code 3)")
}

// connect validates the flags (and the variables behind them) and returns what a command needs to call the API.
func (o *options) connect(cmd *cobra.Command) (*instance, error) {
	path := cmd.CommandPath()
	fail := func(format string, args ...any) (*instance, error) {
		return nil, usageError(path, format, args...)
	}

	if o.output != outputText && o.output != outputJSON {
		return fail("invalid --output %q: use %s or %s", o.output, outputText, outputJSON)
	}
	if o.timeout <= 0 {
		return fail("invalid --timeout %s: it must be positive", o.timeout)
	}
	rawURL := fromFlagOrEnv(cmd, "url", o.url, envURL)
	if rawURL == "" {
		return fail("no instance URL: pass --url or set %s", envURL)
	}
	base, err := parseInstanceURL(rawURL)
	if err != nil {
		return fail("invalid --url %q: %s", rawURL, err)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone() // proxies from the environment
	if caFile := fromFlagOrEnv(cmd, "ca-cert", o.caCert, envCACert); caFile != "" {
		pool, err := certPoolWith(caFile)
		if err != nil {
			return fail("invalid --ca-cert \"%s\": %s", caFile, err)
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	token, err := o.token(cmd)
	if err != nil {
		return fail("%s", err)
	}
	httpClient := &http.Client{Transport: retryOnConflict{next: transport}, Timeout: o.timeout}
	client, err := api.NewClientWithResponses(base, api.WithHTTPClient(httpClient), api.WithRequestEditorFn(bearer(token)))
	if err != nil {
		return fail("invalid --url %q: %s", rawURL, err)
	}
	return &instance{client: client, url: base, timeout: o.timeout, output: o.output, commandPath: path}, nil
}

// token is the Team's token: the content of --token-file if that was given, else $BRUH_TOKEN, trimmed.
func (o *options) token(cmd *cobra.Command) (string, error) {
	if cmd.Flags().Changed("token-file") {
		content, err := os.ReadFile(o.tokenFile)
		if err != nil {
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				err = pathErr.Err
			}
			return "", fmt.Errorf("invalid --token-file \"%s\": %w", o.tokenFile, err)
		}
		token := strings.TrimSpace(string(content))
		if token == "" {
			return "", fmt.Errorf("invalid --token-file \"%s\": the file is empty", o.tokenFile)
		}
		return token, nil
	}
	if token := strings.TrimSpace(os.Getenv(envToken)); token != "" {
		return token, nil
	}
	return "", errors.New("no token: set " + envToken + " or pass --token-file")
}

// bearer sends the token with every request of the generated client.
func bearer(token string) api.RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		req.Header.Set("Authorization", "Bearer "+token)
		return nil
	}
}

// fromFlagOrEnv is the flag's value if it was given, else the variable's, else the flag's default.
func fromFlagOrEnv(cmd *cobra.Command, flag, value, env string) string {
	if cmd.Flags().Changed(flag) {
		return value
	}
	if v := os.Getenv(env); v != "" {
		return v
	}
	return value
}

// parseInstanceURL accepts an absolute http or https URL with a host and returns it without a trailing slash.
func parseInstanceURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("not a URL")
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("it must be an absolute http or https URL, e.g. https://bruh.example.com")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("it must be the instance's root, without query or fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// certPoolWith returns the system's certificate pool plus the certificates in the PEM file.
func certPoolWith(file string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(file)
	if err != nil {
		var pathErr *os.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		return nil, err
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("the file holds no PEM certificate")
	}
	return pool, nil
}
