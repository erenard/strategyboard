// Package assets holds the stylesheet the CRUD module shipped in its own public/ directory.
//
// modules/crud is a symlink to the module unpacked under tools/, and go:embed refuses symlinked
// files, so crud.css is copied here instead of referenced. The url the CRUD pages link is unchanged:
// /public/stylesheets/crud.css, which main.go answers from this copy (Play served it out of the
// module's public dir, see Router's static file lookup).
package assets

import _ "embed"

//go:embed crud.css
var CrudCSS []byte
