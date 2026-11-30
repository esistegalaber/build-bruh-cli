// Command apicontract keeps the CLI's copy of the Build Bruh API contract, and the client generated from
// it, in step with build-bruh-api's main:
//
//	go run ./internal/tools/apicontract update   # fetch the contract and regenerate the client
//	go run ./internal/tools/apicontract check    # fail when the copy or the generated client is stale
//
// API_CONTRACT_REF (a branch, tag or commit of build-bruh-api, default main) picks the contract to fetch.
// Run it from anywhere inside the repository.
package main

import (
	"fmt"
	"net/http"
	"os"
	"time"
)

func main() {
	root, err := findRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, "apicontract:", err)
		os.Exit(2)
	}
	t := &tool{
		root:     root,
		baseURL:  defaultBaseURL,
		ref:      os.Getenv("API_CONTRACT_REF"),
		client:   &http.Client{Timeout: 30 * time.Second},
		generate: runGenerator,
		out:      os.Stdout,
	}
	os.Exit(t.run(os.Args[1:], os.Stderr))
}
