<!-- Made from internal/api/open.go and tools.go. Change those, then run the tests with UPDATE=1. -->
# Using Cachearr From Other Apps

Cachearr has an API, for scripts and dashboards, and an MCP server, for AI apps such as Claude. Both use the same API keys. The same guide is in Cachearr itself, under **My Profile**, with only the calls your account may use.

## Make an API Key

1. Open **My Profile** and find **API Keys**.
2. Choose **Make an API key**, and name it after the app that will use it.
3. Choose what it can do:
   - **Read only** can look at things, and never changes anything.
   - **Read and write** can also add titles, start searches, approve requests and so on.
4. Copy the key. Cachearr shows it once and only keeps a fingerprint of it.

A key acts as you, and never does more than your own role allows. Whatever a key can do, it can't touch passwords, users, services, settings or backups: those need someone who signs in. If a key gets into the wrong hands, delete it on the same page, and it stops working at once.

## Where Apps Can Connect From

An admin chooses this in **Settings**, under **Users**, for the API and the MCP server apart:

| Choice | What it means |
| --- | --- |
| On (Everywhere) | Any address, as far as your router and proxy let it in. |
| On (LAN Only) | Private addresses: 192.168.x.x, 10.x.x.x, 172.16.x.x to 172.31.x.x, their IPv6 counterparts, and the server itself. |
| Off | Nobody. |

