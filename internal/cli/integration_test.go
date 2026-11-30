//go:build integration

package cli_test

import (
	"os"
	"testing"

	"github.com/esistegalaber/build-bruh-cli/internal/itest"
)

// The integration tests of this package run against a real API that is started once (see internal/itest).
func TestMain(m *testing.M) {
	os.Exit(itest.Run(m))
}
