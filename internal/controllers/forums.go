// forum.Forums: app/controllers/forum/Forums.java.
package controllers

import (
	"math"

	"strategyboard/internal/i18n"
	"strategyboard/internal/models"
	"strategyboard/internal/views"
	"strategyboard/internal/web"
)

// ForumsIndex is forum.Forums.index(), @Check(Profile.VIEWER).
//
// The categories a visitor sees are its group's Permission rows (accessLevel > 0); an anonymous
// visitor is resolved by the anonymous address, which is why an empty address yields no category at
// all. An administrator sees every category. The totals are per category: the Moderators group holds
// Permission.moderate in one category and only Permission.post in another, so hidden topics are
// counted only where that visitor may see them.
func ForumsIndex(ctx *web.Ctx) error {
	user := ctx.Connected

	var categories []models.Category
	var err error
	switch {
	case user == nil:
		categories, err = ctx.Store.CategoriesForUser(anonymousEmail(ctx))
	case isAdmin(ctx, user):
		categories, err = ctx.Store.AllCategories()
	default:
		categories, err = ctx.Store.CategoriesForUser(user.Email)
	}
	if err != nil {
		return err
	}

	rows := make([]views.CategoryRow, 0, len(categories))
	var topicsCount, postsCount int64
	for _, category := range categories {
		full := canSeeHiddenTopics(ctx, user, category)
		visible := !full

		topics, err := ctx.Store.CategoryCount("Topic", "", category.ID, visible)
		if err != nil {
			return err
		}
		posts, err := ctx.Store.CategoryCount("Post", "", category.ID, visible)
		if err != nil {
			return err
		}
		topicsCount += topics
		postsCount += posts

		// category.forums is the JPA relation: every forum of the category, not a page of them.
		forums, err := ctx.Store.CategoryForums(category.ID, 1, math.MaxInt32)
		if err != nil {
			return err
		}

		forumRows := make([]views.ForumRow, 0, len(forums))
		for _, forum := range forums {
			// forum.html prints forum.postsCount/topicsCount when the category is moderated and the
			// visible ones below it, so both pairs are computed, as Play's two model methods do.
			row := views.ForumRow{Forum: forum, FullCounts: full}
			row.Topics, err = ctx.Store.ForumCount(forum.ID, "Topic", false)
			if err != nil {
				return err
			}
			row.Posts, err = ctx.Store.ForumCount(forum.ID, "Post", false)
			if err != nil {
				return err
			}
			row.VisibleTopics, err = ctx.Store.ForumCount(forum.ID, "Topic", true)
			if err != nil {
				return err
			}
			row.VisiblePosts, err = ctx.Store.ForumCount(forum.ID, "Post", true)
			if err != nil {
				return err
			}
			last, err := ctx.Store.ForumLastPost(forum.ID)
			if orNoRow(err) != nil {
				return err
			}
			if last != nil {
				cell, err := lastPostCell(ctx, last, forum.ID)
				if err != nil {
					return err
				}
				row.LastPost = &cell
			}
			forumRows = append(forumRows, row)
		}

		rows = append(rows, views.CategoryRow{Category: category, Forums: forumRows})
	}

	return web.Render(views.ForumsIndexPage(views.ForumsIndexData{
		Ctx:        ctx,
		Categories: rows,
		Posts:      postsCount,
		Topics:     topicsCount,
	}))
}

// ForumsShow is forum.Forums.show(Long forumId, Integer page), @Check(Profile.VIEWER).
func ForumsShow(ctx *web.Ctx) error {
	id, err := web.ParseID(ctx.RouteArg("forumId"))
	if err != nil {
		return err
	}
	forum, err := ctx.Store.ForumByID(id)
	if err = err404(err, "controllers: no forum "+ctx.RouteArg("forumId")); err != nil {
		return err
	}

	page := ctx.Page()
	full := ctx.AccessLevel() >= models.AccessModerate
	visible := !full

	topicsCount, err := ctx.Store.ForumCount(forum.ID, "Topic", visible)
	if err != nil {
		return err
	}
	postsCount, err := ctx.Store.ForumCount(forum.ID, "Post", visible)
	if err != nil {
		return err
	}
	topics, err := ctx.Store.ForumTopics(forum.ID, page, ctx.PageSize, full)
	if err != nil {
		return err
	}

	onPage := make([]views.TopicRow, 0, len(topics))
	for _, topic := range topics {
		first, err := ctx.Store.TopicFirstPost(topic.ID)
		if orNoRow(err) != nil {
			return err
		}
		count, err := ctx.Store.TopicPostsCount(topic.ID)
		if err != nil {
			return err
		}
		row := views.TopicRow{Topic: topic, Posts: count}
		if first != nil {
			row.Subject = first.Subject.String
		}
		last, err := ctx.Store.TopicLastPost(topic.ID)
		if orNoRow(err) != nil {
			return err
		}
		if last != nil {
			cell, err := lastPostCell(ctx, last, forum.ID)
			if err != nil {
				return err
			}
			row.LastPost = &cell
		}
		onPage = append(onPage, row)
	}

	return web.Render(views.ForumShowPage(views.ForumShowData{
		Ctx:          ctx,
		Forum:        *forum,
		Posts:        postsCount,
		Topics:       topicsCount,
		TopicsOnPage: onPage,
		Page:         page,
	}))
}

// ForumsLock is forum.Forums.lock(Long forumId), @Check(Profile.MODERATOR).
//
// D-2: Play declared it GET; the Go route table declares POST, so the moderation link in
// forum.templ is a form carrying the CSRF token. A GET on the same url answers 405.
func ForumsLock(ctx *web.Ctx) error {
	id, err := web.ParseID(ctx.RouteArg("forumId"))
	if err != nil {
		return err
	}
	forum, err := ctx.Store.ForumByID(id)
	if err = err404(err, "controllers: no forum "+ctx.RouteArg("forumId")); err != nil {
		return err
	}

	locked := !bool(forum.Locked)
	if err := ctx.Store.SetForumLocked(forum.ID, locked); err != nil {
		return err
	}
	if locked {
		ctx.Success(i18n.Get("success.forum.locked"))
	} else {
		ctx.Success(i18n.Get("success.forum.unlocked"))
	}

	// index() is a nested call: redirect("forum.Forums.index") reverse-routes to GET /forums.
	return web.Redirect("/forums")
}
