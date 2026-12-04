//go:build integration

// Package itest starts a real Build Bruh API for the integration tests, which run by hand (the integration
// workflow in CI, or `go test -count=1 -tags integration ./...` locally) and need Docker.
//
// A test package calls Run from its TestMain: it starts PostgreSQL 18 and the published API image once, runs the
// package's tests against them and stops both. The tests get the API's URL from URL and create their own data
// under unique names (Name), so they don't depend on each other or on an empty database.
package itest

import (
	"context"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/network"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	// DefaultAPIImage is the API under test. BRUH_ITEST_API_IMAGE overrides it, e.g. with a sha-<7> tag or a release.
	DefaultAPIImage = "ghcr.io/esistegalaber/build-bruh-api:main"
	apiImageEnv     = "BRUH_ITEST_API_IMAGE"

	postgresImage = "postgres:18"
	database      = "build_bruh"
	dbUser        = "bruh"
	dbPassword    = "bruh"

	// The published API image is amd64 only and runs emulated on Apple Silicon, where its start (Flyway) takes a while.
	platform       = "linux/amd64"
	startupTimeout = 4 * time.Minute
)

var apiURL string

// URL is the root URL of the API that Run started.
func URL() string { return apiURL }

var token string

// Token is the secret of a token of the Team the tests work in, made by Run after the API started. The tests pass it
// to bruh in BRUH_TOKEN.
func Token() string { return token }

// Name returns a name that is unique to this run, e.g. t-3f9a1c2b, for projects the tests create.
func Name(prefix string) string {
	return fmt.Sprintf("%s-%08x", prefix, rand.Uint32())
}

// Run starts the stack, runs the tests of the package and stops the stack. Use it as
// `func TestMain(m *testing.M) { os.Exit(itest.Run(m)) }`.
func Run(m *testing.M) int {
	ctx := context.Background()
	stack, err := start(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "itest: cannot start the API:", err)
		stack.stop(ctx)
		return 1
	}
	defer stack.stop(ctx)
	apiURL = stack.url
	token = stack.token
	return m.Run()
}

type stack struct {
	url        string
	token      string
	containers []testcontainers.Container
	network    *testcontainers.DockerNetwork
}

// start runs PostgreSQL 18 and the API on one network, with the aliases db and api, and waits until the API is ready.
func start(ctx context.Context) (*stack, error) {
	s := &stack{}
	var err error
	if s.network, err = network.New(ctx); err != nil {
		return s, err
	}

	db, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: postgresImage,
			Env: map[string]string{
				"POSTGRES_DB":       database,
				"POSTGRES_USER":     dbUser,
				"POSTGRES_PASSWORD": dbPassword,
			},
			Networks:       []string{s.network.Name},
			NetworkAliases: map[string][]string{s.network.Name: {"db"}},
			WaitingFor: wait.ForExec([]string{"pg_isready", "-h", "127.0.0.1", "-U", dbUser, "-d", database}).
				WithStartupTimeout(startupTimeout).WithPollInterval(time.Second),
		},
		Started: true,
	})
	if db != nil {
		s.containers = append(s.containers, db)
	}
	if err != nil {
		return s, err
	}

	image := os.Getenv(apiImageEnv)
	if image == "" {
		image = DefaultAPIImage
	}
	// A tag like main moves, so the image is pulled, and the published image is amd64 only. An image that
	// BRUH_ITEST_API_IMAGE names and that exists locally (e.g. one built from a branch) is used as it is.
	pull, imagePlatform := true, platform
	if os.Getenv(apiImageEnv) != "" && existsLocally(ctx, image) {
		pull, imagePlatform = false, ""
	}
	api, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:           image,
			ImagePlatform:   imagePlatform,
			AlwaysPullImage: pull,
			Env: map[string]string{
				"SPRING_DATASOURCE_URL":      "jdbc:postgresql://db:5432/" + database,
				"SPRING_DATASOURCE_USERNAME": dbUser,
				"SPRING_DATASOURCE_PASSWORD": dbPassword,
			},
			ExposedPorts:   []string{"8080/tcp"},
			Networks:       []string{s.network.Name},
			NetworkAliases: map[string][]string{s.network.Name: {"api"}},
			// Ready once Flyway has migrated and the database answers
			WaitingFor: wait.ForHTTP("/actuator/health/readiness").WithPort("8080/tcp").
				WithStatusCodeMatcher(func(status int) bool { return status == http.StatusOK }).
				WithStartupTimeout(startupTimeout),
		},
		Started: true,
	})
	if api != nil {
		s.containers = append(s.containers, api)
	}
	if err != nil {
		return s, err
	}

	host, err := api.Host(ctx)
	if err != nil {
		return s, err
	}
	port, err := api.MappedPort(ctx, "8080/tcp")
	if err != nil {
		return s, err
	}
	s.url = fmt.Sprintf("http://%s:%s", host, port.Port())
	if s.token, err = seedToken(ctx, db); err != nil {
		return s, fmt.Errorf("cannot seed the Team's token: %w", err)
	}
	return s, nil
}

// existsLocally reports whether the Docker daemon has the image already.
func existsLocally(ctx context.Context, image string) bool {
	provider, err := testcontainers.NewDockerProvider()
	if err != nil {
		return false
	}
	defer func() { _ = provider.Close() }()
	_, err = provider.Client().ImageInspect(ctx, image)
	return err == nil
}

// seedToken inserts a user, a Team and a token into the database, as the API's schema has them, and returns the
// token's secret. The secret is random for every run and only its SHA-256 as hex is stored, as the API does it.
func seedToken(ctx context.Context, db testcontainers.Container) (string, error) {
	raw := make([]byte, 32)
	if _, err := cryptorand.Read(raw); err != nil {
		return "", err
	}
	secret := "bruh_" + base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(secret))
	sql := fmt.Sprintf(`
with u as (
  insert into app_user (provider, provider_user_id, login, created_at, last_sign_in_at)
  values ('itest', 1, 'itest-user', now(), now()) returning id),
t as (
  insert into team (provider, provider_id, login, created_at)
  values ('itest', 1, 'itest-team', now()) returning id)
insert into token (team_id, name, prefix, secret_hash, created_by, created_at)
select t.id, 'itest', '%s', '%s', u.id, now() from t, u`, secret[len("bruh_"):len("bruh_")+8], hex.EncodeToString(sum[:]))
	code, out, err := db.Exec(ctx, []string{"psql", "-v", "ON_ERROR_STOP=1", "-U", dbUser, "-d", database, "-c", sql})
	if err != nil {
		return "", err
	}
	if code != 0 {
		msg, _ := io.ReadAll(out)
		return "", fmt.Errorf("psql exited with %d: %s", code, strings.TrimSpace(string(msg)))
	}
	return secret, nil
}

// stop removes the containers (the API first) and the network.
func (s *stack) stop(ctx context.Context) {
	for i := len(s.containers) - 1; i >= 0; i-- {
		_ = testcontainers.TerminateContainer(s.containers[i])
	}
	if s.network != nil {
		_ = s.network.Remove(ctx)
	}
}
