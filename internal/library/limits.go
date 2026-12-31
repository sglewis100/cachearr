package library

import (
	"context"
	"fmt"
	"time"

	"cachearr/internal/adapter"
	"cachearr/internal/integrations"
	"cachearr/internal/release"
)

// limitDays is how far back a download limit looks.
const limitDays = 30

const overLimits = "The only suitable releases are over the limits set for your debrid service."

func limitsOf(d *integrations.Ready) adapter.Limits {
	if x, ok := d.Service.(adapter.Limited); ok {
		return x.Limits()
	}
	return adapter.Limits{}
}

// allowance is what may still be added to one service.
type allowance struct {
	adapter.Limits
	name string
	used int64
	held map[string]bool // what's there already, so using it adds nothing
}

func (s *Service) allowance(ctx context.Context, d *integrations.Ready) (*allowance, error) {
	a := &allowance{Limits: limitsOf(d), name: d.Name, held: map[string]bool{}}
	if a.MaxSize == 0 && a.Quota == 0 {
		return a, nil
	}
	var err error
	if a.used, err = s.used(ctx, d.Type); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, "SELECT hash FROM copies WHERE service_id=?1 UNION SELECT hash FROM episode_copies WHERE service_id=?1 UNION SELECT hash FROM backups WHERE service_id=?1 UNION SELECT hash FROM sport_files WHERE service_id=?1", d.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		a.held[h] = true
	}
	return a, rows.Err()
}

// used is how much was added to a service lately.
func (s *Service) used(ctx context.Context, service string) (n int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT COALESCE(SUM(size),0) FROM additions WHERE service=? AND at>?", service, s.Now().Add(-limitDays*24*time.Hour).Unix()).Scan(&n)
	return
}

// over says which limit adding something of this size would break, or "".
func (a *allowance) over(size int64) string {
	switch {
	case a.MaxSize > 0 && size > a.MaxSize:
		return fmt.Sprintf("%s in all is over the %d GB limit set for %s.", release.Gigabytes(size), a.MaxSize/1e9, a.name)
	case a.Quota > 0 && a.used+size > a.Quota:
		return fmt.Sprintf("%s more would pass the download limit of %d GB in %d days set for %s.", release.Gigabytes(size), a.Quota/1e9, limitDays, a.name)
	}
	return ""
}

// bytes is the size of the whole release, which can be much more than the wanted file.
func (c *candidate) bytes() int64 {
	if c.size > 0 {
		return c.size
	}
	return c.r.Size
}

// allowed is asked right before something is added, since other searches may have used up the limit.
func (s *Service) allowed(ctx context.Context, c *candidate) error {
	a, err := s.allowance(ctx, c.service)
	if err != nil {
		return err
	}
	if no := a.over(c.bytes()); no != "" {
		return &adapter.Refused{Message: no, Limit: true}
	}
	return nil
}

func (s *Service) count(ctx context.Context, c *candidate) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO additions(service,hash,size,at) VALUES(?,?,?,?)", c.service.Type, c.r.Hash, c.bytes(), s.Now().Unix())
	return err
}

// ShowUse adds how much of its download limit each debrid service has used.
func (s *Service) ShowUse(ctx context.Context, list []*integrations.Integration) error {
	ready, err := s.conn.Ready(ctx, adapter.Debrid)
	if err != nil {
		return err
	}
	for n := range ready {
		quota := limitsOf(&ready[n]).Quota
		if quota == 0 {
			continue
		}
		used, err := s.used(ctx, ready[n].Type)
		if err != nil {
			return err
		}
		for _, i := range list {
			if i.ID == ready[n].ID {
				i.Health.Details = append(i.Health.Details, adapter.Detail{Label: fmt.Sprintf("Added in the last %d days", limitDays), Value: fmt.Sprintf("%s of %d GB", release.Gigabytes(used), quota/1e9)})
			}
		}
	}
	return nil
}
