package release

import (
	"strings"
	"testing"

	"cachearr/internal/adapter"
)

// A complete series whose files count through both seasons, with titles that differ a little here and there.
func TestFilesNumberedThroughTheShow(t *testing.T) {
	var slots []Slot
	for n, list := range []string{
		`The Voltron Trilogy - Original TV Pilot`,
		`Space Explorers Captured
Escape to Another Planet
A Ghost and Four Keys
The Missing Key
Princess Joins Up
The Right Arm of Voltron
The Lion Has New Claws
The Stolen Lion
A Pretty Spy
Secret of the White Lion
Surrender
Bad Birthday Party
The Witch Gets a Facelift
Yurak Gets His Pink Slip
Give Me Your Princess
Bridge on the River Chozzerai
My Brother Is a Robeast
Zarkon Is Dying
The Buried Castle
Pidge's Home Planet
It'll Be a Cold Day
The Deadly Flowers
It Takes Real Lions
Raid of the Alien Mice
Short Run of the Centipede Express
The Invisible Robeast
The Green Medusa
Treasure of Planet Tyrus
Magnetic Attraction
The Sleeping Princess
The Sincerest Form of Flattery
A Transplant for Blue Lion
Attack of the Fierce Frogs
Lotor Traps Pidge
Doom Boycotts the Space Olympics
Lotor's Clone
Lotor's New Hit Man
Raid of the Red Berets
The Captive Comet
The Little Prince
There'll Be a Royal Wedding
The Sand People
Voltron Frees the Slaves
Voltron vs. Voltron
One Princess to Another
The Mighty Space Mouse
Summit Meeting
Return of Coran's Son
Coran's Son Runs Amuck
Zarkon Becomes a Robeast
Lotor, the King
Final Victory`,
		`Dinner and a Show
Envoy from Galaxy Garrison
Mousemania
The Shell Game
The Traitor
Voltron Meets Jungle Woman
Little Buddies
Who Was That Masked Man?
Take a Robot to Lunch
War and Peace ... and Doom!
Who's Flyin' Blue Lion?
Enter Merla: Queen of Darkness
A Ghost of a Chance
To Soothe the Savage Robeast
Doom Girls on the Prowl!
With Friends Like You
Lotor, My Hero?
No Muse Is Good Muse
The Alliance Strikes Back!
Breakin' Up Is Hard to Doom`,
	} {
		for i, title := range strings.Split(list, "\n") {
			slots = append(slots, Slot{Ref: Ref{n, i + 1}, Title: title})
		}
	}
	names := strings.Split(`Voltron - Defender of the Universe - 00 - Fleet of Doom [Movie]
Voltron - Defender of the Universe - 01 - Space Exploreres Captured
Voltron - Defender of the Universe - 02 - Escape to Another Planet
Voltron - Defender of the Universe - 03 - A Ghost and Four Keys
Voltron - Defender of the Universe - 04 - The Missing Key
Voltron - Defender of the Universe - 05 - The Princess Joins Up
Voltron - Defender of the Universe - 06 - The Right Arm of Voltron
Voltron - Defender of the Universe - 07 - The Lion Has New Claws
Voltron - Defender of the Universe - 08 - The Stolen Lion
Voltron - Defender of the Universe - 09 - A Pretty Spy
Voltron - Defender of the Universe - 10 - Secret of the White Lion
Voltron - Defender of the Universe - 11 - Surrender
Voltron - Defender of the Universe - 12 - Bad Birthday Party
Voltron - Defender of the Universe - 13 - The Witch Gets a Face Lift
Voltron - Defender of the Universe - 14 - Yurak Gets His Pink Slip
Voltron - Defender of the Universe - 15 - Give Me Your Princess
Voltron - Defender of the Universe - 16 - Bridge Over the River Chozzerai
Voltron - Defender of the Universe - 17 - My Brother is a Robeast
Voltron - Defender of the Universe - 18 - Zarkon is Dying
Voltron - Defender of the Universe - 19 - The Buried Castle
Voltron - Defender of the Universe - 20 - Pidge's Home Planet
Voltron - Defender of the Universe - 21 - It'll be a Cold Day
Voltron - Defender of the Universe - 22 - The Deadly Flowers
Voltron - Defender of the Universe - 23 - It Takes Real Lions
Voltron - Defender of the Universe - 24 - Raid of the Alien Mice
Voltron - Defender of the Universe - 25 - Short Run of the Centipede Express
Voltron - Defender of the Universe - 26 - The Invisible Robeast
Voltron - Defender of the Universe - 27 - The Green Medusa
Voltron - Defender of the Universe - 28 - The Treasure of Planet Tyrus
Voltron - Defender of the Universe - 29 - Magnetic Attraction
Voltron - Defender of the Universe - 30 - The Sleeping Princess
Voltron - Defender of the Universe - 31 - The Sincerest Form of Flattery
Voltron - Defender of the Universe - 32 - A Transplant for the Blue Lion
Voltron - Defender of the Universe - 33 - Attack of the Fierce Frogs
Voltron - Defender of the Universe - 34 - Lotor Traps Pidge
Voltron - Defender of the Universe - 35 - Doom Boycotts the Space Olympics
Voltron - Defender of the Universe - 36 - Lotor's Clone
Voltron - Defender of the Universe - 37 - Lotor's New Hitman
Voltron - Defender of the Universe - 38 - Raid of the Red Berets
Voltron - Defender of the Universe - 39 - The Captive Comet
Voltron - Defender of the Universe - 40 - The Little Prince
Voltron - Defender of the Universe - 41 - There Will be a Royal Wedding
Voltron - Defender of the Universe - 42 - The Sand People
Voltron - Defender of the Universe - 43 - Voltron Frees the Slaves
Voltron - Defender of the Universe - 44 - Voltron vs Voltron
Voltron - Defender of the Universe - 45 - One Princess to Another
Voltron - Defender of the Universe - 46 - The Mighty Space Mouse
Voltron - Defender of the Universe - 47 - Summit Meeting
Voltron - Defender of the Universe - 48 - Return of Coran's Son
Voltron - Defender of the Universe - 49 - Coran's Son Runs Amuck
Voltron - Defender of the Universe - 50 - Zarkon Becomes a Robeast
Voltron - Defender of the Universe - 51 - Lotor the King
Voltron - Defender of the Universe - 52 - Final Victory
Voltron - Defender of the Universe - 53 - Dinner and a Show
Voltron - Defender of the Universe - 54 - Envoy From Galaxy Garrison
Voltron - Defender of the Universe - 55 - Mousemania
Voltron - Defender of the Universe - 56 - The Shell Game
Voltron - Defender of the Universe - 57 - The Traitor
Voltron - Defender of the Universe - 58 - Voltron Meets Jungle Woman
Voltron - Defender of the Universe - 59 - Little Buddies
Voltron - Defender of the Universe - 60 - Who Was That Masked Man
Voltron - Defender of the Universe - 61 - Take a Robot to Lunch
Voltron - Defender of the Universe - 62 - War and Peace... and Doom!
Voltron - Defender of the Universe - 63 - Who's Flyin' Blue Lion
Voltron - Defender of the Universe - 64 - Enter Merla, Queen of Darkness
Voltron - Defender of the Universe - 65 - A Ghost of a Chance
Voltron - Defender of the Universe - 66 - To Soothe the Savage Robeast
Voltron - Defender of the Universe - 67 - Doom Girls on the Prowl!
Voltron - Defender of the Universe - 68 - With Friends Like You
Voltron - Defender of the Universe - 69 - Lotor, My Hero
Voltron - Defender of the Universe - 70 - No Muse is Good Muse
Voltron - Defender of the Universe - 71 - The Alliance Strikes Back!
Voltron - Defender of the Universe - 72 - Breaking up is Hard to Doom`, "\n")
	s := NewSeries(&adapter.Show{Title: "Voltron: Defender of the Universe", Year: 1984}, "standard", slots)
	check := func(what string, name func(string) string) {
		t.Helper()
		var files []adapter.File
		for _, n := range names {
			files = append(files, adapter.File{Name: name(n) + ".avi", Size: 2e8})
		}
		got := s.Files(files, "Voltron: Defender of the Universe Complete Series MKV")
		if len(got) != 72 {
			t.Errorf("%s: %d of 72", what, len(got))
		}
		for r, f := range got {
			n := r.Number
			if r.Season == 2 {
				n += 52
			}
			if want := name(names[n]) + ".avi"; r.Season == 0 || f.Name != want {
				t.Errorf("%s: %v has %s", what, r, f.Name)
			}
		}
	}
	const show = "Voltron - Defender of the Universe - "
	check("as they are", func(n string) string { return n })
	check("without the show's name", func(n string) string { return strings.TrimPrefix(n, show) })
	check("numbers only", func(n string) string { return n[:len(show)+2] })

	// Numbers that start again say nothing without a season, but titles still do.
	some := []adapter.File{{Name: show + "01 - Surrender.avi", Size: 1}, {Name: show + "02 - Mousemania.avi", Size: 1}, {Name: show + "03 - Something New.avi", Size: 1}}
	if got := s.Files(some, "Voltron: Defender of the Universe Complete Series"); len(got) != 2 || got[Ref{1, 11}] != some[0] || got[Ref{2, 3}] != some[1] {
		t.Error(got)
	}
	for name, want := range map[string]Ref{"Disc 1 Track 3 - The Green Medusa.avi": {1, 27}, "Extras/Disc 2 Track 1 - Mousemania [DVDRip].avi": {2, 3}, "Disc 2 Track 9 - Something New.avi": {}} {
		if got, ok := s.Mentions(name); got != want || ok != (want != Ref{}) {
			t.Error(name, got, ok)
		}
	}
}
