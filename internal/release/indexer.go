package release

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Words keeps only the words of a title, which indexers handle best.
func Words(s string) string {
	return strings.Join(strings.FieldsFunc(strings.NewReplacer("'", "", "’", "", "&", " ").Replace(s), func(r rune) bool { return strings.ContainsRune(" :;,.!?-–—/\\()[]\"*", r) }), " ")
}

// Source identifies a Usenet result. It's hashed, because an indexer's id can contain a key.
func Source(indexer, id, title string, size int64) string {
	if id == "" {
		id = fmt.Sprint(title, " ", size)
	}
	sum := sha256.Sum256([]byte(indexer + "\n" + id))
	return hex.EncodeToString(sum[:])
}

// ReplyHash reads the hash from an indexer's reply to a download: a torrent, or a redirect to a magnet link.
func ReplyHash(res *http.Response, b []byte) (string, error) {
	if res.StatusCode >= 300 && res.StatusCode < 400 {
		if h := MagnetHash(res.Header.Get("Location")); h != "" {
			return h, nil
		}
	}
	if res.StatusCode != 200 {
		return "", errors.New("the indexer didn't provide the torrent")
	}
	return TorrentHash(b)
}

// ReplyNZB returns the file in an indexer's reply. Indexers also report their limits and other trouble
// as a page or a message in its place, which says nothing about the release.
func ReplyNZB(res *http.Response, b []byte) ([]byte, error) {
	if res.StatusCode != 200 || !bytes.Contains(bytes.ToLower(b[:min(len(b), 8<<10)]), []byte("<nzb")) {
		return nil, errors.New("the indexer didn't provide the file")
	}
	return b, nil
}
