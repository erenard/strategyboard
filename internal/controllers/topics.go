// forum.Topics: app/controllers/forum/Topics.java.
package controllers

import (
	"database/sql"
	"strings"

	"strategyboard/internal/i18n"
	"strategyboard/internal/models"
	"strategyboard/internal/validation"
	"strategyboard/internal/views"
	"strategyboard/internal/web"
)

// forumID and topicID are the route arguments conf/routes names forumId and topicId. The regex
// constraint makes them digits, so a non-digit never reaches ParseID on a mounted route.
func forumID(ctx *web.Ctx) (int64, error) {
	return web.ParseID(ctx.RouteArg("forumId"))
}

func topicID(ctx *web.Ctx) (int64, error) {
	return web.ParseID(ctx.RouteArg("topicId"))
}

func toForumID(ctx *web.Ctx) (int64, error) {
	return web.ParseID(ctx.RouteArg("toForumId"))
}

// nullFormValue binds a String parameter the form never sends: Play binds it to null and Post.subject
// keeps NULL, while web.Ctx.FormValue reports an absent value as "". Scope.Params merges the POST body
// with the query string and joins repeated values with commas, the same rule joinValues applies.
func nullFormValue(ctx *web.Ctx, name string) sql.NullString {
	r := ctx.Echo.Request()
	if err := r.ParseForm(); err != nil {
		return sql.NullString{}
	}
	if values, ok := r.PostForm[name]; ok {
		return sql.NullString{String: strings.Join(values, ","), Valid: true}
	}
	if values, ok := r.URL.Query()[name]; ok {
		return sql.NullString{String: strings.Join(values, ","), Valid: true}
	}
	return sql.NullString{}
}

// routeTopic is Topic.findById(topicId) plus notFoundIfNull(), for every action whose route carries a
// {topicId} argument.
func routeTopic(ctx *web.Ctx) (*models.Topic, error) {
	id, err := topicID(ctx)
	if err != nil {
		return nil, err
	}
	topic, err := ctx.Store.TopicByID(id)
	if err = err404(err, "controllers: no topic "+ctx.RouteArg("topicId")); err != nil {
		return nil, err
	}
	return topic, nil
}

// firstSubject is topic.firstPost.subject: forum.Topics.show() and reply() read it directly, so a
// topic with no post throws (Play's NullPointerException, Go's 500 page) rather than rendering blanks.
func firstSubject(ctx *web.Ctx, topicID int64) (string, error) {
	first, err := ctx.Store.TopicFirstPost(topicID)
	if err != nil {
		return "", err
	}
	if first == nil {
		return "", nil
	}
	return first.Subject.String, nil
}

// topicForum is topic.forum, the row the breadcrumb links back to.
func topicForum(ctx *web.Ctx, topic models.Topic) (models.Forum, error) {
	forum, err := ctx.Store.ForumByID(topic.ForumID)
	if err != nil {
		return models.Forum{}, err
	}
	if forum == nil {
		return models.Forum{}, nil
	}
	return *forum, nil
}

// TopicsShow is forum.Topics.show(Long forumId, Long topicId, Integer page), @Check(Profile.VIEWER).
func TopicsShow(ctx *web.Ctx) error {
	topic, err := routeTopic(ctx)
	if err != nil {
		return err
	}

	// A hidden topic is invisible below Permission.moderate - the same level Forums.show() uses to
	// list it - so a moderator or an administrator can navigate to it from the forum list.
	if bool(topic.Hidden) && ctx.AccessLevel() < models.AccessModerate {
		return web.Forbidden("This topic is hidden.")
	}

	// topic.views += 1; topic.save() was required in Play, so the increment is a statement here.
	if err := ctx.Store.IncTopicViews(topic.ID); err != nil {
		return err
	}

	subject, err := firstSubject(ctx, topic.ID)
	if err != nil {
		return err
	}
	forum, err := topicForum(ctx, *topic)
	if err != nil {
		return err
	}
	posts, err := ctx.Store.TopicPostsCount(topic.ID)
	if err != nil {
		return err
	}
	voices, err := ctx.Store.TopicVoicesCount(topic.ID)
	if err != nil {
		return err
	}

	page := ctx.Page()
	rows, err := ctx.Store.TopicPosts(topic.ID, page, ctx.PageSize)
	if err != nil {
		return err
	}
	onPage := make([]views.PostRow, 0, len(rows))
	for _, post := range rows {
		row, err := postRow(ctx, post, false)
		if err != nil {
			return err
		}
		onPage = append(onPage, row)
	}

	return web.Render(views.TopicShowPage(views.TopicShowData{
		Ctx:     ctx,
		Topic:   *topic,
		Forum:   forum,
		Subject: subject,
		Posts:   posts,
		Voices:  voices,
		OnPage:  onPage,
		Page:    page,
	}))
}

