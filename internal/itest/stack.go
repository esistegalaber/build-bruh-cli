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
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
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

	// The API image is amd64 only and runs emulated on Apple Silicon, where its start (Flyway) takes a while.
	platform       = "linux/amd64"
	startupTimeout = 4 * time.Minute
)

var apiURL string

// URL is the root URL of the API that Run started.
func URL() string { return apiURL }

// Token is the secret of a token of the Team the tests work in. Not implemented yet: it returns no token.
func Token() string { return "" }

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
	return m.Run()
}

type stack struct {
	url        string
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
	api, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:           image,
			ImagePlatform:   platform,
			AlwaysPullImage: true, // tags like main move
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
	return s, nil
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
