// The mailbox suites: test/MessagesPageTest.java, app/views/forum/Messages/inbox.html and
// app/views/forum/Messages/outbox.html, in both directions of #{list items:userMessages, as:'message'}.
//
// Play binds every Groovy template with a play.i18n.Messages object under the name "messages"
// (GroovyTemplate.setUpBindingVariables), so Java's renderArgs entry had to be called userMessages. The Go
// page struct has no such collision. Both actions supply ${user}, which #{set title: user.name/} reads.
//
// The outbox lists Message.outbox(user) and says 'Outbox', so its second column shows the recipient.
// outbox.html carries no <h1 id="title"> / <strong> block, unlike inbox.html, which is asserted absent.
// Neither template calls #{pagination}, so the block stays absent even on the second page.
//
// Both actions are @Check(LOGGED). A session holding anonymous@domain.com passes that check - the address
// resolves to a real row - so forum.Messages guards on connectedUser() and answers
// Application.backToPreviousPage(). Both of its branches are pinned here, plus main.html's links to them.
package suites_test

import (
	"regexp"
	"strings"
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

var thPattern = regexp.MustCompile(`<th[^>]*>([^<]*)</th>`)

// ~~~~~~~~~~~~ inbox.html

func TestInboxListsTheMessagesAddressedToTheConnectedUser(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)
	h.Login("bob@domain.com", "secret")

	response := h.Get("/messages/inbox")
	h.AssertStatus(response, 200)
	body := h.Markup(response)

	h.AssertPageHeader(body, "Bob", "Inbox")
	h.AssertContains("<h1 id=\"title\">Bob</h1> <p class=\"light\"> <strong>Inbox</strong> </p>", body)
	h.AssertSuccessAlert("Welcome back Bob !", body)
	assertTableHeaders(t, body, []string{"From", "Subject", "Since"})

	rows := h.TableRows(body)
	if len(rows) != 2 {
		t.Fatalf("expected 2 inbox rows, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<td class=\"main\">Admin</td> <td class=\"main\">Message to Bob one</td>"+
		" <td class=\"infos\">2 days ago</td>", rows[0])
	h.AssertContains("<td class=\"main\">Moderator</td> <td class=\"main\">Message to Bob two</td>"+
		" <td class=\"infos\">2 days ago</td>", rows[1])

	// inbox.html and outbox.html have no #{pagination}, so nothing is rendered there
	if got := h.PaginationBlock(body); got != "" {
		t.Errorf("expected no pagination block, got %s", got)
	}
}

func TestInboxOfAUserWithMessagesFromSeveralSenders(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)
	h.Login("modo@domain.com", "secret")

	body := h.Markup(h.Get("/messages/inbox"))
	h.AssertPageHeader(body, "Moderator", "Inbox")
	h.AssertContains("<h1 id=\"title\">Moderator</h1>", body)
	h.AssertSuccessAlert("Welcome back Moderator !", body)

	rows := h.TableRows(body)
	if len(rows) != 1 {
		t.Fatalf("expected 1 inbox row, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<td class=\"main\">Admin</td> <td class=\"main\">Message admin to modo</td>"+
		" <td class=\"infos\">2 days ago</td>", rows[0])
}

func TestInboxForAdministratorListsTheMessagesSentToIt(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)
	h.Login("admin@domain.com", "secret")

	body := h.Markup(h.Get("/messages/inbox"))
	h.AssertPageHeader(body, "Admin", "Inbox")
	h.AssertContains("<h1 id=\"title\">Admin</h1> <p class=\"light\"> <strong>Inbox</strong> </p>", body)

	rows := h.TableRows(body)
	if len(rows) != 1 {
		t.Fatalf("expected 1 inbox row, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<td class=\"main\">Bob</td> <td class=\"main\">Message from Bob</td>"+
		" <td class=\"infos\">2 days ago</td>", rows[0])
}

func TestInboxHasAnEmptyListWhenTheUserHasNoMessages(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)
	deleteMessagesAddressedTo(t, h, "bob@domain.com")
	h.Login("bob@domain.com", "secret")

	body := h.Markup(h.Get("/messages/inbox"))
	// #{list items:userMessages} empty branch: the tbody holds nothing
	h.AssertPageHeader(body, "Bob", "Inbox")
	h.AssertContains("<h1 id=\"title\">Bob</h1>", body)
	h.AssertContains("<tbody> </tbody>", body)
	if got := h.TableRows(body); len(got) != 0 {
		t.Errorf("expected no inbox row, got %v", got)
	}
}

