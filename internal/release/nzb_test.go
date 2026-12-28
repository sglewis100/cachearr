package release

import (
	"slices"
	"testing"
)

const nzbHead = `<?xml version="1.0" encoding="iso-8859-1"?><!DOCTYPE nzb PUBLIC "-//newzBin//DTD NZB 1.1//EN" "http://www.newzbin.com/DTD/nzb/nzb-1.1.dtd"><nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">`

func TestNZBKeys(t *testing.T) {
	one := `<file poster="a" subject="x &quot;y&quot;"><groups><group>a.b</group></groups><segments><segment bytes="1" number="1">b@x</segment><segment bytes="1" number="2">c@x</segment></segments></file>`
	two := `<file poster="b"><segments><segment number="1">a@x</segment></segments></file>`
	h, keys, err := NZBKeys([]byte(nzbHead + one + two + `</nzb>`))
	if err != nil || !IsNZB(h) || len(keys) != 3 || len(BareNZB(h)) != 32 {
		t.Fatal(h, keys, err)
	}
	// md5 of "b@x", the first message of the first file
	if keys[0] != "205111a56270af10d6268190d84b6076" {
		t.Error(keys)
	}
	again, more, err := NZBKeys([]byte(nzbHead + "<!-- another indexer -->" + two + one + `</nzb>`))
	if err != nil || again != h || !slices.Contains(more, keys[0]) || !slices.Contains(more, keys[1]) {
		t.Error("the same post from another indexer should be recognized", again, err)
	}
	for _, x := range []string{"", "<html>limit reached</html>", nzbHead + "</nzb>", `<?xml version="1.0"?><error code="429"/>`, nzbHead + `<file><segments><segment>a`} {
		if _, _, err := NZBKeys([]byte(x)); err == nil {
			t.Errorf("accepted %q", x)
		}
	}
}
