//go:build tools

// Package deps pins libraries that domain packages are expected to use, so
// that parallel contributors do not race on go.mod/go.sum edits. It is never
// compiled into the server (build tag "tools"); `go mod tidy` still keeps the
// requirements because tidy considers all build tags.
//
//   - golang.org/x/sync/errgroup, semaphore: bounded concurrency (provider
//     detail fetches, sync of several competitions).
//   - golang.org/x/time/rate: client-side rate limiting towards providers.
//   - go.yaml.in/yaml/v3: openapi.yaml parsing in tests.
//
// Adding a dependency is fine when you need one: run `go get` and mention it
// in your hand-off report.
package deps

import (
	_ "go.yaml.in/yaml/v3"
	_ "golang.org/x/sync/errgroup"
	_ "golang.org/x/sync/semaphore"
	_ "golang.org/x/time/rate"
)