func TestInboxFetchesTheSecondPageAndStillRendersNoPagination(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)
	h.Login("bob@domain.com", "secret")
	h.PageSize(2)

	if got := h.TableRows(h.Markup(h.Get("/messages/inbox"))); len(got) != 2 {
		t.Fatalf("expected 2 rows on page 1, got %v", got)
	}

	secondPage := h.Markup(h.Get("/messages/inbox?page=2"))
	h.AssertPageHeader(secondPage, "Bob", "Inbox")
	h.AssertContains("<h1 id=\"title\">Bob</h1>", secondPage)
	h.AssertContains("<tbody> </tbody>", secondPage)
	if got := h.TableRows(secondPage); len(got) != 0 {
		t.Errorf("expected no row on page 2, got %v", got)
	}
	// The welcome flash was consumed by the first request
	h.AssertNotContains("notification is-success", secondPage)
	if got := h.PaginationBlock(secondPage); got != "" {
		t.Errorf("expected no pagination block, got %s", got)
	}
}

// ~~~~~~~~~~~~ outbox.html

func TestOutboxListsTheMessagesTheViewerSentToOtherUsers(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)
	h.Login("admin@domain.com", "secret")

	body := h.Markup(h.Get("/messages/outbox"))
	h.AssertPageHeader(body, "Admin", "Outbox")
	assertTableHeaders(t, body, []string{"To", "Subject", "Since"})

	// ${message.to.name} is the recipient, because forum.Messages.outbox() lists Message.outbox(user)
	rows := h.TableRows(body)
	if len(rows) != 3 {
		t.Fatalf("expected 3 outbox rows, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<td class=\"main\">Bob</td> <td class=\"main\">Message to Bob one</td>"+
		" <td class=\"infos\">2 days ago</td>", rows[0])
	h.AssertContains("<td class=\"main\">Moderator</td> <td class=\"main\">Message admin to modo</td>"+
		" <td class=\"infos\">2 days ago</td>", rows[1])
	h.AssertContains("<td class=\"main\">Anonymous</td> <td class=\"main\">Message admin to anonymous</td>"+
		" <td class=\"infos\">2 days ago</td>", rows[2])
	h.AssertNotContains("<td class=\"main\">Admin</td>", body)
	if got := h.PaginationBlock(body); got != "" {
		t.Errorf("expected no pagination block, got %s", got)
	}
}

func TestOutboxOfAPosterListsTheMessageItSent(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)
	h.Login("bob@domain.com", "secret")

	body := h.Markup(h.Get("/messages/outbox"))
	h.AssertPageHeader(body, "Bob", "Outbox")

	rows := h.TableRows(body)
	if len(rows) != 1 {
		t.Fatalf("expected 1 outbox row, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<td class=\"main\">Admin</td> <td class=\"main\">Message from Bob</td>"+
		" <td class=\"infos\">2 days ago</td>", rows[0])
	// The viewer is never listed in its own outbox
	h.AssertNotContains("<td class=\"main\">Bob</td>", body)
}

func TestOutboxHasItsOwnSubtitleButNoTitleHeading(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)
	h.Login("bob@domain.com", "secret")

	// outbox.html has no <h1 id="title"> / <strong> block, unlike inbox.html
	body := h.Markup(h.Get("/messages/outbox"))
	h.AssertPageHeader(body, "Bob", "Outbox")
	h.AssertNotContains("<h1 id=\"title\">", body)
	h.AssertNotContains("<strong>", body)
}

func TestOutboxFetchesTheSecondPageAndStillRendersNoPagination(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)
	h.Login("admin@domain.com", "secret")
	h.PageSize(2)

	if got := h.TableRows(h.Markup(h.Get("/messages/outbox"))); len(got) != 2 {
		t.Fatalf("expected 2 rows on page 1, got %v", got)
	}

	secondPage := h.Markup(h.Get("/messages/outbox?page=2"))
	h.AssertPageHeader(secondPage, "Admin", "Outbox")
	rows := h.TableRows(secondPage)
	if len(rows) != 1 {
		t.Fatalf("expected 1 row on page 2, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<td class=\"main\">Anonymous</td> <td class=\"main\">Message admin to anonymous</td>"+
		" <td class=\"infos\">2 days ago</td>", rows[0])
	// The welcome flash was consumed by the first request
	h.AssertNotContains("notification is-success", secondPage)
	if got := h.PaginationBlock(secondPage); got != "" {
		t.Errorf("expected no pagination block, got %s", got)
	}
}

