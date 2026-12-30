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
| 403 | The key can only read, its owner's role doesn't allow this, or keys can't be used for it. |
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
Its scores on IMDb, Rotten Tomatoes and Metacritic, if OMDb is connected.

**`GET /api/shows`**\
Every TV show. Gives: a list with each show's ID, details and how many episodes are ready or missing.

**`GET /api/shows/{id}`**\
One show, with every season and episode.

**`GET /api/shows/{id}/related`**\
Similar shows.

**`GET /api/shows/{id}/scores`**\
Its scores on IMDb, Rotten Tomatoes and Metacritic, if OMDb is connected.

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

### Requests

**`GET /api/requests`**\
Requests. People who can't approve them only see their own.

**`GET /api/requests/{id}`**\
One request.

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
| `get_title` | Read only | Everything about one movie or show in the library: its file or episodes, what's missing and why, and when it's searched for next. For a show, name a season to see its episodes. |
| `find_title` | Read only | Finds movies or TV shows on TMDB, for adding or requesting one. Those with an id are in the library already. |
| `add_title` | Read and write | Adds a movie or a show to the library and starts looking for it. |
| `search_now` | Read and write | Searches right away for a movie, an episode, a season, or everything a show is missing. It runs in the background. |
| `search_results` | Read only | What the latest search for a season or an episode found, and why each release was or wasn't used. For a movie, get_title has them. |
| `set_wanted` | Read and write | Chooses whether to get a movie, a season or an episode. Turning it off stops the searches and keeps a file that's there. |
| `fix_file` | Read and write | Checks the file of a movie or an episode and replaces it if it's broken. Say it's wrong to replace one that plays but is the wrong video or a bad copy. |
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
| `notifications` | Read only | The latest news: what's ready, what broke, and what needs attention. |
| `activity` | Read only | What people and Cachearr have done, newest first. |
| `quality_profiles` | Read only | The quality profiles that a title can have. |
