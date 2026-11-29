// Package queries holds every SQL the application runs, so the parity with the Play app's JPQL is
// reviewable in one file.
//
// Two rules throughout:
//   - column names are the legacy ones (postedBy_id, playedGame_id, displayOrder, achivement);
//   - ordering is whatever Play produced. Play's JPQL mostly has no ORDER BY, and InnoDB answers those
//     in id order — the golden captures confirm it (categories Special then OpenTTD, forums by id).
//     Topic lists are ordered by the latest post, which needs a GROUP BY here: Play's
//     "select distinct t from Topic t, Post p ... order by p.postedAt desc" cannot be written as a plain
//     DISTINCT in MySQL, because an ORDER BY column outside the select list is rejected with DISTINCT.
//
// Paging mirrors Play's find(...).fetch(page, pageSize): page is 1-based, offset is (page-1)*pageSize.
package queries

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"strategyboard/internal/auth"
	"strategyboard/internal/models"
)

// Store runs the queries against the www database.
type Store struct {
	g *gorm.DB
}

func New(g *gorm.DB) *Store { return &Store{g: g} }

// ErrNotFound is returned by the *ByID lookups for a row that does not exist. Handlers answer 404.
var ErrNotFound = errors.New("queries: no such row")

// offset is Play's firstResult for a 1-based page.
func offset(page, pageSize int) int {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 1
	}
	return (page - 1) * pageSize
}

// ~~~~~~~~~~~~ Category

func (s *Store) AllCategories() ([]models.Category, error) {
	var out []models.Category
	err := s.g.Order("id").Find(&out).Error
	return out, err
}

// CategoriesForUser is Category.forUser(email): the categories the user's group may see at all
// (accessLevel > 0). An anonymous visitor is resolved by the anonymous address, which is why an
// empty address yields no category and every @Check(VIEWER) page answers 403.
func (s *Store) CategoriesForUser(email string) ([]models.Category, error) {
	var out []models.Category
	err := s.g.Raw(`
		SELECT DISTINCT c.id, c.name, c.displayOrder
		  FROM Category c
		  JOIN Permission p ON p.category_id = c.id
		  JOIN UserGroup g ON p.group_id = g.id
		  JOIN User u ON u.group_id = g.id
		 WHERE u.email = ? AND p.accessLevel > 0
		 ORDER BY c.id`, email).Scan(&out).Error
	return out, err
}

func (s *Store) CategoryForums(categoryID int64, page, pageSize int) ([]models.Forum, error) {
	var out []models.Forum
	err := s.g.Where("category_id = ?", categoryID).Order("id").
		Limit(pageSize).Offset(offset(page, pageSize)).Find(&out).Error
	return out, err
}

