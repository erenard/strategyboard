// Package assets holds the application's static files, embedded at build time.
//
// The files live in public/ and are embedded at build time, so public/ stays in the tree permanently:
// go:embed cannot reach upward (an embed pattern is relative to the directory of the Go file), so
// cmd/strategyboard or internal/assets could not embed public/ without copying it. public/ is the asset
// tree, and deleting it would break the build — see MIGRATION_PLAN.md.
package assets

import "embed"

//go:embed all:public
var Public embed.FS