To begin with, the API is on for the LAN only and the MCP server is off. Each works without the other. An app that comes through a reverse proxy only counts as being on the LAN if [Cachearr knows the proxy](reverse-proxy.md#tell-cachearr-about-your-proxy).

## Your First Call

Send the key with every call, in a header. Put your own address and key in this example:

```bash
curl -H "Authorization: Bearer YOUR_KEY" http://localhost:8484/api/wanted
```

For apps that can only send a header called `X-Api-Key`, that works too. Never put a key in an address, since those end up in logs.

- Answers are JSON. Times are seconds since 1970, and days are written as 2026-12-29.
- To change something, send JSON in the body:

```bash
curl -X POST -H "Authorization: Bearer YOUR_KEY" \
  -d '{"tmdbId": 10378, "profile": "balanced"}' http://localhost:8484/api/movies
```

- An error has a sentence that says what's wrong, as in `{"error": "…"}`:

| Code | What it means |
| --- | --- |
| 400 | The call couldn't be read. A name may be misspelled. |
| 401 | The key is missing or doesn't work. |
| 403 | The key can only read, its owner's role doesn't allow this, keys can't be used for it, or apps may not connect from there. The answer says which. |
| 404 | There's no such movie, show or request. |
| 409 | It can't be done right now. The answer says why. |
| 422 | A value isn't right. `fields` says which. |
| 429 | Too many wrong keys. Wait as long as `Retry-After` says. |

Cachearr is still before version 1.0, so calls can change between versions.

## Behind a Reverse Proxy

If your proxy asks people to sign in before Cachearr does, as with Authelia, apps with a key can't get past it. Let `/api/` and `/mcp` through without that sign-in. Cachearr still checks the key or the session on every call. [More about reverse proxies](reverse-proxy.md)

## Every Call

### What's Happening

**`GET /api/me`**\
Who the key belongs to, and what they may do. Gives: their username, role and permissions.

**`GET /api/me/viewing`**\
How much the key's owner watched lately, if they keep a history. Gives: time in seconds and titles finished for each day, week or month, and the most watched shows.

| In the address | Type | |
| --- | --- | --- |
| `span` | text | Optional. days for the last 7 days, weeks for the last 4 weeks, or months for the last 12 months. |

**`GET /api/me/viewings`**\
What the key's owner watched, newest first, if they keep a history. Gives: a list of viewings, and the totals of all that match.

| In the address | Type | |
| --- | --- | --- |
| `q` | text | Optional. Words from the title. |
| `kind` | text | Optional. movie or episode. |
| `show` | text | Optional. The exact title of a show. |
| `server` | text | Optional. The name of a media server. |
| `from` | text | Optional. The first day, as in 2026-12-29. |
| `to` | text | Optional. The last day. |
| `skip` | number | Optional. How many to skip, for the next page of 100. |

**`GET /api/playing`**\
What's being played on your media servers right now.

**`GET /api/inbox`**\
The latest notifications.

**`GET /api/inbox/unread`**\
How many notifications are unread.

**`GET /api/activity`**\
What people and Cachearr have done, newest first.

| In the address | Type | |
| --- | --- | --- |
| `before` | number | Optional. Only entries older than this ID, for the next page. |

**`POST /api/activity/search`**\
Searches everything people and Cachearr have done, newest first. Only for admins. Gives: up to 50 entries.

| In the body | Type | |
| --- | --- | --- |
| `words` | list | Optional. Words that must all be there, each as {"text": "word"}. |
| `actor` | text | Optional. The username of who did it. |
| `actions` | list | Optional. Only these actions, as entries name them. |
| `from` | number | Optional. Not before this time. |
| `to` | number | Optional. Not after this time. |
| `before` | number | Optional. Only entries older than this ID, for the next page. |

**`POST /api/inbox/read`**\
Marks notifications as read. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `ids` | list | The IDs of the notifications. |

### Library

**`GET /api/wanted`**\
Everything that's out and wanted but has no file. Gives: a list of movies and episodes, each with why there's no file yet and when it's searched for next.

**`GET /api/calendar`**\
What comes out between two days. Gives: a list of movie releases and episodes.

| In the address | Type | |
| --- | --- | --- |
| `from` | text | The first day, as in 2026-12-29. |
| `to` | text | The last day, at most 62 days later. |

**`GET /api/library/week`**\
How many files arrived and were replaced on each of the last days.

**`GET /api/profiles`**\
The quality profiles. Gives: each profile's ID, name and rules.

**`GET /api/movies`**\
Every movie. Gives: a list with each movie's ID, status, details and file.

**`GET /api/movies/{id}`**\
One movie, with its file, backups, search results and history.

**`GET /api/movies/{id}/related`**\
Its collection and similar movies.

**`GET /api/movies/{id}/scores`**\
Its scores on IMDb and Rotten Tomatoes, if OMDb is connected.

**`GET /api/shows`**\
Every TV show. Gives: a list with each show's ID, details and how many episodes are ready or missing.

**`GET /api/shows/{id}`**\
One show, with every season and episode.

**`GET /api/shows/{id}/related`**\
Similar shows.

**`GET /api/shows/{id}/scores`**\
Its scores on IMDb and Rotten Tomatoes, if OMDb is connected.

**`GET /api/shows/{id}/episodes/{season}/{episode}`**\
One episode's description, director, writers, guest cast and scores. Its IMDb score needs OMDb.

**`GET /api/movies/{id}/preview`**\
What a movie's file says about itself: picture, audio and subtitles. It's read from the mount, so it can take a few seconds. Gives: its length in seconds, width, height, codec and range, with a list each for audio and subtitles.

**`GET /api/shows/{id}/preview`**\
The same for an episode's file.

| In the address | Type | |
| --- | --- | --- |
| `season` | number | The season. Specials are season 0. |
| `episode` | number | The episode. |

**`GET /api/shows/{id}/history`**\
What happened to a show, or to one episode.

| In the address | Type | |
| --- | --- | --- |
| `season` | number | The season, or 0 for the whole show. |
| `episode` | number | The episode, or 0 for the whole show. |

**`GET /api/shows/{id}/results`**\
What the latest search for a season or an episode found. Gives: a list of releases with their score, and why each was or wasn't used.

| In the address | Type | |
| --- | --- | --- |
| `season` | number | The season. Specials are season 0. |
| `episode` | number | The episode, or 0 for the search of the whole season. |

### Finding and Adding

**`GET /api/lookup/movies`**\
Finds movies on TMDB by title. Gives: a list of movies. Those with an id are in the library already.

| In the address | Type | |
| --- | --- | --- |
| `q` | text | The title to look for. A year narrows it down. |

**`GET /api/lookup/shows`**\
Finds TV shows on TMDB by title. Gives: a list of shows. Those with an id are in the library already.

| In the address | Type | |
| --- | --- | --- |
| `q` | text | The title to look for. A year narrows it down. |

**`GET /api/describe/{kind}/{tmdb}`**\
Everything about a title before it's added: its details, and its scores if OMDb is connected. The kind is movies or shows, and tmdb is its number from a lookup. Gives: its details and scores, and its id if it's in the library already.

**`POST /api/movies`**\
Adds a movie and looks for it. *Needs a read and write key.* Gives: the movie.

| In the body | Type | |
| --- | --- | --- |
| `tmdbId` | number | The title's number on TMDB, from a lookup. |
| `profile` | text | The ID of a quality profile, from /api/profiles. |
| `later` | yes/no | Optional. Only add it, without a search. |

**`POST /api/shows`**\
Adds a TV show and looks for its episodes. *Needs a read and write key.* Gives: the show.

| In the body | Type | |
| --- | --- | --- |
| `tmdbId` | number | The title's number on TMDB, from a lookup. |
| `profile` | text | The ID of a quality profile, from /api/profiles. |
| `get` | text | Which episodes: all, latest (the latest season), new (only as they air), first (the first season) or none. |
| `keep` | number | Optional. Keep only this many of the latest episodes. 0 keeps them all. |

**`PATCH /api/movies/{id}`**\
Changes a movie's quality profile. *Needs a read and write key.* Gives: the movie.

| In the body | Type | |
| --- | --- | --- |
| `profile` | text | The ID of a quality profile, from /api/profiles. |

**`PATCH /api/shows/{id}`**\
Changes a show. Send only what should change. *Needs a read and write key.* Gives: the show.

| In the body | Type | |
| --- | --- | --- |
| `profile` | text | Optional. The ID of a quality profile, from /api/profiles. |
| `kind` | text | Optional. How releases number its episodes: standard, daily or anime. |
| `follow` | yes/no | Optional. Get new episodes as they air. |
| `keep` | number | Optional. Keep only this many of the latest episodes. 0 keeps them all. |

**`PUT /api/movies/{id}/wanted`**\
Chooses whether to look for a movie. *Needs a read and write key.* Gives: the movie.

| In the body | Type | |
| --- | --- | --- |
| `wanted` | yes/no | Whether to get it. |

**`PUT /api/shows/{id}/wanted`**\
Chooses whether to get an episode or a whole season. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `season` | number | The season. Specials are season 0. |
| `episode` | number | Optional. The episode. Leave it out for the whole season. |
| `wanted` | yes/no | Whether to get it. |

**`PUT /api/movies/{id}/title`**\
Lists a movie under another of the names TMDB has for it. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `title` | text | One of its aliases, or its own title. |

**`PUT /api/shows/{id}/title`**\
Lists a show under another of the names TMDB has for it. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `title` | text | One of its aliases, or its own title. |

**`DELETE /api/movies/{id}`**\
Removes a movie from the library. Nothing is deleted from the debrid accounts. *Needs a read and write key.*

**`DELETE /api/shows/{id}`**\
Removes a show from the library. Nothing is deleted from the debrid accounts. *Needs a read and write key.*

### Searches and Files

**`POST /api/movies/{id}/search`**\
Searches for a movie now. The search goes on after the answer. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `hash` | text | Optional. Use this release from the search results, rather than the best one. |
| `anyway` | yes/no | Optional. Replace the file even while someone is playing it. |

**`POST /api/shows/{id}/search`**\
Searches for an episode, a season, or everything a show is missing. The search goes on after the answer. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `season` | number | Optional. The season. Leave it out, and the episode, to search for everything that's missing. |
| `episode` | number | Optional. The episode. Leave it out for the whole season. |
| `hash` | text | Optional. Use this release from the search results, rather than the best one. |
| `anyway` | yes/no | Optional. Replace files even while someone is playing them. |

**`POST /api/movies/{id}/refresh`**\
Fetches a movie's details from TMDB again. *Needs a read and write key.*

**`POST /api/shows/{id}/refresh`**\
Fetches a show's details and episodes from TMDB again. *Needs a read and write key.*

**`POST /api/movies/{id}/fix`**\
Checks a movie's file and replaces it if it's broken. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `wrong` | yes/no | Optional. Report it as the wrong video or a bad copy, and replace it even though it plays. |

**`POST /api/shows/{id}/fix`**\
Checks an episode's file and replaces it if it's broken. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `season` | number | The season. Specials are season 0. |
| `episode` | number | The episode. |
| `wrong` | yes/no | Optional. Report it as the wrong video or a bad copy, and replace it even though it plays. |

**`GET /api/files`**\
File Health: broken files, backups and upgrades.

**`GET /api/blacklist`**\
Releases that aren't used, and why. Gives: how many there are, and a list with each release's title, service, hash and reason.

| In the address | Type | |
| --- | --- | --- |
| `q` | text | Optional. Words from the title or the reason. |
| `kind` | text | Optional. open for those that can be allowed again, now for those left alone for a while, wrong for those someone reported, or good for those a service refused for good. |
| `skip` | number | Optional. How many to skip. An answer has 100 at most. |

**`POST /api/blacklist/allow`**\
Lets a release be used again. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `service` | text | The service from the blacklist, or * for a release that isn't used anywhere. |
| `hash` | text | The release's hash from the blacklist. |

### Interactive Search

**`POST /api/movies/{id}/find`**\
Starts an interactive search for a movie: everything the indexers have, for a person to choose from. Nothing changes until you use a release. *Needs a read and write key.* Gives: the search, with its ID. It goes on after the answer.

| In the body | Type | |
| --- | --- | --- |
| `words` | text | What to ask the indexers for, such as the title and the year. |

**`GET /api/movies/{id}/find/{find}`**\
How an interactive search is getting on. Ask about once a second, until working is empty. Gives: the releases found, each with a key, its score and where it's cached. Then the files of an opened release, and how using it went.

**`POST /api/movies/{id}/find/{find}/open`**\
Looks at the files of a release. Some have to be added to the debrid account for that. *Needs a read and write key.* Gives: the search. Follow it as above until opened has the files.

| In the body | Type | |
| --- | --- | --- |
| `key` | number | The release's key in the search. |

**`POST /api/movies/{id}/find/{find}/times`**\
Reads how long the files of the opened release run. That adds the release to the debrid account if it isn't there yet. In a big pack, the first time reads some of the files and the next time the rest. *Needs a read and write key.* Gives: the search. Follow it as above until times in opened is no longer reading. Each file then has its seconds.

| In the body | Type | |
| --- | --- | --- |
| `key` | number | The opened release's key. |

**`POST /api/movies/{id}/find/{find}/use`**\
Links files of the opened release. *Needs a read and write key.* Gives: the search. Follow it as above until done says how it went.

| In the body | Type | |
| --- | --- | --- |
| `key` | number | The opened release's key. |
| `files` | list | The files to use, as opened gave them, with movie set to true for the right one. |
| `anyway` | yes/no | Optional. Replace files even while someone is playing them. |

**`DELETE /api/movies/{id}/find/{find}`**\
Ends an interactive search. Otherwise it's forgotten after two hours. *Needs a read and write key.*

**`POST /api/shows/{id}/find`**\
Starts an interactive search for a show: everything the indexers have, for a person to choose from. Nothing changes until you use a release. *Needs a read and write key.* Gives: the search, with its ID. It goes on after the answer.

| In the body | Type | |
| --- | --- | --- |
| `words` | text | What to ask the indexers for, such as the title and the season. |

**`GET /api/shows/{id}/find/{find}`**\
How an interactive search is getting on. Ask about once a second, until working is empty. Gives: the releases found, each with a key, its score and where it's cached. Then the files of an opened release, and how using it went.

**`POST /api/shows/{id}/find/{find}/open`**\
Looks at the files of a release. Some have to be added to the debrid account for that. *Needs a read and write key.* Gives: the search. Follow it as above until opened has the files.

| In the body | Type | |
| --- | --- | --- |
| `key` | number | The release's key in the search. |
| `season` | number | Optional. In a big pack, the season whose running times are read first. |

**`POST /api/shows/{id}/find/{find}/times`**\
Reads how long the files of the opened release run. That adds the release to the debrid account if it isn't there yet. In a big pack, the first time reads some of the files and the next time the rest. *Needs a read and write key.* Gives: the search. Follow it as above until times in opened is no longer reading. Each file then has its seconds.

| In the body | Type | |
| --- | --- | --- |
| `key` | number | The opened release's key. |
| `season` | number | Optional. The season to read first. |

**`POST /api/shows/{id}/find/{find}/use`**\
Links files of the opened release. *Needs a read and write key.* Gives: the search. Follow it as above until done says how it went.

| In the body | Type | |
| --- | --- | --- |
| `key` | number | The opened release's key. |
| `files` | list | The files to use, as opened gave them, each with its season and episodes. |
| `anyway` | yes/no | Optional. Replace files even while someone is playing them. |

**`DELETE /api/shows/{id}/find/{find}`**\
Ends an interactive search. Otherwise it's forgotten after two hours. *Needs a read and write key.*

### Files and Folders

**`GET /api/files/folders`**\
Compares every title's folder with what's on record, by the names of the files. Nothing changes. Gives: the titles that differ, and folders that belong to no title.

**`GET /api/mounts/folders`**\
Finds release folders in the mounts by the words in their names. Gives: up to 50 folders, each with its path.

| In the address | Type | |
| --- | --- | --- |
| `q` | text | Words from the name of the release. |

**`GET /api/movies/{id}/folder`**\
Compares a movie's folder with what's on record. Nothing changes. Gives: files Cachearr doesn't know (found), with what each seems to be, and files that are missing (gone).

| In the address | Type | |
| --- | --- | --- |
| `from` | text | Optional. A folder in a mount to look in instead, from /api/mounts/folders. |

**`POST /api/movies/{id}/folder/apply`**\
Settles what a folder check found, at most 100 files at a time. *Needs a read and write key.* Gives: how many were done, and which weren't, with why.

| In the body | Type | |
| --- | --- | --- |
| `add` | list | Optional. Files to use, each with path, season, episodes, more (the paths of an episode's other parts), rename (give it Cachearr's name) and replace (even if there's a file already). |
| `gone` | list | Optional. What to do about missing files, each with season, episodes and do: restore, search or stop. |
| `from` | text | Optional. The folder in a mount, if the files are there. |
| `last` | yes/no | Optional. Send true with the last of several calls, so media servers are told once. |

**`GET /api/shows/{id}/folder`**\
Compares a show's folder with what's on record. Nothing changes. Gives: files Cachearr doesn't know (found), with what each seems to be, and files that are missing (gone).

| In the address | Type | |
| --- | --- | --- |
| `from` | text | Optional. A folder in a mount to look in instead, from /api/mounts/folders. |

**`POST /api/shows/{id}/folder/apply`**\
Settles what a folder check found, at most 100 files at a time. *Needs a read and write key.* Gives: how many were done, and which weren't, with why.

| In the body | Type | |
| --- | --- | --- |
| `add` | list | Optional. Files to use, each with path, season, episodes, more (the paths of an episode's other parts), rename (give it Cachearr's name) and replace (even if there's a file already). |
| `gone` | list | Optional. What to do about missing files, each with season, episodes and do: restore, search or stop. |
| `from` | text | Optional. The folder in a mount, if the files are there. |
| `last` | yes/no | Optional. Send true with the last of several calls, so media servers are told once. |

**`POST /api/shows/{id}/confirm`**\
Says that an episode's file is the right one, where Cachearr has doubts. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `season` | number | The season. Specials are season 0. |
| `number` | number | The episode. |

**`POST /api/shows/{id}/order`**\
Puts a season's files with the right episodes. It goes on after the answer. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `season` | number | The season. Specials are season 0. |
| `anyway` | yes/no | Optional. Even while someone is playing one of them. |

**`POST /api/shows/{id}/backups/forget`**\
Forgets backups that hold the wrong episode. Nothing is deleted from the debrid accounts. *Needs a read and write key.* Gives: how many were forgotten.

| In the body | Type | |
| --- | --- | --- |
| `ids` | list | The IDs of the backups, from the show's suspects. |

**`POST /api/shows/{id}/backups/keep`**\
Says that backups in question are right after all. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `ids` | list | The IDs of the backups, from the show's suspects. |

### Requests

**`GET /api/requests`**\
Requests. People who can't approve them only see their own.

**`GET /api/requests/{id}`**\
The title that a request is about.

**`POST /api/requests`**\
Asks for a movie or a show. *Needs a read and write key.* Gives: the request.

| In the body | Type | |
| --- | --- | --- |
| `kind` | text | movie or show. |
| `tmdbId` | number | The title's number on TMDB, from a lookup. |
| `get` | text | Optional. For a show, which episodes: all, latest, new or first. |

**`DELETE /api/requests/{id}`**\
Takes back a request of your own. *Needs a read and write key.*

**`POST /api/requests/{id}/approve`**\
Approves a request. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `profile` | text | The ID of a quality profile, from /api/profiles. |
| `get` | text | Optional. For a show, which episodes: all, latest, new, first or none. |
| `later` | yes/no | Optional. For a movie, only add it, without a search. |

**`POST /api/requests/{id}/decline`**\
Declines a request. *Needs a read and write key.*

| In the body | Type | |
| --- | --- | --- |
| `reason` | text | Optional. Why, for whoever asked. |

## The MCP Server

MCP is how AI apps use other software. With it you can ask things like "what's missing from my library?" or "add the new season of that show". The server is part of Cachearr, at `/mcp`, so there's nothing to install.

In Claude Code, run this with your own address and key:

```bash
claude mcp add --transport http cachearr http://localhost:8484/mcp --header "Authorization: Bearer YOUR_KEY"
```

Many other apps take a small piece of JSON instead:

```json
{
  "mcpServers": {
    "cachearr": {
      "type": "http",
      "url": "http://localhost:8484/mcp",
      "headers": { "Authorization": "Bearer YOUR_KEY" }
    }
  }
}
```

The app must be able to reach that address and to send a header of your own. Apps that run on someone else's servers, such as Claude on the web, can only reach Cachearr if it's open to the internet, and may accept only servers with a sign-in page, which Cachearr's doesn't have.

A read-only key is the safe way to start: the AI can answer questions and can't change a thing. With a read and write key it can do everything in the table below, so keep your app's setting to ask you first.

| Tool | Key | What it does |
| --- | --- | --- |
| `search_library` | Read only | Finds movies and TV shows in the library, with how much of each is ready to watch. Without a query it lists everything, a page at a time. |
| `get_title` | Read only | Everything about one movie or show in the library: plot, cast, people behind it, scores, its file or episodes, what's missing and why, and when it's searched for next. For a show, name a season to see its episodes. Next, use episode_details for one episode, and file_details for audio and subtitles. |
| `find_title` | Read only | Finds movies or TV shows on TMDB, for adding or requesting one. Those with an id are in the library already. |
| `add_title` | Read and write | Adds a movie or a show to the library and starts looking for it. |
| `search_now` | Read and write | Searches right away for a movie, an episode, a season, or everything a show is missing. It runs in the background. |
| `search_results` | Read only | What the latest search for a season or an episode found, and why each release was or wasn't used. For a movie, get_title has them. |
| `set_wanted` | Read and write | Chooses whether to get a movie, a season or an episode. Turning it off stops the searches and keeps a file that's there. |
| `fix_file` | Read and write | Checks the file of a movie or an episode and replaces it if it's broken. Say it's wrong to replace one that plays but is the wrong video or a bad copy. |
| `interactive_search` | Read and write | Asks every indexer and lists everything they have, so the person can choose. Nothing is linked. Next, use interactive_open with a release's number. |
| `interactive_results` | Read only | The results of an interactive search again, or the next ones, or how it's getting on. |
| `interactive_open` | Read and write | Shows the files of a release from an interactive search, and what Cachearr thinks each one is. A release may have to be added to the debrid account for that. How long the files run shows whether they hold what they say. |
| `interactive_use` | Read and write | Links files of the release that interactive_open showed, in place of what's there. Tell the person which files go where, and let them agree first. |
| `interactive_end` | Read and write | Ends an interactive search that's no longer needed. Otherwise it's forgotten after two hours. |
| `change_title` | Read and write | Changes the quality profile of a movie or a show, and for a show whether it's followed, how many episodes it keeps and how they're numbered. Send only what should change. |
| `refresh_title` | Read and write | Fetches a title's details from TMDB again, and a show's episodes with them. Searches do this by themselves now and then. |
| `related_titles` | Read only | The rest of a movie's collection, and titles like this one. Those with an id are in the library already. |
| `scores` | Read only | A title's score on IMDb, of 10, and its Rotten Tomatoes percentage, if OMDb is connected. |
| `show_history` | Read only | What happened to a show, or to one of its episodes, newest first. For a movie, get_title has it. |
| `this_week` | Read only | How many files arrived and were replaced on each of the last seven days. |
| `remove_title` | Read and write | Takes a movie or a whole show out of the library. Nothing is deleted from the debrid accounts. Only use this when the person clearly asked for it. |
| `wanted` | Read only | Movies and episodes that are out and wanted but have no file, with why, and when each is searched for next. |
| `calendar` | Read only | Movies and episodes that come out between two days. |
| `now_playing` | Read only | What's being played on the media servers right now. |
| `file_health` | Read only | Broken files, files worth checking, backups and upgrades. |
| `blacklist` | Read only | Releases that aren't used, and why. |
| `allow_release` | Read and write | Takes a release off the blacklist, so searches may use it again. |
| `requests` | Read only | Who asked for which movies and shows, and what came of it. |
| `request_title` | Read and write | Asks for a movie or a show, for someone to approve. People who manage the library can use add_title instead. |
| `approve_request` | Read and write | Approves a request, which adds the title and looks for it. |
| `decline_request` | Read and write | Declines a request, with a reason for whoever asked. |
| `request_details` | Read only | What a requested title is about, to help decide. Use requests for who asked and what came of it. |
| `withdraw_request` | Read and write | Takes back a request of this person's own. |
| `whoami` | Read only | Who the API key belongs to, and what they may do. |
| `notifications` | Read only | The latest news: what's ready, what broke, and what needs attention. |
| `activity` | Read only | What people and Cachearr have done, newest first. |
| `quality_profiles` | Read only | The quality profiles that a title can have. |
| `title_details` | Read only | Everything about a movie or show that may not be in the library yet, with its scores if OMDb is connected. |
| `episode_details` | Read only | Everything about one episode: plot, director, writers, guest cast and scores. get_title has the show's regular cast. |
| `file_details` | Read only | The picture, audio tracks and subtitles in a movie's or episode's file. It's read from the mount, so it can take a few seconds. |
| `rename_title` | Read and write | Shows a movie or show under another of the names TMDB has for it, and searches for that one first. get_title lists them. Folders and files keep their names. |
| `check_library` | Read only | Compares every title's folder with what's on record, and lists those with files Cachearr doesn't know or that are missing. Nothing changes. Next, use check_folder on one. |
| `find_in_mounts` | Read only | Finds release folders in the debrid mounts by the words in their names, to link files from. Next, use check_folder with a folder's path. |
| `check_folder` | Read only | Compares a title's folder with what's on record, or looks at what a folder in a mount has for it. Nothing changes. Next, use settle_folder. |
| `settle_folder` | Read and write | Uses files that check_folder found, and settles those that are missing. A file takes the place of what's there. Tell the person which files go where, and let them agree first. |
| `confirm_file` | Read and write | Tells Cachearr that an episode's file is the right one, where it has doubts. Only the person can know, so ask them. |
| `fix_order` | Read and write | Puts a season's files with the right episodes, where Cachearr knows which they are. It runs in the background. |
| `settle_backups` | Read and write | Forgets or keeps a show's backups that likely hold the wrong episode, as get_title lists them. Nothing is deleted from the debrid accounts. |
| `mark_read` | Read and write | Marks one notification as read, or all of the latest ones. |
| `watch_history` | Read only | What this person watched on their media servers, newest first, with when, where and how long. Only if they keep a watch history in Cachearr. |
| `viewing_stats` | Read only | Hours watched and titles finished for each day, week or month, with the most watched shows. Only if this person keeps a watch history in Cachearr. |
| `search_activity` | Read only | Searches everything people and Cachearr have done, newest first, by words, person and days. |
