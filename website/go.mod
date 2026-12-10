module website

go 1.27

require (
	github.com/a-h/templ v0.3.1118
	github.com/gorilla/sessions v1.4.0
	github.com/labstack/echo/v4 v4.16.6
	golang.org/x/crypto v0.58.0
	gorm.io/driver/mysql v1.6.0
	gorm.io/gorm v1.31.2
)

require (
	filippo.io/edwards25519 v1.1.0 // indirect
	github.com/go-sql-driver/mysql v1.8.1 // indirect
	github.com/gorilla/context v1.1.2 // indirect
	github.com/gorilla/csrf v1.7.3 // indirect
	github.com/gorilla/securecookie v1.1.2 // indirect
	github.com/jinzhu/inflection v1.0.0 // indirect
	github.com/jinzhu/now v1.1.5 // indirect
	github.com/labstack/gommon v0.5.0 // indirect
	github.com/mattn/go-colorable v0.1.16 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/valyala/bytebufferpool v1.0.0 // indirect
	github.com/valyala/fasttemplate v1.2.2 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)

require openttd-admin v0.0.0

// The OpenTTD library is vendored in-tree (see ../openttd-admin/UPSTREAM.md). It is its own module,
// so ./... from here never enters it: the repository's go.work joins the two packages, and this
// replace keeps website/ buildable on its own without the workspace.
replace openttd-admin => ../openttd-admin
