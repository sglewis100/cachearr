package notify

import (
	"cachearr/internal/timing"
	"context"
	"encoding/json"
	"slices"

	"cachearr/internal/auth"
)

// InboxTopic hints that someone's Notifications page changed.
const InboxTopic = "notices"

const (
	mostNews = 1000 // on the page, newest first
)

// News is one line of the Notifications page.
type News struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Text  string `json:"text"`
	By    string `json:"by"`
	Link  string `json:"link"`
	At    int64  `json:"at"`
	Read  bool   `json:"read"`
	Waits []Wait `json:"waits,omitempty"`
}

// Wait is a service that hasn't been sent the news yet.
type Wait struct {
	Name string `json:"name"`
	At   int64  `json:"at"`
}

type happening struct {
	at    int64
	title string
}

// waits lists what still has to be sent to a person.
func (s *Service) waits(ctx context.Context, u *auth.User) (map[happening][]Wait, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT n.at,n.title,n.way,COALESCE(w.type,''),COALESCE(w.name,''),n.send_at FROM notices n LEFT JOIN ways w ON w.user_id=n.user_id AND w.id=n.way
		WHERE n.user_id=? ORDER BY n.send_at,n.id`, u.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[happening][]Wait{}
	for rows.Next() {
		var h happening
		var way, typ string
		var w Wait
		if err := rows.Scan(&h.at, &h.title, &way, &typ, &w.Name, &w.At); err != nil {
			return nil, err
		}
		if way == email {
			w.Name = "your email"
		} else if d, ok := s.own.Get(typ); ok && w.Name == "" {
			w.Name = "your " + d.Name
		}
		out[h] = append(out[h], w)
	}
	return out, rows.Err()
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

// Inbox lists what a person chose to see here, whatever they chose to be sent.
func (s *Service) Inbox(ctx context.Context, u *auth.User) (*Inbox, error) {
	waits, err := s.waits(ctx, u)
	if err != nil {
		return nil, err
	}
	on, kinds, err := s.onPage(ctx, u)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT n.id,n.kind,n.title,n.text,CASE WHEN n.user_id IS NULL AND NOT ?4 THEN '' ELSE n.by END,n.link,n.at,"+seen+visible+" ORDER BY n.id DESC LIMIT ?3", u.ID, on, mostNews, slices.Contains(u.Permissions, auth.ApproveRequests)) // who asked for what is for those who handle requests
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &Inbox{Kinds: kinds, Items: []News{}}
	for rows.Next() {
		var n News
		if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Text, &n.By, &n.Link, &n.At, &n.Read); err != nil {
			return nil, err
		}
		n.Waits = waits[happening{n.At, n.Title}]
		if n.Kind == "ready" && !u.Can(auth.ManageLibrary) {
			n.Text = whichOnes(n.Text)
		}
		out.Items = append(out.Items, n)
	}
	return out, rows.Err()
}

// Unread counts what a person hasn't marked as read, for the menu.
func (s *Service) Unread(ctx context.Context, u *auth.User) (n int, err error) {
	on, _, err := s.onPage(ctx, u)
	if err != nil {
		return 0, err
	}
	err = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM (SELECT 1"+visible+" AND NOT "+seen+" ORDER BY n.id DESC LIMIT ?3)", u.ID, on, mostNews).Scan(&n)
	return n, err
}

// MarkRead marks some of a person's news as read.
func (s *Service) MarkRead(ctx context.Context, u *auth.User, list []int64) error {
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	on, _, err := s.onPage(ctx, u)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT OR IGNORE INTO news_read SELECT ?1,n.id"+visible+" AND n.id IN (SELECT value FROM json_each(?3))", u.ID, on, string(b))
	s.hub.Publish(InboxTopic)
	return err
}

// Prune forgets old news.
func (s *Service) Prune(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM news WHERE at<?", s.Now().Add(-s.Timing.For(timing.News)).Unix())
	return err
}
