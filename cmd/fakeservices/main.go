// Fakeservices imitates every outside service for development. See internal/fake for the keys.
package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"cachearr/internal/fake"
)

func main() {
	w := &fake.World{Mount: os.Getenv("FAKE_MOUNT"), LibraryRoot: os.Getenv("FAKE_LIBRARY"), ShowRoot: "/library/shows", Releases: []fake.Release{
		{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-BEST", Hash: strings.Repeat("a", 40), Size: 2e9},
		{Title: "Big.Buck.Bunny.2008.2160p.WEB-DL.H265-SECOND", Hash: strings.Repeat("8", 40), Size: 19e8, RD: true},
		{Title: "Big.Buck.Bunny.2008.720p.WEB-DL.H264-LOW", Hash: strings.Repeat("7", 40), Size: 3e8, RD: true},
		{Title: "Big.Buck.Bunny.2008.480p.WEB-DL.H264-LOWEST", Hash: strings.Repeat("6", 40), Size: 2e8},
		// A freely licensed movie that really exists, for trials with a real debrid account.
		{Title: "Big.Buck.Bunny.2008.1080p.WEB-DL.H264", Hash: "dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c", Size: 276e6, HideHash: true, Cached: true},
		{Title: "Big.Buck.Bunny.2008.2160p.BluRay.REMUX.DV.H265-HUGE", Hash: strings.Repeat("b", 40), Size: 5e9, Cached: true},
		{Title: "Big.Buck.Bunny.2008.HDCAM.x264", Hash: strings.Repeat("c", 40), Size: 3e8, Cached: true},
		{Title: "Open.Show.S01.1080p.WEB-DL.DDP5.1.H264-GOOD", Hash: strings.Repeat("d", 40), Size: 6e9, Cached: true, RD: true, Files: []string{"Open.Show.S01E01.mkv", "Open.Show.S01E02.mkv", "Open.Show.S01E03.mkv"}},
		{Title: "Open.Show.S01.2160p.WEB-DL.DV.H265-BEST", Hash: strings.Repeat("e", 40), Size: 2e10, Files: []string{"Open.Show.S01E01.mkv"}},
		{Title: "Open.Show.S01E02.2160p.WEB-DL.H265-ONE", Hash: strings.Repeat("f", 40), Size: 4e9, Cached: true},
		{Title: "Open.Show.S01.720p.WEB-DL.H264-SPARE", Hash: strings.Repeat("5", 40), Size: 3e9, RD: true, Files: []string{"Open.Show.S01E01.mkv", "Open.Show.S01E02.mkv", "Open.Show.S01E03.mkv"}},
		{Title: "Open.Show.S02E01.720p.HDTV.x264-FAST", Hash: strings.Repeat("9", 40), Size: 5e8, Cached: true},
	}}
	// A place to send webhook notifications: POST to /caught, and GET it to read them back.
	var mu sync.Mutex
	caught := []json.RawMessage{}
	mux := http.NewServeMux()
	mux.Handle("/", w.Handler())
	mux.HandleFunc("/caught", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20)); err == nil && r.Method == http.MethodPost && json.Valid(b) {
			caught = append(caught, b)
		}
		json.NewEncoder(w).Encode(caught)
	})
	log.Fatal(http.ListenAndServe(":9000", mux))
}
