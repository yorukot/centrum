// Package migrations embeds the goose SQL migrations applied on server start.
//
// Numbering: 00001 is the initial schema. Work done in parallel took ranges:
// competitions 00100-00199, collaboration 00200-00299, challenge merging 00300
// (docs/src/content/docs/database/migrations.md, "Numbers"). Out-of-order
// application is allowed.
package migrations

import "embed"

// FS holds every *.sql migration in this directory.
//
//go:embed *.sql
var FS embed.FS
