// forum.Messages: app/controllers/forum/Messages.java.
package controllers

import (
	"strategyboard/internal/models"
	"strategyboard/internal/views"
	"strategyboard/internal/web"
)

// messageRows resolves message.from and message.to to the names inbox.html and outbox.html print.
func messageRows(ctx *web.Ctx, messages []models.Message) ([]views.MessageRow, error) {
	rows := make([]views.MessageRow, 0, len(messages))
	for _, message := range messages {
		from, err := posterName(ctx, message.FromID)
		if err != nil {
			return nil, err
		}
		to, err := posterName(ctx, message.ToID)
		if err != nil {
			return nil, err
		}
		rows = append(rows, views.MessageRow{Subject: message.Subject, At: message.At, From: from, To: to})
	}
	return rows, nil
}

// MessagesInbox is forum.Messages.inbox(Integer page), @Check(Profile.LOGGED).
//
// The list is named userMessages in Play because GroovyTemplate already binds a play.i18n.Messages
// object under "messages"; the Go page struct has no such collision.
func MessagesInbox(ctx *web.Ctx) error {
	user, err := connectedOrBack(ctx)
	if err != nil {
		return err
	}
	messages, err := ctx.Store.MessageInbox(user.ID, ctx.Page(), ctx.PageSize)
	if err != nil {
		return err
	}
	rows, err := messageRows(ctx, messages)
	if err != nil {
		return err
	}
	return web.Render(views.MessagesPage(views.MessagesData{Ctx: ctx, User: *user, Messages: rows}))
}

// MessagesOutbox is forum.Messages.outbox(Integer page), @Check(Profile.LOGGED).
func MessagesOutbox(ctx *web.Ctx) error {
	user, err := connectedOrBack(ctx)
	if err != nil {
		return err
	}
	messages, err := ctx.Store.MessageOutbox(user.ID, ctx.Page(), ctx.PageSize)
	if err != nil {
		return err
	}
	rows, err := messageRows(ctx, messages)
	if err != nil {
		return err
	}
	return web.Render(views.MessagesPage(views.MessagesData{Ctx: ctx, User: *user, Messages: rows, Outbox: true}))
}