// TopicsPost is forum.Topics.post(Long forumId), @Check(Profile.POSTER): the new-topic form.
func TopicsPost(ctx *web.Ctx) error {
	id, err := forumID(ctx)
	if err != nil {
		return err
	}
	forum, err := ctx.Store.ForumByID(id)
	if err = err404(err, "controllers: no forum "+ctx.RouteArg("forumId")); err != nil {
		return err
	}
	if bool(forum.Locked) {
		ctx.Error(i18n.Get("error.forum.locked"))
		// Forums.show() is a nested call: redirect("forum.Forums.show", forumId, null).
		return web.Redirect(forumPath(id))
	}

	// post.html reads connectedUser.name for the "by <name>" subtitle.
	author := ""
	if ctx.Connected != nil {
		author = ctx.Connected.Name
	}
	return web.Render(views.TopicPostPage(views.TopicPostData{
		Ctx:    ctx,
		Forum:  *forum,
		Author: author,
	}))
}

// TopicsCreate is forum.Topics.create(Long forumId, @Required String subject, String content),
// @Check(Profile.POSTER).
func TopicsCreate(ctx *web.Ctx) error {
	id, err := forumID(ctx)
	if err != nil {
		return err
	}

	// ValidationPlugin ran @Required before the body, so the errors are judged before the forum row.
	ctx.ApplyRules([]validation.Rule{{Field: "subject", Kind: validation.KindRequired}})
	if ctx.HasErrors() {
		ctx.KeepErrors()
		ctx.ParamsFlash()
		ctx.Error("Please correct these errors !")
		return web.Redirect(newTopicPath(id))
	}

	forum, err := ctx.Store.ForumByID(id)
	if err = err404(err, "controllers: no forum "+ctx.RouteArg("forumId")); err != nil {
		return err
	}
	if bool(forum.Locked) {
		ctx.Error(i18n.Get("error.forum.locked"))
		return web.Redirect(forumPath(id))
	}

	user := ctx.Connected
	if user == nil {
		return backToPreviousPage(ctx)
	}
	topic, err := ctx.Store.CreateTopic(forum.ID, user.ID, ctx.FormValue("subject"), ctx.FormValue("content"))
	if err != nil {
		return err
	}
	return web.Redirect(topicPath(forum.ID, topic.ID))
}

// TopicsReply is forum.Topics.reply(Long forumId, Long topicId), @Check(Profile.REPLYER).
func TopicsReply(ctx *web.Ctx) error {
	topic, err := routeTopic(ctx)
	if err != nil {
		return err
	}
	if bool(topic.Locked) {
		ctx.Error(i18n.Get("error.topic.locked"))
		return web.Redirect(topicPath(topic.ForumID, topic.ID))
	}

	subject, err := firstSubject(ctx, topic.ID)
	if err != nil {
		return err
	}
	forum, err := topicForum(ctx, *topic)
	if err != nil {
		return err
	}
	author := ""
	if ctx.Connected != nil {
		author = ctx.Connected.Name
	}
	return web.Render(views.TopicReplyPage(views.TopicReplyData{
		Ctx:     ctx,
		Topic:   *topic,
		Forum:   forum,
		Subject: subject,
		Author:  author,
	}))
}

