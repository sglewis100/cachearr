package release

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strings"
)

const nzbMark = "nzb:"

// IsNZB reports whether a release's hash is that of a Usenet release.
func IsNZB(hash string) bool { return strings.HasPrefix(hash, nzbMark) }

// NZBHash marks a hash as a Usenet one, and BareNZB takes the mark off again.
func NZBHash(md5 string) string  { return nzbMark + strings.ToLower(md5) }
func BareNZB(hash string) string { return strings.TrimPrefix(hash, nzbMark) }

const maxKeys = 200

// NZBKeys reads the file that describes a Usenet release. The hash is the same whichever indexer the
// file came from. The keys are what TorBox may know the release by: the hashes of the first message of
// each file in it, and of the whole text.
func NZBKeys(b []byte) (hash string, keys []string, err error) {
	bad := errors.New("not a valid NZB file")
	d := xml.NewDecoder(bytes.NewReader(b))
	d.Strict = false
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil } // the parts used here are plain ASCII
	sum := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
	var ids []string
	root, waiting := false, false
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", nil, bad
		}
		e, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		switch e.Name.Local {
		case "nzb":
			root = true
		case "file":
			waiting = true
		case "segment":
			var id string
			if err := d.DecodeElement(&id, &e); err != nil {
				return "", nil, bad
			}
			if id = strings.TrimSpace(id); root && waiting && id != "" {
				ids, waiting = append(ids, id), false
			}
		}
	}
	if len(ids) == 0 {
		return "", nil, bad
	}
	for _, id := range ids[:min(len(ids), maxKeys)] {
		keys = append(keys, sum(id))
	}
	keys = append(keys, sum(string(b)))
	return NZBHash(sum(slices.Min(ids))), keys, nil
}
