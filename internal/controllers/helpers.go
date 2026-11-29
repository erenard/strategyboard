// Package controllers is app/controllers/ rewritten in Go: one handler per Play action.
//
// A handler returns an error. Two shapes of error mean two different responses: a *web.Result (a
// render, a redirect, the 403 page, the 404 page) is applied by internal/web, and any other error is
// the 500 page, which is what an exception was in Play. So the helpers below turn a failed lookup
// into a *web.Result and let every other error through.
//
// The bodies mirror the Java in order, including the quirks: a nested action call is a redirect, not
// a call (play.mvc.ControllersEnhancer inserts redirect("<controller>.<action>") in front of every
// public static void action), forum.Users.login() swallows that redirect so its trailing flash.error()
// still runs, and validation.keep() + params.flash() precede every "Please correct these errors !".
package controllers

import (
	"errors"
	"fmt"
	"strings"

	"strategyboard/internal/auth"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
	"strategyboard/internal/views"
	"strategyboard/internal/web"
)

// err404 is notFoundIfNull(): a row that does not exist answers errors/404.html. msg is the text Play
// passes to notFound(), which errors/404.html ignores; it is kept for the log.
// err404 turns a missing row into Play's notFoundIfNull() answer. Callers assign through err, so the
// result - not the lookup's ErrNotFound - is what the handler returns: returning the raw error lands on
// the 500 page instead of the 404 page.
func err404(err error, msg string) error {
	if errors.Is(err, queries.ErrNotFound) {
		return web.NotFound(msg)
	}
	return err
}

// orNoRow is find(...).first(): no row is null, not an error. forum.lastPost and topic.firstPost are
// read this way, and their templates' #{else} branch prints "No post".
func orNoRow(err error) error {
	if errors.Is(err, queries.ErrNotFound) {
		return nil
	}
	return err
}

// notFoundIfNull answers the 404 page for a nil row, nil when the row is there.
func notFoundIfNull[T any](row *T, msg string) error {
	if row == nil {
		return web.NotFound(msg)
	}
	return nil
}

// ~~~~~~~~~~~~ urls
//
// Play reverse-routes nested calls and template links; Go has no reverse router, so the paths are
// written here, matching the route table cmd/strategyboard/main.go installs.

func forumPath(id int64) string { return fmt.Sprintf("/forums/%d", id) }

func topicPath(forumID, topicID int64) string {
	return fmt.Sprintf("/forums/%d/topics/%d", forumID, topicID)
}

func newTopicPath(forumID int64) string { return forumPath(forumID) + "/newTopic" }

func replyPath(forumID, topicID int64) string { return topicPath(forumID, topicID) + "/reply" }

func userPath(id int64) string { return fmt.Sprintf("/users/%d", id) }

func signupPath(uuid string) string { return "/signup/" + uuid }

// backToPreviousPage is Application.backToPreviousPage(): send a visitor with no real user back to the
// page that referred it here, or to the home page.
//
// Play tests url.startsWith(Play.ctxPath), and ctxPath is "" (the framework normalizes "/" to ""), so
// that test is always true; only the "not the current path" test does anything. The referer header is
// read the way PlayHandler.getHeaders() left it: lowercased name, which Go's textproto canonicalizes
// to "Referer".
func backToPreviousPage(ctx *web.Ctx) error {
	referer := ctx.Request.Header.Get("Referer")
	if referer != "" && !strings.Contains(referer, ctx.RequestPath()) {
		return web.Redirect(referer)
	}
	// Application.index(null) is a nested call: the auto-redirect turns it into Location: /.
	return web.Redirect("/")
}

// ~~~~~~~~~~~~ people

// isAdmin is the admin bypass of Profile.Security.check() and Forums.canSeeHiddenTopics(): the user's
// group carries UserGroup.admin, which passes every category without reading a Permission row.
func isAdmin(ctx *web.Ctx, user *models.User) bool {
	if user == nil || user.GroupID == 0 {
		return false
	}
	group, err := ctx.Store.UserGroupByID(user.GroupID)
	if err != nil {
		return false
	}
	return group != nil && bool(group.Admin)
}

// canSeeHiddenTopics is forum.Forums.canSeeHiddenTopics(): hidden topics and posts are counted at
// Permission.moderate or above, per category.
func canSeeHiddenTopics(ctx *web.Ctx, user *models.User, category models.Category) bool {
	if user == nil {
		return false
	}
	if isAdmin(ctx, user) {
		return true
	}
	permission, err := ctx.Store.PermissionFor(user.GroupID, category.ID)
	if err != nil || permission == nil {
		return false
	}
	return permission.AccessLevel >= models.AccessModerate
}

// posterOf resolves post.postedBy to the name and id a template prints, plus postedBy.postsCount, the
// number #{pluralize} puts beside the name. Play read both through lazy JPA relations, one row each.
func posterOf(ctx *web.Ctx, userID int64) (views.Poster, int64, error) {
	user, err := ctx.Store.UserByID(userID)
	if err != nil {
		return views.Poster{}, 0, err
	}
	posts, err := ctx.Store.UserPostsCount(userID)
	if err != nil {
		return views.Poster{}, 0, err
	}
	poster := views.Poster{}
	if user != nil {
		poster = views.Poster{ID: user.ID, Name: user.Name}
	}
	return poster, posts, nil
}

