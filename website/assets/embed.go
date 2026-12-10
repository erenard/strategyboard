// Package assets holds the application's static files, embedded at build time.
//
// The files live in website/assets/public/ and are embedded here, so public/ stays in the tree permanently:
// an embed pattern is relative to the directory of the Go file and cannot reach upward, so the
// embedding Go file has to sit beside the asset tree. public/ is that tree, and deleting it would break
// the build — see MIGRATION_PLAN.md. The embedded FS keys stay "public/images/..." and "public/robots.txt",
// because the pattern is relative to this directory: webserver's mountStaticExact/mountStaticDir and
// embeddedFile mappings, and every /public/... url pinned by website/test/golden/, are unaffected by the move.
//
// crud.css is the stylesheet the CRUD module shipped in its own public/ directory. modules/crud is a
// symlink to the module unpacked under tools/, and go:embed refuses symlinked files, so crud.css is
// copied here instead of referenced. The url the CRUD pages link is unchanged:
// /public/stylesheets/crud.css, which webserver answers from this copy (Play served it out of the
// module's public dir, see Router's static file lookup).
package assets

import "embed"

//go:embed all:public
var Public embed.FS

//go:embed crud.css
var CrudCSS []byte
