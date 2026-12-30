package api

import (
	"io"
	"net/http"
	"time"
)

// paced gives up on a request whose body comes in too slowly, so nobody can hold connections open with
// next to nothing.
type paced struct {
	io.ReadCloser
	conn *http.ResponseController
	end  time.Time     // when all of it has to be there
	each time.Duration // for a large file instead: how long it may stand still
}

const bodyTime = 30 * time.Second

func pace(w http.ResponseWriter, r *http.Request) {
	if r.Body != nil && r.Body != http.NoBody {
		r.Body = &paced{ReadCloser: r.Body, conn: http.NewResponseController(w), end: time.Now().Add(bodyTime)}
	}
}

func (p *paced) Read(b []byte) (int, error) {
	end := p.end
	if p.each > 0 {
		end = time.Now().Add(p.each)
	}
	p.conn.SetReadDeadline(end) // where that can't be done, the body just has no limit
	n, err := p.ReadCloser.Read(b)
	if err == nil || err == io.EOF {
		p.conn.SetReadDeadline(time.Time{}) // the answer may take as long as it needs
	}
	return n, err
}
