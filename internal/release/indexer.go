package release

import (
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