func (s *Store) CategoryCount(table, column string, categoryID int64, onlyVisible bool) (int64, error) {
	// Topic and Post reach a category through their forum.
	var q string
	switch table {
	case "Topic":
		q = `SELECT COUNT(*) FROM Topic t JOIN Forum f ON f.id = t.forum_id WHERE f.category_id = ?`
	case "Post":
		q = `SELECT COUNT(*) FROM Post p JOIN Topic t ON t.id = p.topic_id JOIN Forum f ON f.id = t.forum_id WHERE f.category_id = ?`
	default:
		return 0, fmt.Errorf("queries: category count of %s", table)
	}
	if onlyVisible {
		q += ` AND t.hidden = 0`
	}
	var n int64
	if err := s.g.Raw(q, categoryID).Scan(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

// CategoryLastPost is Category.getLastPost(): the newest post of any forum in the category, hidden
// topics included (Play does not filter them here).
func (s *Store) CategoryLastPost(categoryID int64) (*models.Post, error) {
	var post models.Post
	err := s.g.Raw(`
		SELECT p.id, p.subject, p.content, p.postedAt, p.editedAt, p.postedBy_id, p.topic_id
		  FROM Post p
		  JOIN Topic t ON t.id = p.topic_id
		  JOIN Forum f ON f.id = t.forum_id
		 WHERE f.category_id = ?
		 ORDER BY p.postedAt DESC LIMIT 1`, categoryID).First(&post).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &post, err
}

// ~~~~~~~~~~~~ Forum

func (s *Store) ForumByID(id int64) (*models.Forum, error) {
	var forum models.Forum
	err := s.g.First(&forum, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &forum, err
}

func (s *Store) ForumByName(name string) (*models.Forum, error) {
	var forum models.Forum
	err := s.g.Where("name = ?", name).First(&forum).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &forum, err
}

func (s *Store) ForumCount(forumID int64, table string, onlyVisible bool) (int64, error) {
	var q string
	switch table {
	case "Topic":
		q = `SELECT COUNT(*) FROM Topic t WHERE t.forum_id = ?`
	case "Post":
		q = `SELECT COUNT(*) FROM Post p JOIN Topic t ON t.id = p.topic_id WHERE t.forum_id = ?`
	default:
		return 0, fmt.Errorf("queries: forum count of %s", table)
	}
	if onlyVisible {
		q += ` AND t.hidden = 0`
	}
	var n int64
	if err := s.g.Raw(q, forumID).Scan(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

// ForumTopics is Forum.getTopics() / getVisibleTopics(). Play's HQL selects distinct topics through the
// Post join and orders by p.postedAt, so MySQL dedups the topics before applying the page limit: a page
// holds up to pageSize topics, ordered by each topic's newest post.
func (s *Store) ForumTopics(forumID int64, page, pageSize int, includeHidden bool) ([]models.Topic, error) {
	q := `
		SELECT DISTINCT t.id, t.views, t.hidden, t.locked, t.forum_id
		  FROM Topic t JOIN Post p ON p.topic_id = t.id
		 WHERE t.forum_id = ?`
	if !includeHidden {
		q += ` AND t.hidden = 0`
	}
	q += ` ORDER BY p.postedAt DESC LIMIT ? OFFSET ?`
	var rows []models.Topic
	if err := s.g.Raw(q, forumID, pageSize, offset(page, pageSize)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]models.Topic, 0, len(rows))
	seen := map[int64]bool{}
	for _, topic := range rows {
		if seen[topic.ID] {
			continue
		}
		seen[topic.ID] = true
		out = append(out, topic)
	}
	return out, nil
}

// ForumLastPost is Forum.getLastPost(): the newest post of the forum, hidden topics dropped.
func (s *Store) ForumLastPost(forumID int64) (*models.Post, error) {
	var post models.Post
	err := s.g.Raw(`
		SELECT p.id, p.subject, p.content, p.postedAt, p.editedAt, p.postedBy_id, p.topic_id
		  FROM Post p JOIN Topic t ON t.id = p.topic_id
		 WHERE t.forum_id = ? AND t.hidden = 0
		 ORDER BY p.postedAt DESC LIMIT 1`, forumID).First(&post).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &post, err
}

// SetForumLocked is forum.Forums.lock()'s forum.locked = !forum.locked followed by forum.save(), which
// Play needed explicitly because a plain field mutation is not flushed.
func (s *Store) SetForumLocked(forumID int64, locked bool) error {
	return s.g.Model(models.Forum{}).Where("id = ?", forumID).UpdateColumn("locked", locked).Error
}

// ~~~~~~~~~~~~ Topic

func (s *Store) TopicByID(id int64) (*models.Topic, error) {
	var topic models.Topic
	err := s.g.First(&topic, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &topic, err
}

func (s *Store) TopicPosts(topicID int64, page, pageSize int) ([]models.Post, error) {
	var out []models.Post
	err := s.g.Where("topic_id = ?", topicID).Order("id").
		Limit(pageSize).Offset(offset(page, pageSize)).Find(&out).Error
	return out, err
}

func (s *Store) TopicPostsCount(topicID int64) (int64, error) {
	var n int64
	err := s.g.Model(models.Post{}).Where("topic_id = ?", topicID).Count(&n).Error
	return n, err
}

// TopicVoicesCount is Topic.getVoicesCount(): distinct authors of the topic's posts.
func (s *Store) TopicVoicesCount(topicID int64) (int64, error) {
	var n int64
	err := s.g.Raw(`SELECT COUNT(DISTINCT p.postedBy_id) FROM Post p WHERE p.topic_id = ?`, topicID).Scan(&n).Error
	return n, err
}

func (s *Store) topicPost(topicID int64, direction string) (*models.Post, error) {
	var post models.Post
	err := s.g.Raw(`
		SELECT id, subject, content, postedAt, editedAt, postedBy_id, topic_id
		  FROM Post WHERE topic_id = ? ORDER BY postedAt `+direction+` LIMIT 1`, topicID).First(&post).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &post, err
}

// TopicFirstPost carries the subject a page titles the topic with.
func (s *Store) TopicFirstPost(topicID int64) (*models.Post, error) {
	return s.topicPost(topicID, "ASC")
}

func (s *Store) TopicLastPost(topicID int64) (*models.Post, error) {
	return s.topicPost(topicID, "DESC")
}

// IncTopicViews is Topics.show()'s topic.views += 1; Play needed an explicit save() for it, so the
// increment is a statement here rather than a field mutation.
func (s *Store) IncTopicViews(topicID int64) error {
	return s.g.Model(models.Topic{}).Where("id = ?", topicID).
		UpdateColumn("views", gorm.Expr("views + 1")).Error
}

func (s *Store) SetTopicLocked(topicID int64, locked bool) error {
	return s.g.Model(models.Topic{}).Where("id = ?", topicID).UpdateColumn("locked", locked).Error
}

func (s *Store) SetTopicHidden(topicID int64, hidden bool) error {
	return s.g.Model(models.Topic{}).Where("id = ?", topicID).UpdateColumn("hidden", hidden).Error
}

func (s *Store) MoveTopic(topicID, toForumID int64) error {
	return s.g.Model(models.Topic{}).Where("id = ?", topicID).UpdateColumn("forum_id", toForumID).Error
}

// DeleteTopic removes the topic. The FKs from Post and Attachment are cascade-free in the legacy schema,
// so the posts go first: Play's topic.delete() relied on Hibernate's CascadeType.ALL on the posts
// collection. The attachments of those posts are deliberately not removed - Attachment.post is a plain
// @ManyToOne with no cascade, so Hibernate refused through Attachment.post_id and Play answered 500, and
// a topic carrying an attachment is still undeletable here.
func (s *Store) DeleteTopic(topicID int64) error {
	return s.g.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("topic_id = ?", topicID).Delete(&models.Post{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Topic{}, topicID).Error
	})
}

// ~~~~~~~~~~~~ Post

func (s *Store) PostByID(id int64) (*models.Post, error) {
	var post models.Post
	err := s.g.First(&post, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &post, err
}

func (s *Store) PostAttachments(postID int64) ([]models.Attachment, error) {
	var out []models.Attachment
	err := s.g.Where("post_id = ?", postID).Order("id").Find(&out).Error
	return out, err
}

// AttachmentByID is Attachment.findById(id), the row forum.Attachments.download() streams.
func (s *Store) AttachmentByID(id int64) (*models.Attachment, error) {
	var attachment models.Attachment
	err := s.g.First(&attachment, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &attachment, err
}

// CreateTopic is Forum.newTopic(): the topic and its first post in one transaction, because a topic
// without a post would never appear in a list ordered by postedAt.
func (s *Store) CreateTopic(forumID, userID int64, subject, content string) (*models.Topic, error) {
	var topic models.Topic
	err := s.g.Transaction(func(tx *gorm.DB) error {
		topic = models.Topic{ForumID: forumID}
		if err := tx.Create(&topic).Error; err != nil {
			return err
		}
		post := models.Post{
			Subject:    sql.NullString{String: subject, Valid: true},
			Content:    content,
			PostedAt:   time.Now(),
			PostedByID: userID,
			TopicID:    topic.ID,
		}
		return tx.Create(&post).Error
	})
	if err != nil {
		return nil, err
	}
	return &topic, nil
}

// Reply adds a post to an existing topic. subject is NULL when the reply form sent none, exactly as
// forum.Topics.createReply() binds the parameter it declares but never renders an input for.
func (s *Store) Reply(topicID, userID int64, subject sql.NullString, content string) (*models.Post, error) {
	post := models.Post{
		Subject:    subject,
		Content:    content,
		PostedAt:   time.Now(),
		PostedByID: userID,
		TopicID:    topicID,
	}
	if err := s.g.Create(&post).Error; err != nil {
		return nil, err
	}
	return &post, nil
}

// ~~~~~~~~~~~~ Message

// MessageInbox is Message.inbox(user, page, pageSize).
func (s *Store) MessageInbox(userID int64, page, pageSize int) ([]models.Message, error) {
	var out []models.Message
	err := s.g.Where("to_id = ?", userID).Order("id").
		Limit(pageSize).Offset(offset(page, pageSize)).Find(&out).Error
	return out, err
}

func (s *Store) MessageInboxCount(userID int64) (int64, error) {
	var n int64
	err := s.g.Model(models.Message{}).Where("to_id = ?", userID).Count(&n).Error
	return n, err
}

// MessageOutbox is Message.outbox(): the alias is needed because "from" is reserved, exactly as the
// Java comment says.
func (s *Store) MessageOutbox(userID int64, page, pageSize int) ([]models.Message, error) {
	var out []models.Message
	err := s.g.Raw(`
		SELECT m.id, m.subject, m.content, m.at, m.readed, m.from_id, m.to_id
		  FROM Message m WHERE m.from_id = ? ORDER BY m.id LIMIT ? OFFSET ?`,
		userID, pageSize, offset(page, pageSize)).Scan(&out).Error
	return out, err
}

func (s *Store) MessageOutboxCount(userID int64) (int64, error) {
	var n int64
	err := s.g.Raw(`SELECT COUNT(*) FROM Message m WHERE m.from_id = ?`, userID).Scan(&n).Error
	return n, err
}

func (s *Store) NewMessagesCount(userID int64) (int64, error) {
	var n int64
	err := s.g.Model(models.Message{}).Where("to_id = ? AND readed = 0", userID).Count(&n).Error
	return n, err
}

// ~~~~~~~~~~~~ User

func (s *Store) UserByID(id int64) (*models.User, error) {
	var user models.User
	err := s.g.First(&user, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &user, err
}

func (s *Store) UserByEmail(email string) (*models.User, error) {
	var user models.User
	err := s.g.Where("email = ?", email).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &user, err
}

func (s *Store) UserByName(name string) (*models.User, error) {
	var user models.User
	err := s.g.Where("name = ?", name).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &user, err
}

func (s *Store) UserByUUID(uuid string) (*models.User, error) {
	var user models.User
	err := s.g.Where("uuid = ?", uuid).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &user, err
}

func (s *Store) IsEmailAvailable(email string) (bool, error) {
	var n int64
	err := s.g.Model(models.User{}).Where("email = ?", email).Count(&n).Error
	return n == 0, err
}

// CreateUser is new User(email, password, name, group) followed by create(): a row that is active,
// not yet confirmed, and carries a fresh Codec.UUID() until the visitor clicks the confirmation link.
func (s *Store) CreateUser(email, passwordHash, name string, groupID int64) (*models.User, error) {
	user := models.User{
		Email:        email,
		PasswordHash: passwordHash,
		Name:         name,
		UUID:         auth.UUID(),
		Active:       true,
		Confirmed:    false,
		GroupID:      groupID,
	}
	if err := s.g.Create(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// SaveUser is user.save() after a field mutation: Play's Hibernate session flushed every field of the
// row, so all six mutable columns are written here. uuid goes back as NULL when it is empty, which is
// what user.uuid = null does (the 1215 rows of the production dump that never logged in read back NULL,
// not ”).
func (s *Store) SaveUser(user *models.User) error {
	uuid := any(user.UUID)
	if user.UUID == "" {
		uuid = nil
	}
	return s.g.Model(models.User{}).Where("id = ?", user.ID).Updates(map[string]any{
		"email":        user.Email,
		"name":         user.Name,
		"passwordHash": user.PasswordHash,
		"uuid":         uuid,
		"active":       bool(user.Active),
		"confirmed":    bool(user.Confirmed),
		"group_id":     user.GroupID,
	}).Error
}

func (s *Store) IsUUIDAvailable(uuid string) (bool, error) {
	var n int64
	err := s.g.Model(models.User{}).Where("uuid = ?", uuid).Count(&n).Error
	return n == 0, err
}

// UsersActive is User.findAllActive(): only members who posted or played, ordered by name. This is
// what /users lists, and countActive() must count the same set or the pagination lies.
func (s *Store) UsersActive(page, pageSize int) ([]models.User, error) {
	var out []models.User
	err := s.g.Raw(activeUsersSQL+" ORDER BY u.name LIMIT ? OFFSET ?", pageSize, offset(page, pageSize)).Scan(&out).Error
	return out, err
}

func (s *Store) CountActiveUsers() (int64, error) {
	var n int64
	err := s.g.Raw("SELECT COUNT(*) FROM (" + activeUsersSQL + ") t").Scan(&n).Error
	return n, err
}

const activeUsersSQL = `
	SELECT u.id, u.email, u.name, u.passwordHash, u.uuid, u.active, u.confirmed, u.group_id
	  FROM User u
	 WHERE u.active = 1
	   AND (u.id IN (SELECT s.user_id FROM PlayedGameScore s) OR u.id IN (SELECT p.postedBy_id FROM Post p))`

func (s *Store) UserPostsCount(userID int64) (int64, error) {
	var n int64
	err := s.g.Model(models.Post{}).Where("postedBy_id = ?", userID).Count(&n).Error
	return n, err
}

// UserTopicsCount is User.getTopicsCount(): distinct topics the user has posted in.
func (s *Store) UserTopicsCount(userID int64) (int64, error) {
	var n int64
	err := s.g.Raw(`SELECT COUNT(DISTINCT t.id) FROM Topic t JOIN Post p ON p.topic_id = t.id WHERE p.postedBy_id = ?`, userID).Scan(&n).Error
	return n, err
}

func (s *Store) UserGamesCount(userID int64) (int64, error) {
	var n int64
	err := s.g.Model(models.PlayedGameScore{}).Where("user_id = ?", userID).Count(&n).Error
	return n, err
}

// UserRecentPosts is User.getRecentsPosts(): the 10 newest posts in visible topics.
func (s *Store) UserRecentPosts(userID int64) ([]models.Post, error) {
	var out []models.Post
	err := s.g.Raw(`
		SELECT p.id, p.subject, p.content, p.postedAt, p.editedAt, p.postedBy_id, p.topic_id
		  FROM Post p JOIN Topic t ON t.id = p.topic_id
		 WHERE p.postedBy_id = ? AND t.hidden = 0
		 ORDER BY p.postedAt DESC LIMIT 10`, userID).Scan(&out).Error
	return out, err
}

// UserRecentGames is User.getRecentsGames(): the 10 newest scored games of the user. The scores rows
// are walked, so a game scored twice appears twice, as in Java.
func (s *Store) UserRecentGames(userID int64) ([]models.PlayedGame, error) {
	var out []models.PlayedGame
	err := s.g.Raw(`
		SELECT g.id, g.begin, g.end, g.scenario_id
		  FROM PlayedGameScore s JOIN PlayedGame g ON g.id = s.playedGame_id
		 WHERE s.user_id = ?
		 ORDER BY g.end DESC LIMIT 10`, userID).Scan(&out).Error
	return out, err
}

// UserCategories is User.getCategories(): every category for an admin group, otherwise the ones its
// group has a Permission row for.
func (s *Store) UserCategories(groupID int64, admin bool) ([]models.Category, error) {
	if admin {
		return s.AllCategories()
	}
	var out []models.Category
	err := s.g.Raw(`
		SELECT DISTINCT c.id, c.name, c.displayOrder
		  FROM Category c JOIN Permission p ON p.category_id = c.id
		 WHERE p.group_id = ? AND p.accessLevel > 0
		 ORDER BY c.id`, groupID).Scan(&out).Error
	return out, err
}

// ~~~~~~~~~~~~ UserGroup

func (s *Store) UserGroupByID(id int64) (*models.UserGroup, error) {
	var group models.UserGroup
	err := s.g.First(&group, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &group, err
}

func (s *Store) UserGroupByName(name string) (*models.UserGroup, error) {
	var group models.UserGroup
	err := s.g.Where("name = ?", name).First(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &group, err
}

func (s *Store) UserGroupUsers(groupID int64, page, pageSize int) ([]models.User, error) {
	var out []models.User
	err := s.g.Where("group_id = ?", groupID).Order("id").
		Limit(pageSize).Offset(offset(page, pageSize)).Find(&out).Error
	return out, err
}

func (s *Store) UserGroupUsersCount(groupID int64) (int64, error) {
	var n int64
	err := s.g.Model(models.User{}).Where("group_id = ?", groupID).Count(&n).Error
	return n, err
}

// ~~~~~~~~~~~~ Permission

// PermissionFor is Permission.findByUserGroupAndCategory(): one row per (group, category), nil when
// the group has none, which is what refuses every profile.
func (s *Store) PermissionFor(groupID, categoryID int64) (*models.Permission, error) {
	var permission models.Permission
	err := s.g.Where("group_id = ? AND category_id = ?", groupID, categoryID).First(&permission).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &permission, err
}

// ~~~~~~~~~~~~ Leaderboard

func (s *Store) ScenarioByID(id int64) (*models.Scenario, error) {
	var scenario models.Scenario
	err := s.g.First(&scenario, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &scenario, err
}

// LastPlayedGames is PlayedGame.getLastPlayedGames().
func (s *Store) LastPlayedGames() ([]models.PlayedGame, error) {
	var out []models.PlayedGame
	err := s.g.Raw(`SELECT id, begin, end, scenario_id FROM PlayedGame ORDER BY end DESC LIMIT 10`).Scan(&out).Error
	return out, err
}

// BestPlayedGame is one entry of PlayedGame.getBestPlayedGamesForScenarioId(): the game plus the
// achievement HQL's `max(s.achivement) as ma` put beside it. showBestGames prints `(int) playedGame[1]`,
// so the score the page shows is this value truncated.
type BestPlayedGame struct {
	Game        models.PlayedGame `gorm:"embedded"`
	Achievement float64           `gorm:"column:achievement"`
}

// BestGamesForScenario is PlayedGame.getBestPlayedGamesForScenarioId(): each user's best achievement in
// that scenario, best first, 10 games. The SQL mirrors the HQL Hibernate passed through -- one aggregate
// select over the score rows joined to their game, grouped by user. Two details carry Play's output:
// the tie-break is descending user id (MariaDB reverses the group scan when sorting by the max, which is
// what the golden pages show), and only the game id and the max are selected, because adding the game's
// own columns changes MariaDB's plan and it then picks a different game per user. The games are read back
// by id afterwards; the page prints the winner and the end date of that picked game.
func (s *Store) BestGamesForScenario(scenarioID int64) ([]BestPlayedGame, error) {
	var picked []struct {
		GameID      int64   `gorm:"column:game_id"`
		Achievement float64 `gorm:"column:achievement"`
		UserID      int64   `gorm:"column:user_id"`
	}
	if err := s.g.Raw(`
		SELECT g.id AS game_id, MAX(s.achivement) AS achievement, s.user_id
		  FROM PlayedGameScore s
		  JOIN PlayedGame g ON s.playedGame_id = g.id
		 WHERE g.scenario_id = ?
		 GROUP BY s.user_id
		 ORDER BY achievement DESC, s.user_id DESC
		 LIMIT 10`, scenarioID).Scan(&picked).Error; err != nil {
		return nil, err
	}

	ids := make([]int64, len(picked))
	for i, p := range picked {
		ids[i] = p.GameID
	}
	games := map[int64]models.PlayedGame{}
	if len(ids) > 0 {
		var rows []models.PlayedGame
		if err := s.g.Where("id IN ?", ids).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, game := range rows {
			games[game.ID] = game
		}
	}

	out := make([]BestPlayedGame, 0, len(picked))
	for _, p := range picked {
		out = append(out, BestPlayedGame{Game: games[p.GameID], Achievement: p.Achievement})
	}
	return out, nil
}

// PlayerScores is PlayedGameScore.getPlayerScores(from, to, page, pageSize): points is the sum of
// achivement/presenceRatio truncated to an integer, exactly as the HQL cast did.
func (s *Store) PlayerScores(from, to time.Time, page, pageSize int) ([]models.PlayerScore, error) {
	type row struct {
		Points    sql.NullInt64 `gorm:"column:points"`
		GameCount int64         `gorm:"column:games"`
		Player    models.User   `gorm:"embedded"`
	}
	q := `
		SELECT CAST(SUM(s.achivement / s.presenceRatio) AS SIGNED) AS points,
		       COUNT(*) AS games,
		       u.id, u.email, u.name, u.passwordHash, u.uuid, u.active, u.confirmed, u.group_id
		  FROM PlayedGameScore s
		  JOIN PlayedGame g ON g.id = s.playedGame_id
		  JOIN User u ON u.id = s.user_id
		 WHERE g.end >= ? AND g.end < ?
		 GROUP BY s.user_id, u.id, u.email, u.name, u.passwordHash, u.uuid, u.active, u.confirmed, u.group_id
		 ORDER BY points DESC, games DESC, u.id ASC
		 LIMIT ? OFFSET ?`
	var rows []row
	if err := s.g.Raw(q, from, to, pageSize, offset(page, pageSize)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]models.PlayerScore, len(rows))
	for i, r := range rows {
		out[i] = models.PlayerScore{
			Index:     int64(offset(page, pageSize)) + int64(i) + 1,
			Player:    r.Player,
			Points:    r.Points,
			GameCount: r.GameCount,
		}
	}
	return out, nil
}

// LastMonthPlayerScores is PlayedGameScore.getLastMonthPlayerScores(): the last month, page 1 of 10. It
// feeds the mini leaderboards of the home page and of the OpenTTD page.
// Java drops the page and pageSize its signature takes and always asks for page 1 of 10, so the arguments
// are gone here. Java reads its own System.currentTimeMillis() for the window; Go takes the app's clock, so
// a gate can freeze it and the leaderboard totals match the instant the oracle was captured.
func (s *Store) LastMonthPlayerScores(now time.Time) ([]models.PlayerScore, error) {
	return s.PlayerScores(now.AddDate(0, -1, 0), now, 1, 10)
}

// ScoreCount is PlayedGameScore.count(from, to): the number of distinct players in the window.
func (s *Store) ScoreCount(from, to time.Time) (int64, error) {
	var n int64
	err := s.g.Raw(`
		SELECT COUNT(DISTINCT s.user_id)
		  FROM PlayedGameScore s JOIN PlayedGame g ON g.id = s.playedGame_id
		 WHERE g.end >= ? AND g.end < ?`, from, to).Scan(&n).Error
	return n, err
}

// WinnerOfGame is PlayedGameScore.getWinner(game): the best achivement/presenceRatio of one game.
func (s *Store) WinnerOfGame(gameID int64) (*models.PlayerScore, error) {
	type row struct {
		Points sql.NullInt64 `gorm:"column:points"`
		Player models.User   `gorm:"embedded"`
	}
	var rows []row
	err := s.g.Raw(`
		SELECT CAST(s.achivement / s.presenceRatio AS SIGNED) AS points,
		       u.id, u.email, u.name, u.passwordHash, u.uuid, u.active, u.confirmed, u.group_id
		  FROM PlayedGameScore s JOIN User u ON u.id = s.user_id
		 WHERE s.playedGame_id = ?
		 ORDER BY points DESC LIMIT 1`, gameID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &models.PlayerScore{Player: rows[0].Player, Points: rows[0].Points}, nil
}

// FirstScores is PlayedGameScore.all().fetch(10), the rows exportCSV writes.
func (s *Store) FirstScores(n int) ([]models.PlayedGameScore, error) {
	var out []models.PlayedGameScore
	err := s.g.Order("id").Limit(n).Find(&out).Error
	return out, err
}

// ~~~~~~~~~~~~ leaderboard writes

// CreatePlayedGame is OpenttdService.saveGame()'s new PlayedGame() with its scenario, begin and end.
// The robot's game starting date is the begin date; a scenario that never ran one gets now().
func (s *Store) CreatePlayedGame(scenarioID int64, begin, end time.Time) (*models.PlayedGame, error) {
	game := models.PlayedGame{ScenarioID: scenarioID, Begin: begin, End: end}
	if err := s.g.Create(&game).Error; err != nil {
		return nil, err
	}
	return &game, nil
}

// CreatePlayedGameScore is the per-participant row saveGame() writes. The column is the schema's own
// typo, achivement.
func (s *Store) CreatePlayedGameScore(gameID, userID int64, achievement, presenceRatio float64) error {
	score := models.PlayedGameScore{
		PlayedGameID:  gameID,
		UserID:        userID,
		Achivement:    achievement,
		PresenceRatio: presenceRatio,
	}
	return s.g.Create(&score).Error
}
