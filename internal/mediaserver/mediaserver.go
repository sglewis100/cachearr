// Package mediaserver holds what media servers have in common, and connects Plex, Emby and Jellyfin.
package mediaserver

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"cachearr/internal/adapter"
	"cachearr/internal/remote"
)

func Register(r *adapter.Registry) {
	registerPlex(r)
	registerEmby(r)
	registerJellyfin(r)
}

// Under reports whether folder is root or somewhere inside it.
func Under(folder, root string) bool {
	root = filepath.Clean(root)
	return folder == root || strings.HasPrefix(folder, strings.TrimSuffix(root, "/")+"/")
}

// Present climbs from a folder that was removed to one that's still there, since servers don't
// scan a missing path. It never goes above the library's own folder.
func Present(folder, root string) string {
	root = filepath.Clean(root)
	for folder != root {
		if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		folder = filepath.Dir(folder)
	}
	return folder
}

// Uncovered is the answer when no library of a server has a folder.
func Uncovered(server, folder string) error {
	return &remote.Outage{Message: "No " + server + " library covers " + folder + ". Add that folder to a library in " + server + "."}
}

// Cachearr names every folder it makes after the title's TMDB number.
var numbered = regexp.MustCompile(`\{tmdb-(\d+)\}`)

func fromPath(path string) int {
	if m := numbered.FindStringSubmatch(path); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return 0
}
