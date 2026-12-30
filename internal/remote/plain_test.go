package remote

import (
	"encoding/json"
	"testing"
)

func TestTextsWithCodes(t *testing.T) {
	for in, want := range map[string]string{
		`"Law &amp; Order"`: "Law & Order", `"Law \u0026amp; Order"`: "Law & Order", `"&quot;Hi&quot; &#39;there&#x27;"`: `"Hi" 'there'`,
		`"AT&T, R&B and &copy"`: "AT&T, R&B and &copy", `"&nosuchcode;"`: "&nosuchcode;", `"Caf&eacute;"`: "Café", `"a\\b"`: `a\b`, `"&lt;b&gt;"`: "<b>",
	} {
		var got string
		if err := json.Unmarshal(plain([]byte(in)), &got); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, err, want)
		}
	}
}
