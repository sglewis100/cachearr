package release

import (
	"bytes"
	"crypto/sha1"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

var errTorrent = errors.New("not a valid torrent")

// Hash checks an info hash and writes it the usual way, or returns "".
func Hash(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 32 {
		if b, err := base32.StdEncoding.DecodeString(strings.ToUpper(s)); err == nil {
			return hex.EncodeToString(b)
		}
	}
	if b, err := hex.DecodeString(s); err == nil && len(b) == 20 {
		return strings.ToLower(s)
	}
	return ""
}

// MagnetHash returns the info hash in a magnet link, or "".
func MagnetHash(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "magnet" {
		return ""
	}
	for _, x := range u.Query()["xt"] {
		if h, ok := strings.CutPrefix(x, "urn:btih:"); ok {
			return Hash(h)
		}
	}
	return ""
}

// TorrentHash returns the info hash of a .torrent file.
func TorrentHash(b []byte) (string, error) {
	if len(b) == 0 || b[0] != 'd' {
		return "", errTorrent
	}
	for p := 1; p < len(b) && b[p] != 'e'; {
		k, err := skip(b, p, 0)
		if err != nil {
			return "", err
		}
		v, err := skip(b, k, 0)
		if err != nil {
			return "", err
		}
		if bytes.Equal(b[p:k], []byte("4:info")) {
			h := sha1.Sum(b[k:v])
			return hex.EncodeToString(h[:]), nil
		}
		p = v
	}
	return "", errTorrent
}

// skip returns where the bencoded value at p ends.
func skip(b []byte, p, depth int) (int, error) {
	if p >= len(b) || depth > 50 {
		return 0, errTorrent
	}
	switch c := b[p]; {
	case c == 'i':
		if n := bytes.IndexByte(b[p:], 'e'); n > 0 {
			return p + n + 1, nil
		}
	case c == 'l' || c == 'd':
		p++
		for p < len(b) && b[p] != 'e' {
			var err error
			if p, err = skip(b, p, depth+1); err != nil {
				return 0, err
			}
		}
		if p < len(b) {
			return p + 1, nil
		}
	case c >= '0' && c <= '9':
		n := bytes.IndexByte(b[p:min(len(b), p+12)], ':')
		if n < 1 {
			break
		}
		size, err := strconv.Atoi(string(b[p : p+n]))
		if end := p + n + 1 + size; err == nil && size >= 0 && end <= len(b) {
			return end, nil
		}
	}
	return 0, errTorrent
}