// posterName resolves a user relation to its name only: message.from, message.to and a game's winner
// print a name, never a post count.
func posterName(ctx *web.Ctx, userID int64) (views.Poster, error) {
	user, err := ctx.Store.UserByID(userID)
	if err != nil {
		return views.Poster{}, err
	}
	poster := views.Poster{}
	if user != nil {
		poster = views.Poster{ID: user.ID, Name: user.Name}
	}
	return poster, nil
}

// postRow is #{showPost post /}: the post, its author, its count of posts, its attachments and, when
// showTopic is true, the "Posted in <forum> - <subject>" line.
func postRow(ctx *web.Ctx, post models.Post, showTopic bool) (views.PostRow, error) {
	poster, posts, err := posterOf(ctx, post.PostedByID)
	if err != nil {
		return views.PostRow{}, err
	}
	attachments, err := ctx.Store.PostAttachments(post.ID)
	if err != nil {
		return views.PostRow{}, err
	}
	row := views.PostRow{
		Post:         post,
		Poster:       poster,
		PosterPosts:  posts,
		Attachments:  attachments,
		TopicID:      post.TopicID,
		TopicSubject: post.Subject.String,
		ShowTopic:    showTopic,
	}
	if !showTopic {
		return row, nil
	}
	topic, err := ctx.Store.TopicByID(post.TopicID)
	if err != nil {
		return row, err
	}
	if topic == nil {
		return row, nil
	}
	row.TopicForumID = topic.ForumID
	forum, err := ctx.Store.ForumByID(topic.ForumID)
	if err != nil {
		return row, err
	}
	if forum != nil {
		row.TopicForumName = forum.Name
	}
	return row, nil
}

// lastPostCell is the forum.lastPost / topic.lastPost cell: the date, the author, and the topic the
// "view" link points at, whose page is the last one of that topic's posts.
func lastPostCell(ctx *web.Ctx, post *models.Post, forumID int64) (views.LastPost, error) {
	poster, _, err := posterOf(ctx, post.PostedByID)
	if err != nil {
		return views.LastPost{}, err
	}
	posts, err := ctx.Store.TopicPostsCount(post.TopicID)
	if err != nil {
		return views.LastPost{}, err
	}
	return views.LastPost{
		PostedAt:   post.PostedAt,
		Poster:     poster,
		TopicID:    post.TopicID,
		TopicPosts: posts,
		ForumID:    forumID,
	}, nil
}

// gameRow is one row of showRecentGames: a finished game, its scenario and its winner. The winner is
// PlayedGameScore.getWinner(game), not the player the query grouped on.
func gameRow(ctx *web.Ctx, game models.PlayedGame) (views.GameRow, error) {
	scenario, err := ctx.Store.ScenarioByID(game.ScenarioID)
	if err != nil {
		return views.GameRow{}, err
	}
	winner, err := ctx.Store.WinnerOfGame(game.ID)
	if err != nil {
		return views.GameRow{}, err
	}
	row := views.GameRow{Game: game, Winner: winner}
	if scenario != nil {
		row.Scenario = *scenario
	}
	return row, nil
}

// bestGameRows is PlayedGame.getBestPlayedGamesForScenarioId() rendered: showBestGames prints
// (int) playedGame[1], the achievement truncated, and playedGame[0].winner, the best player of that
// whole game.
func bestGameRows(ctx *web.Ctx, rows []queries.BestPlayedGame) ([]views.BestGameRow, error) {
	out := make([]views.BestGameRow, 0, len(rows))
	for _, r := range rows {
		winner, err := ctx.Store.WinnerOfGame(r.Game.ID)
		if err != nil {
			return nil, err
		}
		row := views.BestGameRow{Game: r.Game, Score: int64(r.Achievement)}
		if winner != nil {
			row.Winner = &views.Poster{ID: winner.Player.ID, Name: winner.Player.Name}
		}
		out = append(out, row)
	}
	return out, nil
}

// connectedOrBack is the guard forum.Users.profile(), forum.Messages.inbox() and outbox() put in front
// of every body: the anonymous session passes @Check(LOGGED) but has no real user.
func connectedOrBack(ctx *web.Ctx) (*models.User, error) {
	if ctx.Connected == nil {
		return nil, backToPreviousPage(ctx)
	}
	return ctx.Connected, nil
}

// welcomeLink is @@{forum.Users.confirmRegistration(uuid)}: the absolute url of the confirmation link
// in the welcome mail, built from the request that triggered it.
func welcomeLink(ctx *web.Ctx, uuid string) string {
	return web.AbsoluteURL(ctx.Request, signupPath(uuid))
}

// rememberDuration is secure.rememberme.duration: Play parsed "30d" with Time.parseDuration; internal
// config reads the same key as a number of days.
func rememberDuration(ctx *web.Ctx) (days int) {
	if ctx.App.Config.RememberMeDays > 0 {
		return ctx.App.Config.RememberMeDays
	}
	return 30
}

// anonymousEmail is Profile.ANONYMOUS_EMAIL.
func anonymousEmail(ctx *web.Ctx) string { return ctx.App.Config.AnonymousEmail }

// authUUID is Codec.UUID(), and randomAlnum is org.apache.commons.lang.RandomStringUtils.random(4,
// true, true): four characters drawn from [A-Za-z0-9].
func authUUID() string { return auth.UUID() }
