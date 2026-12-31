<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/logo-dark.svg">
    <img src="docs/images/logo-light.svg" alt="" width="72">
  </picture>
</p>

<h1 align="center">Cachearr</h1>

<p align="center">Your movies and TV shows, ready to play from your debrid service.<br>Cachearr finds them, links them and keeps them working.</p>

<p align="center">
  <a href="#install"><b>Install</b></a> ·
  <a href="#a-look-around">Screenshots</a> ·
  <a href="docs/guide.md">User guide</a> ·
  <a href="docs/install.md#if-something-doesnt-work">Help</a>
</p>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/movies-dark.webp">
  <img src="docs/images/movies-light.webp" alt="The Library page: posters of a TV show and movies, with a choice between Movies, TV Shows and Both">
</picture>

**Status: early development.** It's used every day on a real server, but [some services have been tested less than others](#what-it-works-with).

## What it does

You choose a movie or show. Cachearr searches for a copy that TorBox, Real-Debrid or AllDebrid **already has**, so there's nothing to download and no disk to fill. It's usually ready to play in under a minute, in Plex, Jellyfin, Emby or Silo.

- **Picks a good release.** Each one gets a score for quality, size, sound and more, and you can see why.
- **Follows your shows.** New episodes are added after they air.
- **Keeps files working.** It checks them regularly and replaces broken ones. With two debrid services, a backup copy can take over.
- **Finds better versions** later, without interrupting what you're watching.
- **Takes requests** from family and friends, with your approval.
- **Tells you what's new** by email or push, or in Discord, Slack, Telegram and many others.
- **Shows what's worth watching:** popular and trending lists, film collections, and the winners of ten awards by year.
- **Remembers what you watched** on all your media servers, if you want, and tells trackers such as MDBList, Simkl and Yamtrack.
- **Moves you over** from Sonarr and Radarr, without touching your current files.

It never starts a download on purpose, and it collects no usage data.

### How it fits together

```mermaid
flowchart LR
  You([You choose a title]) --> C[Cachearr]
  C -- searches --> P[Prowlarr]
  C -- "what's cached?" --> D[(Debrid service)]
  D -- files --> M[Decypharr]
  C -- adds a link --> L[Library folder]
  M --> S[Media server]
  L --> S
  S --> W([You press play])
```

| Word | What it means |
|---|---|
| **Debrid service** | A paid account, such as TorBox, that stores files online and streams them to you |
| **Cached** | The debrid service already has the file, so it plays right away |
| **Indexer** | A site that lists releases. Prowlarr searches yours for Cachearr |
| **Mount** | A folder on your server that shows the files in your debrid account. Decypharr makes it |
| **Media server** | The app you watch with, such as Plex or Jellyfin |

## Install

You don't need to know Docker or edit any files. A script asks what you use and does the rest.

### 1. Get these ready