// TopicsCreateReply is forum.Topics.createReply(Long forumId, Long topicId, String subject,
// String content), @Check(Profile.REPLYER). The reply form sends no subject, so the post keeps a NULL
// subject, which #{showPost} prints as an empty topic line.
func TopicsCreateReply(ctx *web.Ctx) error {
	topic, err := routeTopic(ctx)
	if err != nil {
		return err
	}
	if bool(topic.Locked) {
		ctx.Error(i18n.Get("error.topic.locked"))
		return web.Redirect(topicPath(topic.ForumID, topic.ID))
	}

	user := ctx.Connected
	if user == nil {
		return backToPreviousPage(ctx)
	}
	if _, err := ctx.Store.Reply(topic.ID, user.ID, nullFormValue(ctx, "subject"), ctx.FormValue("content")); err != nil {
		return err
	}
	return web.Redirect(topicPath(topic.ForumID, topic.ID))
}

// TopicsHide is forum.Topics.hide(Long forumId, Long topicId), @Check(Profile.MODERATOR), POST only
// (conf/routes declares it POST; the D-2 mutation routes keep the same shape).
func TopicsHide(ctx *web.Ctx) error {
	from, err := forumID(ctx)
	if err != nil {
		return err
	}
	topic, err := routeTopic(ctx)
	if err != nil {
		return err
	}

	hidden := !bool(topic.Hidden)
	if err := ctx.Store.SetTopicHidden(topic.ID, hidden); err != nil {
		return err
	}
	if hidden {
		ctx.Success(i18n.Get("success.topic.hidden"))
	} else {
		ctx.Success(i18n.Get("success.topic.restored"))
	}
	return web.Redirect(forumPath(from))
}

// TopicsLock is forum.Topics.lock(Long forumId, Long topicId), @Check(Profile.MODERATOR). D-2: the
// Play route was GET, the Go route table declares POST and the template posts a form.
func TopicsLock(ctx *web.Ctx) error {
	from, err := forumID(ctx)
	if err != nil {
		return err
	}
	topic, err := routeTopic(ctx)
	if err != nil {
		return err
	}

	locked := !bool(topic.Locked)
	if err := ctx.Store.SetTopicLocked(topic.ID, locked); err != nil {
		return err
	}
	if locked {
		ctx.Success(i18n.Get("success.topic.locked"))
	} else {
		ctx.Success(i18n.Get("success.topic.unlocked"))
	}
	return web.Redirect(forumPath(from))
}

// TopicsMove is forum.Topics.move(Long forumId, Long topicId, Long toForumId), @Check(Profile.MODERATOR).
// The redirect goes back to the source forum, which is what the Java call passes.
func TopicsMove(ctx *web.Ctx) error {
	from, err := forumID(ctx)
	if err != nil {
		return err
	}
	topic, err := routeTopic(ctx)
	if err != nil {
		return err
	}
	toID, err := toForumID(ctx)
	if err != nil {
		return err
	}
	to, err := ctx.Store.ForumByID(toID)
	if err = err404(err, "controllers: no forum "+ctx.RouteArg("toForumId")); err != nil {
		return err
	}
	if err := ctx.Store.MoveTopic(topic.ID, to.ID); err != nil {
		return err
	}
	ctx.Success(i18n.Get("success.topic.moved"))
	return web.Redirect(forumPath(from))
}

// TopicsDelete is forum.Topics.delete(Long forumId, Long topicId), @Check(Profile.ADMINISTRATOR).
func TopicsDelete(ctx *web.Ctx) error {
	from, err := forumID(ctx)
	if err != nil {
		return err
	}
	topic, err := routeTopic(ctx)
	if err != nil {
		return err
	}
	if err := ctx.Store.DeleteTopic(topic.ID); err != nil {
		return err
	}
	ctx.Success(i18n.Get("success.topic.deleted"))
	return web.Redirect(forumPath(from))
}
