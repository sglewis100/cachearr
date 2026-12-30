package api

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSlowBodies(t *testing.T) {
	quick, large := 300*time.Millisecond, false
	got := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := &paced{ReadCloser: r.Body, conn: http.NewResponseController(w), end: time.Now().Add(quick)}
		if large {
			p.each = quick
		}
		_, err := io.ReadAll(p)
		time.Sleep(2 * quick) // an answer may take longer than the body
		if err == nil {
			err = r.Context().Err()
		}
		got <- err
	}))
	defer srv.Close()
	send := func(pause time.Duration) error {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		io.WriteString(c, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 4\r\n\r\n")
		for range 4 {
			time.Sleep(pause)
			io.WriteString(c, "x")
		}
		return <-got
	}
	if err := send(0); err != nil {
		t.Error("a normal body:", err)
	}
	if send(quick/2) == nil {
		t.Error("a trickle was read to the end")
	}
	large = true
	if err := send(quick / 2); err != nil {
		t.Error("a file that keeps coming:", err)
	}
	if send(3*quick) == nil {
		t.Error("a file that stood still was waited for")
	}
}
