package library

import "fmt"

// How the tasks that run by themselves went, in the words of the Tasks page.
const (
	nothingDue   = "Nothing was due"
	whilePaused  = "Paused until File Health goes on"
	noMetadata   = "Metadata isn't connected."
	metadataPage = "/settings/services/metadata"
	mountPage    = "/settings/services/mounts"
)

func updated(n int, what string, changed int) string {
	if changed == 0 {
		return plural(n, what) + " looked at, none changed"
	}
	return fmt.Sprintf("%s looked at, %d updated", plural(n, what), changed)
}

func searching(n int, what string) string {
	if n == 0 {
		return nothingDue
	}
	return "Searching for " + plural(n, what)
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}