func TestOutboxHasAnEmptyListWhenTheViewerHasSentNoMessages(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)
	deleteMessagesSentBy(t, h, "modo@domain.com")
	h.Login("modo@domain.com", "secret")

	body := h.Markup(h.Get("/messages/outbox"))
	h.AssertPageHeader(body, "Moderator", "Outbox")
	h.AssertContains("<tbody> </tbody>", body)
	if got := h.TableRows(body); len(got) != 0 {
		t.Errorf("expected no outbox row, got %v", got)
	}

	// Moderator still has the message Admin sent to it
	h.AssertContains("<td class=\"main\">Admin</td> <td class=\"main\">Message admin to modo</td>",
		h.Markup(h.Get("/messages/inbox")))
}

// ~~~~~~~~~~~~ access to the actions

func TestInboxIsNotReachableWithoutLogin(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/messages/inbox")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/login")
	if got := h.Flash(response)["url"]; got != "/messages/inbox" {
		t.Errorf("expected flash url=/messages/inbox, got %v", h.Flash(response))
	}
}

func TestOutboxIsNotReachableWithoutLogin(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/messages/outbox")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/login")
	if got := h.Flash(response)["url"]; got != "/messages/outbox" {
		t.Errorf("expected flash url=/messages/outbox, got %v", h.Flash(response))
	}
}

// bothPagesAreReachedByTheirOwnRouteAndByTheCatchAllUrl: conf/routes declares /messages/inbox and
// /messages/outbox above the catch-all, which is what @{forum.Messages.inbox()} resolves to. The
// /forum.messages/inbox url the catch-all used to answer is still served.
func TestBothPagesAreReachedByTheirOwnRouteAndByTheCatchAllUrl(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	h.AssertPageHeader(h.Markup(h.Get("/messages/inbox")), "Bob", "Inbox")
	h.AssertPageHeader(h.Markup(h.Get("/messages/outbox")), "Bob", "Outbox")
	h.AssertPageHeader(h.Markup(h.Get("/forum.messages/inbox")), "Bob", "Inbox")
	h.AssertPageHeader(h.Markup(h.Get("/forum.messages/outbox")), "Bob", "Outbox")
}

// theNavbarDropdownLinksToTheInboxAndToTheOutbox: main.html linked Messages to href="#" and never linked
// the outbox. Both links now point at the routes above, in both branches of
// #{if connectedUser.newMessagesCount > 0}.
func TestTheNavbarDropdownLinksToTheInboxAndToTheOutbox(t *testing.T) {
	h := apptest.New(t)
	seedMailboxMessages(t, h)

	// Bob has two unread messages -> the tag branch
	h.Login("bob@domain.com", "secret")
	tagBody := h.Markup(h.Get("/forums"))
	h.AssertContains("<a class=\"navbar-item\" href=\"/messages/inbox\">Messages<span class=\"tag is-primary\">2</span></a>",
		tagBody)
	h.AssertContains("<a class=\"navbar-item\" href=\"/messages/outbox\">Sent messages</a>", tagBody)
	// The old dead link, href="#" beside the unread tag, is gone
	h.AssertNotContains("<a href=\"#\">Messages", tagBody)

	// Admin receives "Message from Bob", unread -> tag branch again, with 1
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")
	oneBadge := h.Markup(h.Get("/forums"))
	h.AssertContains("<a class=\"navbar-item\" href=\"/messages/inbox\">Messages<span class=\"tag is-primary\">1</span></a>",
		oneBadge)
	h.AssertContains("<a class=\"navbar-item\" href=\"/messages/outbox\">Sent messages</a>", oneBadge)

	// With nothing left in its inbox the plain branch is taken: Moderator keeps one message in
	// seedMailboxMessages, so it is removed first
	h.ClearCookies()
	deleteMessagesAddressedTo(t, h, "modo@domain.com")
	h.Login("modo@domain.com", "secret")
	plainBody := h.Markup(h.Get("/forums"))
	h.AssertContains("<a class=\"navbar-item\" href=\"/messages/inbox\">Messages</a>", plainBody)
	h.AssertContains("<a class=\"navbar-item\" href=\"/messages/outbox\">Sent messages</a>", plainBody)
	h.AssertNotContains("tag is-primary", plainBody)
}

