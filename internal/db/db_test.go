package db

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenTwiceAndHistory(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a b?#.db") // awkward names must work too
	d, err := Open(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("INSERT INTO events(at,actor,action) VALUES(?,'a','b')", time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"UPDATE events SET actor='x'", "DELETE FROM events"} {
		if _, err := d.Exec(q); err == nil {
			t.Errorf("%s should fail", q)
		}
	}
	if _, err := d.Exec("INSERT INTO sessions VALUES('t','nobody',0,0)"); err == nil {
		t.Error("foreign keys are off")
	}
	d.Close()
	if d, err = Open(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	if d.QueryRow("SELECT COUNT(*) FROM events").Scan(&n); n != 1 {
		t.Errorf("%d events after reopening", n)
	}
}

func TestUpgrade(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.db")
	d, err := Open(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	list, _ := migrations(files)
	bad := append(list, migration{"bad", "CREATE TABLE half(x); SELECT nonsense;"})
	if err := migrate(t.Context(), d, p, bad); err == nil {
		t.Fatal("a broken upgrade must fail")
	}
	if _, err := d.Exec("SELECT * FROM half"); err == nil {
		t.Error("a failed upgrade must leave nothing behind")
	}
	good := append(list, migration{"good", "CREATE TABLE extra(x);"})
	if err := migrate(t.Context(), d, p, good); err != nil {
		t.Fatal(err)
	}
	if m, _ := filepath.Glob(p + ".before-*.bak"); len(m) != 1 {
		t.Errorf("want one backup, got %v", m)
	}
	if err := migrate(t.Context(), d, p, list); err == nil || !strings.Contains(err.Error(), "newer version") {
		t.Errorf("older app on newer database: %v", err)
	}
}

// Someone updating from the first version keeps their users, and gets a backup.
func TestUpdateFromFirstVersion(t *testing.T) {
	p := filepath.Join(t.TempDir(), "old.db")
	d, err := Open(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	os.Remove(p)
	d, _ = sql.Open("sqlite", p)
	defer d.Close()
	list, _ := migrations(files)
	if err := migrate(t.Context(), d, p, list[:1]); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("INSERT INTO users(id,username,password_hash,role_id,created_at) VALUES('1','sam','h','admin',0)"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(t.Context(), d, p, list); err != nil {
		t.Fatal(err)
	}
	var name string
	var on bool
	if err := d.QueryRow("SELECT username, totp_secret IS NOT NULL FROM users").Scan(&name, &on); err != nil || name != "sam" || on {
		t.Errorf("%q %v %v", name, on, err)
	}
	if m, _ := filepath.Glob(p + ".before-*.bak"); len(m) != 1 {
		t.Errorf("backups: %v", m)
	}
}

// Files matched by their date lose the penalty for sharing a name; others keep what they had.
func TestNamesakePenalty(t *testing.T) {
	p := filepath.Join(t.TempDir(), "old.db")
	d, _ := sql.Open("sqlite", p)
	defer d.Close()
	list, _ := migrations(files)
	if err := migrate(t.Context(), d, p, list[:8]); err != nil {
		t.Fatal(err)
	}
	points := `[{"label":"Resolution","value":"1080p","got":30,"max":40},{"label":"Title","value":"Another show has the same name","got":-15,"max":0}]`
	for n, title := range []string{"Daily 2026 12 10 Guest 1080p", "Daily S02E03 1080p"} {
		if _, err := d.Exec("INSERT INTO episode_copies(show_id,season,number,service_id,service,hash,title,target,size,score,points,manual,added,linked_at) VALUES('x',1,?,'','','',?,'',1,15,?,0,0,0)", n, title, points); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(t.Context(), d, p, list); err != nil {
		t.Fatal(err)
	}
	for n, want := range []string{`30 [{"label":"Resolution","value":"1080p","got":30,"max":40}]`, "15 " + points} {
		var got string
		if err := d.QueryRow("SELECT score||' '||points FROM episode_copies WHERE number=?", n).Scan(&got); err != nil || got != want {
			t.Errorf("%s %v", got, err)
		}
	}
}

// The container is read-only, so there's nowhere to put temporary files.
func TestNeedsNoTemporaryFolder(t *testing.T) {
	d, err := Open(t.Context(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.QueryRow("PRAGMA temp_store").Scan(&n); err != nil || n != 2 {
		t.Error("temporary data isn't kept in memory", n, err)
	}
}

// Requests used to go with the person who made them. The new table keeps every one there is.
func TestRequestsOutliveUsers(t *testing.T) {
	p := filepath.Join(t.TempDir(), "old.db")
	d, _ := sql.Open("sqlite", p+"?_pragma=foreign_keys(1)")
	defer d.Close()
	list, _ := migrations(files)
	if err := migrate(t.Context(), d, p, list[:18]); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO users(id,username,password_hash,role_id,created_at) VALUES('1','sam','h','limited',0)",
		"INSERT INTO requests(id,user_id,kind,tmdb_id,title,year,poster,get,status,title_id,decided_by,decided_at,created_at) VALUES('r','1','movie',5,'Elf',2003,'','','approved','m','ann',7,6)"} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(t.Context(), d, p, list); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	var title, by, m string
	var at int
	if err := d.QueryRow("SELECT title,decided_by,title_id,created_at FROM requests").Scan(&title, &by, &m, &at); err != nil || title != "Elf" || by != "ann" || m != "m" || at != 6 {
		t.Error(title, by, m, at, err)
	}
}

// Each of a person's own services gets a name and choices of its own, starting with what they had.
func TestOwnServicesSplit(t *testing.T) {
	p := filepath.Join(t.TempDir(), "old.db")
	d, _ := sql.Open("sqlite", p)
	defer d.Close()
	list, _ := migrations(files)
	if err := migrate(t.Context(), d, p, list[:38]); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO users(id,username,password_hash,role_id,created_at,notices) VALUES('A','a','x','admin',1,'{\"digest\":true}'),('B','b','x','limited',1,'{\"quiet\":true}'),('C','c','x','limited',1,'')",
		"INSERT INTO ways(user_id,type,secrets,enabled) VALUES('A','ntfy',x'01',0),('A','email',NULL,0)",
		"INSERT INTO notices(user_id,way,kind,title,text,link,at,send_at) VALUES('A','ntfy','ready','','','',1,1),('B','email','ready','','','',1,1)",
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(t.Context(), d, p, list); err != nil {
		t.Fatal(err)
	}
	var ways, notices string
	if err := d.QueryRow("SELECT group_concat(x,' ') FROM (SELECT user_id||':'||type||':'||enabled||':'||options||':'||(id='email') x FROM ways ORDER BY user_id,type)").Scan(&ways); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow("SELECT group_concat(n.user_id||':'||w.type,' ') FROM notices n JOIN ways w ON w.user_id=n.user_id AND w.id=n.way").Scan(&notices); err != nil {
		t.Fatal(err)
	}
	if want := `A:email:0:{"digest":true}:1 A:ntfy:0:{"digest":true}:0 B:email:1:{"quiet":true}:1`; ways != want || notices != "A:ntfy B:email" {
		t.Error(ways, notices)
	}
}
