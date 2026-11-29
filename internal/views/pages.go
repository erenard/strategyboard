// Pages is the web.Pages implementation: the four pages no action renders itself.
//
// They are reached from the pipeline, not from a handler: internal/web calls Forbidden when a check
// fails, NotFound when notFoundIfNull() fires or a route resolves to a missing row, Login when
// Secure.checkAccess() sends an anonymous visitor to the login form, and InternalError when an action
// returns an error instead of a *Result.
//
// All four go through main.html, so they carry the navbar, the footer and the flash block like every
// other page - except InternalError, which Play's serve500() answers with the standalone errors/500.html.
package views

import (
	"github.com/a-h/templ"

	"strategyboard/internal/web"
)

// Pages satisfies web.Pages.
type Pages struct{}

var _ web.Pages = Pages{}

// Forbidden is errors/403.html. Play renders it from forbidden(msg) with no render args, so the page
// sees a session and nothing else; the msg never reaches the output.
func (Pages) Forbidden(c *web.Ctx) templ.Component {
	return ForbiddenPage(c)
}

// NotFound is errors/404.html.
func (Pages) NotFound(c *web.Ctx) templ.Component {
	return NotFoundPage(c)
}

// Login is Secure.checkAccess()'s render of app/views/Secure/login.html. The flash values the previous
// request left (flash.url, flash.errorDetail) are read by LoginBody through c.FlashGet.
func (Pages) Login(c *web.Ctx) templ.Component {
	return LoginPage(c)
}

// InternalError is the production errors/500.html: "This exception has been logged with id <id>".
// Play logs the exception with a base-26 id and prints that id; err is logged by the caller, not
// printed here.
func (Pages) InternalError(c *web.Ctx, err error) templ.Component {
	return InternalErrorPage(exceptionID())
}