// anAnonymousSessionIsSentToTheHomePageFromBothPages: Profile.checkAccess() puts anonymous.email in the
// session for a @Check(VIEWER) GET and Security.check("") only asks whether that row exists, so
// forum.Messages runs with connectedUser() == null. It answers Application.backToPreviousPage(), whose
// no-referer branch calls Application.index() - Play's ControllersEnhancer turns that into a 302 to the
// home page.
func TestAnAnonymousSessionIsSentToTheHomePageFromBothPages(t *testing.T) {
	h := apptest.New(t)

	forums := h.Get("/forums")
	h.AssertStatus(forums, 200)
	if got := h.SessionUsername(forums); got != "anonymous@domain.com" {
		t.Fatalf("expected the anonymous address in the session, got %s", got)
	}

	inbox := h.Get("/messages/inbox")
	h.AssertStatus(inbox, 302)
	h.AssertLocation(inbox, "/")
	h.AssertNotContains(">Inbox</strong>", h.Markup(inbox))

	outbox := h.Get("/messages/outbox")
	h.AssertStatus(outbox, 302)
	h.AssertLocation(outbox, "/")
	h.AssertNotContains(">Outbox</p>", h.Markup(outbox))
}

// The referer branch of backToPreviousPage(): the page that referred the visitor here.
func TestAnAnonymousSessionWithARefererIsSentBackToThePageThatReferredIt(t *testing.T) {
	h := apptest.New(t)
	h.AssertStatus(h.Get("/forums"), 200)

	inbox := h.GetFrom("/messages/inbox", "/forums/1")
	h.AssertStatus(inbox, 302)
	h.AssertLocation(inbox, "/forums/1")

	outbox := h.GetFrom("/messages/outbox", "/forums/1/topics/1")
	h.AssertStatus(outbox, 302)
	h.AssertLocation(outbox, "/forums/1/topics/1")
}

// ~~~~~~~~~~~~ helpers

// seedMailboxMessages is MessagesPageTest.seedMessages(): five messages - two addressed to Bob, one sent
// by Bob, one addressed to Moderator, and one sent by Admin to the anonymous user so that Admin's outbox
// has a second page. The rows the model suite's seedMessages writes are the first four of these.
func seedMailboxMessages(t *testing.T, h *apptest.Harness) {
	t.Helper()
	bob := h.Seed.User(t, "bob")
	admin := h.Seed.User(t, "admin")
	modo := h.Seed.User(t, "modo")
	anonymous := h.Seed.User(t, "anonymous")

	newMessage(t, h.DB, admin, bob, "Message to Bob one")
	newMessage(t, h.DB, modo, bob, "Message to Bob two")
	newMessage(t, h.DB, bob, admin, "Message from Bob")
	newMessage(t, h.DB, admin, modo, "Message admin to modo")
	newMessage(t, h.DB, admin, anonymous, "Message admin to anonymous")
}

// deleteMessagesAddressedTo removes every message addressed to the given user, so both of its pages
// become empty.
func deleteMessagesAddressedTo(t *testing.T, h *apptest.Harness, email string) {
	t.Helper()
	user := userByEmail(t, h, email)
	if err := h.DB.Where("to_id = ?", user.ID).Delete(&models.Message{}).Error; err != nil {
		t.Fatalf("delete messages addressed to %s: %v", email, err)
	}
}

// deleteMessagesSentBy removes every message the given user sent, leaving its inbox untouched. Java
// aliases the entity because "from" is a reserved word in HQL; the Go statement names the column.
func deleteMessagesSentBy(t *testing.T, h *apptest.Harness, email string) {
	t.Helper()
	user := userByEmail(t, h, email)
	if err := h.DB.Where("from_id = ?", user.ID).Delete(&models.Message{}).Error; err != nil {
		t.Fatalf("delete messages sent by %s: %v", email, err)
	}
}

// assertTableHeaders is MessagesPageTest.tableHeaders(): the th cells of the page, in document order.
func assertTableHeaders(t *testing.T, body string, want []string) {
	t.Helper()
	headers := []string{}
	for _, match := range thPattern.FindAllStringSubmatch(body, -1) {
		headers = append(headers, match[1])
	}
	if strings.Join(headers, ", ") != strings.Join(want, ", ") {
		t.Errorf("expected headers %v, got %v", want, headers)
	}
}
