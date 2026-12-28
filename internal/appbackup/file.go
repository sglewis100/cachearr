package appbackup

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/crypto/argon2"
)

// A backup file is a line that says what it is, a header anyone can read, and the contents in
// pieces, each sealed with AES-256-GCM. A piece can't be changed, moved, dropped or added
// unnoticed: its nonce has its number and whether it's the last, and the header is signed along.
const (
	magic  = "CACHEARR BACKUP 1\n"
	piece  = 64 << 10
	dbFile = "cachearr.db"
	kyFile = "secret.key"
)

var (
	ErrPassword = errors.New("That's not the password this backup was made with.")
	ErrDamaged  = errors.New("This backup is damaged or incomplete, so nothing was restored.")
	ErrNotOurs  = errors.New("That file isn't a Cachearr backup.")
)

// lock is what the password turns into. The password itself is never kept.
type lock struct {
	Salt    []byte `json:"salt"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"` // KiB
	Threads uint8  `json:"threads"`

	key []byte
}

func newLock(password string) *lock {
	l := &lock{Salt: make([]byte, 16), Time: 3, Memory: 64 << 10, Threads: 1}
	rand.Read(l.Salt)
	l.open(password)
	return l
}

func (l *lock) open(password string) {
	l.key = argon2.IDKey([]byte(password), l.Salt, l.Time, l.Memory, l.Threads, 32)
}

// Header is the part anyone can read.
type Header struct {
	At      int64  `json:"at"`
	Version string `json:"version"`
	Layout  int    `json:"layout"`
	Lock    *lock  `json:"lock"`
	Salt    []byte `json:"salt"`  // makes each file's key its own
	Check   []byte `json:"check"` // tells a wrong password from a damaged file
}

func (h *Header) keys() (cipher.AEAD, []byte, error) {
	k, err := hkdf.Key(sha256.New, h.Lock.key, h.Salt, "cachearr backup", 64)
	if err != nil {
		return nil, nil, err
	}
	b, err := aes.NewCipher(k[:32])
	if err != nil {
		return nil, nil, err
	}
	a, err := cipher.NewGCM(b)
	return a, k[32:], err
}

func nonce(n uint64, last bool) []byte {
	out := make([]byte, 12)
	binary.BigEndian.PutUint64(out[3:], n)
	if last {
		out[11] = 1
	}
	return out
}

type sealer struct {
	w    io.Writer
	aead cipher.AEAD
	sum  []byte
	n    uint64
	buf  []byte
}

func (s *sealer) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		if len(s.buf) == piece { // more is coming, so this isn't the last
			if err := s.flush(false); err != nil {
				return 0, err
			}
		}
		k := min(piece-len(s.buf), len(p))
		s.buf, p = append(s.buf, p[:k]...), p[k:]
	}
	return n, nil
}

func (s *sealer) flush(last bool) error {
	_, err := s.w.Write(s.aead.Seal(nil, nonce(s.n, last), s.buf, s.sum))
	s.n, s.buf = s.n+1, s.buf[:0]
	return err
}

// write packs the files into w.
func write(w io.Writer, h Header, paths map[string]string) error {
	h.Salt = make([]byte, 32)
	rand.Read(h.Salt)
	aead, check, err := h.keys()
	if err != nil {
		return err
	}
	h.Check = check
	head, err := json.Marshal(h)
	if err != nil {
		return err
	}
	lead := append([]byte(magic), binary.BigEndian.AppendUint32(nil, uint32(len(head)))...)
	lead = append(lead, head...)
	if _, err := w.Write(lead); err != nil {
		return err
	}
	sum := sha256.Sum256(lead)
	s := &sealer{w: w, aead: aead, sum: sum[:]}
	z := gzip.NewWriter(s)
	t := tar.NewWriter(z)
	for _, name := range []string{dbFile, kyFile} {
		if err := pack(t, name, paths[name]); err != nil {
			return err
		}
	}
	if err := errors.Join(t.Close(), z.Close()); err != nil {
		return err
	}
	return s.flush(true)
}

func pack(t *tar.Writer, name, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if err := t.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: st.Size(), ModTime: st.ModTime()}); err != nil {
		return err
	}
	_, err = io.Copy(t, f)
	return err
}

// readHeader reads the part before the sealed pieces.
func readHeader(r io.Reader) (*Header, []byte, error) {
	lead := make([]byte, len(magic)+4)
	if _, err := io.ReadFull(r, lead); err != nil || !bytes.HasPrefix(lead, []byte(magic)) {
		return nil, nil, ErrNotOurs
	}
	n := binary.BigEndian.Uint32(lead[len(magic):])
	if n > 4096 {
		return nil, nil, ErrDamaged
	}
	head := make([]byte, n)
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, nil, ErrDamaged
	}
	h := &Header{}
	if json.Unmarshal(head, h) != nil || h.Lock == nil || len(h.Lock.Salt) == 0 || len(h.Salt) == 0 || h.Lock.Threads == 0 || h.Lock.Threads > 8 ||
		h.Lock.Time == 0 || h.Lock.Time > 10 || h.Lock.Memory > 256<<10 { // so a made-up file can't ask for endless work
		return nil, nil, ErrDamaged
	}
	sum := sha256.Sum256(append(lead, head...))
	return h, sum[:], nil
}

type opener struct {
	r    *bufio.Reader
	aead cipher.AEAD
	sum  []byte
	n    uint64
	buf  []byte
	done bool
}

func (o *opener) Read(p []byte) (int, error) {
	for len(o.buf) == 0 {
		if o.done {
			return 0, io.EOF
		}
		b := make([]byte, piece+o.aead.Overhead())
		n, err := io.ReadFull(o.r, b)
		if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
			return 0, ErrDamaged
		}
		_, err = o.r.Peek(1)
		o.done = errors.Is(err, io.EOF)
		if o.buf, err = o.aead.Open(nil, nonce(o.n, o.done), b[:n], o.sum); err != nil {
			return 0, ErrDamaged
		}
		o.n++
	}
	n := copy(p, o.buf)
	o.buf = o.buf[n:]
	return n, nil
}

const largest = 20 << 30 // of what comes out, so a made-up file can't fill the disk

// unpack checks and opens a backup, and writes its files to dir.
func unpack(r io.Reader, password, dir string) (*Header, error) {
	h, sum, err := readHeader(r)
	if err != nil {
		return nil, err
	}
	h.Lock.open(password)
	aead, check, err := h.keys()
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare(check, h.Check) != 1 {
		return nil, ErrPassword
	}
	o := &opener{r: bufio.NewReaderSize(r, piece), aead: aead, sum: sum}
	z, err := gzip.NewReader(o)
	if err != nil {
		return nil, ErrDamaged
	}
	t := tar.NewReader(z)
	for _, want := range []string{dbFile, kyFile} {
		e, err := t.Next()
		if err != nil || e.Name != want || e.Size > largest {
			return nil, ErrDamaged
		}
		f, err := os.OpenFile(filepath.Join(dir, want), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return nil, err
		}
		_, err = io.Copy(f, t)
		if err == nil {
			err = f.Sync()
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, err
		}
	}
	// To the very end, so a file that was cut short is noticed.
	if _, err := t.Next(); !errors.Is(err, io.EOF) {
		return nil, ErrDamaged
	}
	if _, err := io.Copy(io.Discard, z); err != nil {
		return nil, ErrDamaged
	}
	if _, err := io.Copy(io.Discard, o); err != nil || !o.done {
		return nil, ErrDamaged
	}
	return h, nil
}
