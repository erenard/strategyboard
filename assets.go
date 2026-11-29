// Package assets holds the application's static files, embedded at build time.
//
// The files live in public/, which Play serves today through its staticDir routes and which stays in
// the tree until the Phase 6 retirement commit. This package is at the project root because go:embed
// cannot reach upward: an embed pattern is relative to the directory of the Go file, so cmd/strategyboard
// or internal/assets could not embed public/ without copying it. public/ therefore stays the asset tree,
// and the retirement commit must keep it (deleting it would break the build) — see MIGRATION_PLAN.md.
package assets

import "embed"

//go:embed all:public
var Public embed.FS
