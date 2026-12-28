package notify

import (
	"context"
	"encoding/json"
	"time"

	"cachearr/internal/auth"
)

// InboxTopic hints that someone's Notifications page changed.
const InboxTopic = "notices"

const (
	keepNews = 90 * 24 * time.Hour
	mostNews = 1000 // on the page, newest first
)

// News is one line of the Notifications page.
type News struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Link  string `json:"link"`
	At    int64  `json:"at"`
	Read  bool   `json:"read"`
}

type Inbox struct {
	Kinds []Kind `json:"kinds"`
	Items []News `json:"items"`
}

// visible picks what a person may see: their own news, and everyone's that their role covers, since
// they joined. News that's also there as their own isn't repeated.
const visible = ` FROM news n WHERE n.at>=(SELECT created_at FROM users WHERE id=?1) AND n.kind IN (SELECT value FROM json_each(?2))
	AND (n.user_id=?1 OR n.user_id IS NULL AND NOT EXISTS(SELECT 1 FROM news m WHERE m.event_id=n.event_id AND m.user_id=?1))`

const seen = "EXISTS(SELECT 1 FROM news_read r WHERE r.user_id=?1 AND r.news_id=n.id)"

func mayKnow(u *auth.User) string { b, _ := json.Marshal(ids(kindsFor(u))); return string(b) }

// Inbox lists everything a person may know about, whatever they chose to be sent.
func (s *Service) Inbox(ctx context.Context, u *auth.User) (*Inbox, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT n.id,n.kind,n.title,n.text,n.link,n.at,"+seen+visible+" ORDER BY n.id DESC LIMIT ?3", u.ID, mayKnow(u), mostNews)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &Inbox{Kinds: kindsFor(u), Items: []News{}}
	for rows.Next() {
		var n News
		if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Text, &n.Link, &n.At, &n.Read); err != nil {
			return nil, err
		}
		out.Items = append(out.Items, n)
	}
	return out, rows.Err()
}

// Unread counts what a person hasn't marked as read, for the menu.
func (s *Service) Unread(ctx context.Context, u *auth.User) (n int, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM (SELECT 1"+visible+" AND NOT "+seen+" ORDER BY n.id DESC LIMIT ?3)", u.ID, mayKnow(u), mostNews).Scan(&n)
	return n, err
}

// MarkRead marks some of a person's news as read.
func (s *Service) MarkRead(ctx context.Context, u *auth.User, list []int64) error {
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT OR IGNORE INTO news_read SELECT ?1,n.id"+visible+" AND n.id IN (SELECT value FROM json_each(?3))", u.ID, mayKnow(u), string(b))
	s.hub.Publish(InboxTopic)
	return err
}

// Prune forgets old news.
func (s *Service) Prune(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM news WHERE at<?", s.Now().Add(-keepNews).Unix())
	return err
}