- **A Linux server** that stays on, with [Docker](https://docs.docker.com/engine/install/) installed. It should be at home: Real-Debrid and AllDebrid don't allow rented servers.
- **An account with [TorBox](https://torbox.app), [Real-Debrid](https://real-debrid.com) or [AllDebrid](https://alldebrid.com).** One is enough.
- **A free [TMDB](https://www.themoviedb.org/signup) account**, which Cachearr uses for titles and posters.
- **At least one indexer** to search. Prowlarr has a list to choose from.

### 2. Run the setup script

Open a terminal on your server, for example with `ssh you@your-server`. Paste this line and press Enter. It downloads the script:

```bash
curl -fsSL https://raw.githubusercontent.com/sglewis100/cachearr/main/setup.sh -o setup.sh
```

Then start it:

```bash
bash setup.sh
```

It asks one question at a time. **Not sure? Press Enter.** That picks the usual answer. Nothing is written until you say yes at the end, and it never changes containers you already have.

### 3. Open Cachearr

When the script asks **Start it now**, press Enter. It then shows Cachearr's address, such as `http://192.168.1.50:8484`, and a **setup code**. Open the address in a browser, enter the code and create your account. The code makes sure that only you can become the admin.

### 4. Follow the setup wizard

It goes through your debrid service, Decypharr, Prowlarr, TMDB and media server one by one. Each step tells you what to click and where to find the key it needs, then checks that it works. You can stop and continue later.

<img src="docs/images/wizard.webp" alt="The setup wizard: steps on the left, and two debrid services marked Working">

> [!WARNING]
> **Before you add a library to Plex, Jellyfin, Emby or Silo**, turn off preview thumbnails, chapter images, and intro and credits detection. They read every file from start to end, which can be terabytes and get your debrid account limited. The wizard shows where each setting is.
>
> **Set your TV library to the same episode order as Cachearr too.** That's TMDB's, unless you [choose TheTVDB's](docs/guide.md#episode-order). With another order, some episodes get the wrong title or picture.

### 5. Add a movie

Choose **Library**, then **Add movie**. Add one or several, then close the window and open a title. When it says **Ready to watch**, press play in your media server.

**Want more detail?** The [install guide](docs/install.md) explains every question the script asks, shows what you should see at each step, and helps [if something doesn't work](docs/install.md#if-something-doesnt-work). It also covers [installing by hand](docs/install.md#install-by-hand) and [updating](docs/install.md#update).

## A look around

**Every movie shows which file is in use, and why.** Score Facts lists where the points come from.

<img src="docs/images/movie.webp" alt="A movie's page, with its details, the file in use, its backup copy and the Score Facts label">

**Prefer another release?** Choose it yourself. Only ones that can play now are offered first. With **Interactive search** you can type your own words, see everything your indexers have, and say which episode each file is.

<img src="docs/images/results.webp" alt="Search results for a movie, each with its points, size and the service that has it cached">

**Whole shows at once.** Get every season, only new episodes, or just the latest few.

<img src="docs/images/show.webp" alt="A show's page, with 97 episodes ready across three seasons">

<table>
  <tr>
    <td width="50%"><img src="docs/images/file-health.webp" alt="File Health: 266 linked files, all read successfully"><br><b>File Health</b> finds broken files before you do.</td>
    <td width="50%"><img src="docs/images/requests.webp" alt="Requests: two movies and a show waiting for approval"><br><b>Requests</b> from people you share with.</td>
  </tr>
</table>

**Sports, if you want them.** Follow leagues, teams and fighters, and get single events from the past. It's experimental, and off until you turn it on. See [Sports](docs/guide.md#sports).

<table>
  <tr>
    <td width="50%"><img src="docs/images/sports.webp" alt="Sports in the Library, with posters of events and lists to choose a sport and a league"></td>
    <td width="50%"><img src="docs/images/sports-past.webp" alt="Past events, some ready and one with a button to get it"></td>
  </tr>
</table>

<p align="center">
  <img src="docs/images/phone-movies.webp" alt="The Library page on a phone" width="260">
  &nbsp;&nbsp;
  <img src="docs/images/phone-movie.webp" alt="A movie's page on a phone" width="260">
  <br>It works on a phone too, in light or dark.
</p>

<sub>The screenshots show a demo library of freely licensed and public domain titles, with made-up releases. Titles and artwork are from TMDB, and episode lists from TVmaze. The sports are made up, with drawn posters, except the public domain film of Dempsey vs Carpentier from 1921 and its poster ([Wikimedia Commons](https://commons.wikimedia.org/wiki/File:Dempsey_Carpentier_1921_fight_film_poster.jpg)).</sub>

## What it works with

| Kind | Choices |
|---|---|
| Debrid | TorBox, Real-Debrid, AllDebrid |
| Indexers | Prowlarr, Jackett, NZBHydra2, Rats Search |
| Mount | Decypharr, rdt-client, TorBox WebDAV |
| Media server | Silo, Plex, Emby, Jellyfin |
| Titles and artwork | TMDB (needed, free key) |
| Extra details | TheTVDB for episode numbers or the whole episode order, OMDb for IMDb and Rotten Tomatoes scores (both optional, with your own key) |
| Sports schedules (experimental) | Sportarr (optional, no key) |
| Lists | MDBList (optional, free key) |
| Subtitles | Bazarr |
| Watch trackers | MDBList, Simkl, Scrob, Yamtrack |
| Notifications | Email, ntfy, webhooks, and Apprise for more than a hundred others such as Discord, Slack and Telegram |

One of each is enough, and notifications, subtitles, lists and trackers are optional.

**How well tested is it?** It depends on the service:

- **Used every day on a real server:** Silo, Decypharr, Prowlarr, Bazarr, and Usenet from your own provider through Decypharr.
- **Less tested:** Plex, Emby and Jellyfin. They have picked up new titles and removals for real, and Cachearr noticed what was playing on each. Emby shows new titles after about 90 seconds, which is its own default delay.
- **Work for real:** the other indexers, and email, ntfy, webhooks and Apprise. Also MDBList, Yamtrack and Scrob, and reading watch history from Silo, Emby and Jellyfin. Reading it from Plex is less tested.
- **Slow:** TorBox WebDAV, and rdt-client with TorBox, which needs that mount too. New releases take several minutes to show up, and files read several times slower than through Decypharr. Use Decypharr if you can.
- **Experimental:** [sports](docs/guide.md#sports), new in 1.0 beta 1 and off until you turn them on.
- **Not tried for real yet:** TorBox's own Usenet.

## Guides

| Guide | For |
|---|---|
| [Install Cachearr](docs/install.md) | Every step in plain words, starting from nothing, and what to check when something doesn't work |
| [Set up each service](docs/services.md) | Decypharr, Prowlarr, Plex, Jellyfin and all the others |
| [Using Cachearr](docs/guide.md) | Requests, imports, names, notifications, watch history, backups, upgrades and graphics cards |
| [API and MCP server](docs/api.md) | Using Cachearr from scripts, dashboards and AI apps such as Claude |
| [Version history](CHANGELOG.md) | What changed in each version |
| [Security](SECURITY.md) | How to report a security problem privately |
| [Reverse proxy](docs/reverse-proxy.md) | Reaching Cachearr from outside, with nginx, SWAG, Nginx Proxy Manager, Traefik or Caddy |

If you'd rather write the Docker files yourself:

| File | For |
|---|---|
| [compose.stack.example.yaml](compose.stack.example.yaml) | Cachearr with Prowlarr and Decypharr |
| [compose.example.yaml](compose.example.yaml) | Cachearr alone, if you already run the others |
| [compose.decypharr.example.yaml](compose.decypharr.example.yaml) | One Decypharr for each debrid service |
| [compose.gpu.example.yaml](compose.gpu.example.yaml), [compose.nvidia.example.yaml](compose.nvidia.example.yaml) | Previews with a graphics card |

## Good to know about debrid services

- Real-Debrid and AllDebrid are for personal use, and don't allow dedicated, VPS or cloud servers.
- They also can't say what they have cached, so Cachearr tries the best few releases there and leaves the rest for later searches. TorBox can be asked, so it's quicker.
- A mount does the adding. With Decypharr, each debrid service must also be set up there, and its name entered in Cachearr's Decypharr settings.

## Privacy and Terms

Cachearr collects no usage data. It contacts only the services you connect, and the indexers in Prowlarr or NZBHydra2 when they send it there for a file. The [privacy policy](docs/privacy.md) lists what it keeps and what each service gets, and the [terms of use](docs/terms.md) say what's up to you.

This product uses the TMDB API but is not endorsed or certified by TMDB. Exact air times come from [TVmaze](https://www.tvmaze.com) (CC BY-SA). It needs no key, and Cachearr sends it only a show's public ID number. With your own keys, episode numbers also come from [TheTVDB](https://www.thetvdb.com), and scores from [OMDb](https://www.omdbapi.com). Sports schedules come from [Sportarr](https://sportarr.net), with data from [TheSportsDB](https://www.thesportsdb.com). Cachearr isn't endorsed by any of them.

## Develop

Needs Go 1.27 and Node 24. To build the image yourself instead of downloading it:

```bash
docker build -t ghcr.io/sglewis100/cachearr:latest .
```

```bash
go test -race ./...
```

```bash
cd web && npm ci && npm test && npm run build
```

`go run ./cmd/fakeservices` imitates the debrid services, TMDB, Prowlarr, Decypharr and Silo on port 9000, and keeps webhook notifications sent to `/caught`, so you can work without real accounts. Point Cachearr at it with `CACHEARR_DEV_SERVICES=torbox=http://127.0.0.1:9000,realdebrid=http://127.0.0.1:9000,alldebrid=http://127.0.0.1:9000`. The API keys it understands are listed in `internal/fake/fake.go`.

To add a service, write an adapter that describes its settings and capabilities and register it. The settings form is built from that description.

## License

AGPL-3.0. See [LICENSE](LICENSE). The image also contains [Jellyfin's FFmpeg](https://github.com/jellyfin/jellyfin-ffmpeg), a separate program under the GPL.

Cachearr isn't affiliated with or endorsed by any service it connects to.
