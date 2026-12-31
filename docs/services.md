# Set up each service

The setup wizard shows the same instructions. The Docker examples go under `services:` in the `compose.yaml` from [Install Cachearr](install.md) and use its `.env`. In a Compose file of your own, replace `${CONFIG:?}`, `${LIBRARY}` and `${MOUNTS}` with your folders. Create a container's folder in `/srv/config` before its first start, or Docker creates it as root.

<!-- Made from web/src/guides.ts. Change it there, then run: UPDATE=1 npm test -->

## Debrid Services

### TorBox

[Sign up](https://torbox.app) · [Get your API key](https://torbox.app/settings)

1. Create an account and choose a plan. Usenet needs the Pro plan; torrents work on any paid plan.
2. Open your TorBox settings and copy the API key.

### Real-Debrid

It's for personal use from one place at a time, and doesn't allow dedicated, VPS or cloud servers. It can't say what it has cached, so Cachearr tries the best few releases.

[Sign up](https://real-debrid.com) · [Get your API token](https://real-debrid.com/apitoken)

1. Create an account and add premium time.
2. Open the API token page and copy the private token.

### AllDebrid

It's for personal use, and doesn't allow dedicated, VPS or cloud servers. It can't say what it has cached, so Cachearr tries the best few releases.

[Sign up](https://alldebrid.com/register) · [Create an API key](https://alldebrid.com/apikeys)

1. Create an account and add premium time.
2. Open the API keys page, create a key named Cachearr and copy it.

### Usenet via Decypharr

This streams from your own Usenet provider. It has nothing to do with TorBox's Usenet, which is a setting of TorBox. Cachearr uses it only when nothing suitable is cached, unless you choose otherwise. It isn't used for backup copies.

[Decypharr's Usenet settings](https://docs.decypharr.com/guides/quick-start/)

1. You need an account with a Usenet provider, and a Usenet indexer in Prowlarr or NZBHydra2.
2. In Decypharr, open Settings, then **Usenet**, and enter your provider's server, port, username, password and number of connections. Leave a few connections free if you use the provider elsewhere too. Turn on **SSL** and use the provider's SSL port, usually 563. Without it, your password is sent unprotected.
3. On the same page, set **NZB Import Availability Sample %** to 10. Decypharr then checks more of each post before accepting it, so fewer old or removed posts get through. The usual 1 misses many of them.
4. Restart Decypharr, then add this service in Cachearr with Decypharr's address and API token.
5. The mount folder is the one that contains `nzbs`, such as `/mounts/torbox` if it's the same Decypharr.

## Mounts

### Decypharr

One Decypharr can hold several debrid services. With one for each, a backup copy can be the very same release on another service. You can start with one and split later.

[Documentation](https://sirrobot01.github.io/decypharr)

```yaml
  decypharr:
    container_name: decypharr
    image: cy01/blackhole:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/decypharr:/app
      - type: bind
        source: ${MOUNTS}
        target: /mnt/mounts # not /mounts: Ubuntu only allows new mounts under /mnt
        bind: { propagation: rshared } # shares its mount with the others
    ports:
      - "8282:8282"
    devices: [/dev/fuse]
    cap_add: [SYS_ADMIN]
    security_opt: ["apparmor:unconfined"]
    restart: unless-stopped
```

1. Open Decypharr at port 8282. It has a short setup of its own. Under **Authentication**, choose a username and password.
2. Under **Debrid Account**, choose your service and enter the same API key as in Cachearr. Skip Usenet, unless you have a Usenet provider of your own. You can add it later.
3. For the **Download Folder**, enter `/app/downloads`. Cachearr doesn't use it, but Decypharr asks for one.
4. Under **Mount System**, choose DFS. Set the mount path to `/mnt/mounts/torbox`, `/mnt/mounts/realdebrid` or `/mnt/mounts/alldebrid`, the cache directory to `/app/cache`, and the disk cache size to at least `10GB`, or `50GB` if you have room. With the usual `500MB`, files stop being readable when many are added or played at once.
5. Finish its setup. Then open Settings, then Auth, and copy the API token.
6. In Settings, turn off **Hearsay**, unless you want to share with other Decypharr users which releases your debrid service has. It's on by default, and saving Decypharr's settings later can turn it on again, so look at it after each change. If you have several Decypharrs, do this in each one.
7. In Cachearr, the mount folder is the same one without `/mnt`, such as `/mounts/torbox`.

### rdt-client

Decypharr does both jobs in one, and is far faster with TorBox. Choose rdt-client only if you already use it.

[Documentation](https://github.com/rogerfar/rdt-client) · [Zurg, for mounting Real-Debrid](https://github.com/debridmediamanager/zurg-testing)

```yaml
  rdtclient:
    container_name: rdtclient
    image: rogerfar/rdtclient:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/rdtclient/db:/data/db
      - ${CONFIG:?}/rdtclient/downloads:/data/downloads
    ports:
      - "6500:6500"
    restart: unless-stopped
```

1. Open rdt-client at port 6500 and choose a username and password.
2. Choose your debrid service and enter its API key.
3. In its settings, turn off automatic import and automatic delete, so it leaves the rest of your account alone. For what happens when a torrent is finished, choose **No Action**, and for downloading, **Don't download any files to host**.
4. It doesn't show files by itself. Mount the same account under `/mounts`, with rclone or Zurg, and enter that folder below. For TorBox, follow the TorBox WebDAV instructions.

### TorBox WebDAV

TorBox takes several minutes to show new releases this way, and files read several times slower than through Decypharr. Use it for Usenet, or if you can't run Decypharr. Keep it read-only: deleting one file there deletes the whole release from TorBox.

[Get your API key](https://torbox.app/settings) · [rclone's documentation](https://rclone.org/webdav/)

```yaml
  torbox-webdav:
    container_name: torbox-webdav
    image: rclone/rclone:latest
    command: >
      mount torbox: /mnt/mounts/torbox-webdav --read-only --allow-other
      --uid ${PUID:-1000} --gid ${PGID:-1000} --umask 022
      --dir-cache-time 5m --vfs-read-chunk-size 16M
    volumes:
      - ${CONFIG:?}/rclone:/config/rclone
      - type: bind
        source: ${MOUNTS}
        target: /mnt/mounts # not /mounts: Ubuntu only allows new mounts under /mnt
        bind: { propagation: rshared } # shares its mount with the others
    devices: [/dev/fuse]
    cap_add: [SYS_ADMIN]
    security_opt: ["apparmor:unconfined"]
    restart: unless-stopped
```

Before the first start:

1. Create the mount folder on your server, such as `/srv/mounts/torbox-webdav`, and `/srv/config/rclone`.
2. Run `docker compose run --rm torbox-webdav config`. Add a new remote named `torbox`, of the type `webdav`, with the address `https://webdav.torbox.app` and the vendor `other`. The username is `torbox` and the password is your API key.

Then:

1. Start it, and check that the folder on your server lists what's in your TorBox account.
2. Enter `/mounts/torbox-webdav` as the mount folder below.

## Indexers

### Prowlarr

The best choice for most people. It covers torrent and Usenet indexers.

[Documentation](https://wiki.servarr.com/prowlarr)

```yaml
  prowlarr:
    container_name: prowlarr
    image: lscr.io/linuxserver/prowlarr:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/prowlarr:/config
    ports:
      - "9696:9696"
    restart: unless-stopped
```

1. Open Prowlarr at port 9696 and choose a sign-in.
2. Open Indexers, choose **Add Indexer**, and add the ones you use.
3. Open Settings, then General, and copy the API key.

### Jackett

Torrents only. If the same indexers are already in Prowlarr, adding them here only makes more requests.

[Documentation](https://github.com/Jackett/Jackett)

```yaml
  jackett:
    container_name: jackett
    image: lscr.io/linuxserver/jackett:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/jackett:/config
    ports:
      - "9117:9117"
    restart: unless-stopped
```

1. Open Jackett at port 9117.
2. Choose **Add indexer** and add the ones you use.
3. Copy the API key at the top right.

### NZBHydra2

Mostly for Usenet, which needs TorBox Pro and the TorBox WebDAV mount.

[Documentation](https://github.com/theotherp/nzbhydra2)

```yaml
  nzbhydra2:
    container_name: nzbhydra2
    image: lscr.io/linuxserver/nzbhydra2:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/nzbhydra2:/config
    ports:
      - "5076:5076"
    restart: unless-stopped
```

1. Open NZBHydra2 at port 5076.
2. Open Config, then Indexers, and add the ones you use.
3. Open Config, then Main, and copy the API key.

### Rats Search

It joins the BitTorrent network itself, so others there see your address. Think about running it behind a VPN. It works best beside another indexer.

[Documentation](https://github.com/librats/rats-search)

```yaml
  rats-search: # has no sign-in, so its port isn't published
    container_name: rats-search
    build: https://github.com/librats/rats-search.git
    volumes:
      - ${CONFIG:?}/rats-search:/data
    restart: unless-stopped
```

1. Start it once, so that it creates `/srv/config/rats-search/rats.json`, then stop it.
2. In that file, set `"restApi": true`. To keep its collection to yourself, also set `"databaseSharing": false`.
3. Start it again. It needs hours or days to collect enough torrents to be useful.

### Byparr

Some indexers are behind Cloudflare, which Prowlarr and Jackett can't get past alone. Byparr opens those pages in a real browser. It doesn't always succeed, and can use about 1 GB of memory.

[Documentation](https://github.com/ThePhaseless/Byparr)

```yaml
  byparr: # has no sign-in, so its port isn't published
    container_name: byparr
    image: ghcr.io/thephaseless/byparr:latest
    environment: { TZ: "${TZ:-Etc/UTC}" }
    shm_size: 1gb
    tmpfs:
      - /tmp:exec,mode=1777,size=1G # saves wear on the disk
    restart: unless-stopped
```

1. In Prowlarr, open Settings, then Indexers. Under **Indexer Proxies**, add FlareSolverr: Byparr answers in its place. Enter `http://byparr:8191` as the host, and a tag such as `byparr`.
2. Give the same tag to each indexer that needs it. The others don't use Byparr.
3. In Jackett, enter that address as the **FlareSolverr API URL** in its settings instead.

## Metadata

### TMDB

[Sign up](https://www.themoviedb.org/signup) · [Get your API key](https://www.themoviedb.org/settings/api)

1. Create a free account and confirm your email address.
2. Open the API page in your account settings and request a key for personal use.
3. Copy the API key. The longer read access token works too.

### TheTVDB

Optional. Releases often follow TheTVDB's numbers, which split or join some episodes differently than TMDB. With its list, Cachearr can tell which episode such a file really is. You can also number your whole library like TheTVDB. Without a key it uses TVmaze's list, which needs none but covers less. TheTVDB is sent only a show's number.

[Get a key](https://www.thetvdb.com/dashboard/account/apikey) · [How its keys work](https://www.thetvdb.com/api-information)

1. Create an account and sign in.
2. Open **API Keys** in your dashboard and create a v4 key for yourself. Say that it's for personal use with Cachearr.
3. Copy the key and enter it here.
4. If you chose end-user subscriptions as the way it's paid for, enter the PIN from your TheTVDB subscription too. Otherwise leave the PIN empty.

### MDBList

Optional. Fills the [Lists](guide.md#lists) page with charts of what others watch, and adds more collections. One key serves everybody. Cachearr keeps a copy of each list and reads it a few times a day at most, so a free account is enough. People who also want their own lists there connect their own account under Tracking in My Profile.

[Get a key](https://mdblist.com/preferences/)

1. Sign in at MDBList, or create a free account.
2. Open **Preferences**, find **API Access** and create a key.
3. Copy the key and enter it here.

### OMDb

Optional. Shows the scores of IMDb and of Rotten Tomatoes' critics on the pages of your movies and shows. A free key is for personal use and allows 1,000 lookups a day; Cachearr makes one when a page is opened, and keeps the answer for two weeks.

[Get a key](https://www.omdbapi.com/apikey.aspx)

1. Choose the **free** account, and enter your email address and what the key is for.
2. Open the email from OMDb and follow its link to turn the key on.
3. Copy the key from that email.

## Media Servers

### Plex

[Get a claim code](https://www.plex.tv/claim) · [How to find your token](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/)

```yaml
  plex:
    container_name: plex
    image: lscr.io/linuxserver/plex:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}", VERSION: docker, PLEX_CLAIM: "${PLEX_CLAIM:-}" }
    volumes:
      - ${CONFIG:?}/plex:/config
      - ${LIBRARY}:/library:ro
      - ${MOUNTS}:/mounts:ro,rslave
    ports:
      - "32400:32400"
    restart: unless-stopped
```

Already running it? Add these to its `volumes`:

```yaml
      - ${LIBRARY}:/library:ro
      - ${MOUNTS}:/mounts:ro,rslave
```

Before the first start:

1. Get a claim code and add it to `.env` as `PLEX_CLAIM=`. It works for 4 minutes, and only the first start needs it.

Then:

1. Open Plex at port 32400, at `/web`, and sign in.
2. Turn off the settings below **before** you add a library.
3. Add `/library/movies` as a movie library and `/library/shows` as a TV library. Don't add `/mounts`: it would show everything in your account.
4. In the TV library's **Advanced** settings, set **Episode Ordering** to **The Movie Database (Aired)**, which is usual for new libraries. With another order than Cachearr's, some episodes get the wrong title or picture.
5. Find your token, and enter it here.

If Cachearr follows TheTVDB's episode order instead: In the TV library's **Advanced** settings, set **Episode Ordering** to **TheTVDB (Aired)**. Some versions of Plex call it **Alternate**.

> [!WARNING]
> **Turn these off first.** Your files aren't on your disk, so your debrid service has to send every file that gets read. Reading a whole library that way is terabytes, and it can get your account limited.
>
> - **Settings, then Library:** Set these to **Never**: Generate video preview thumbnails, Generate intro video markers, Generate credits video markers, Generate ad video markers, Generate voice activity data, Generate chapter thumbnails.
> - **Settings, then Scheduled Tasks:** Turn off **Perform extensive media analysis during maintenance**.
> - **Settings, then Library:** Turn off **Empty trash automatically after every scan**. With it on, Plex can drop titles while a mount is briefly down, and later add them again without your collections and posters.

### Emby

[Documentation](https://emby.media/support/articles/Home.html)

```yaml
  emby:
    container_name: emby
    image: lscr.io/linuxserver/emby:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/emby:/config
      - ${LIBRARY}:/library:ro
      - ${MOUNTS}:/mounts:ro,rslave
    ports:
      - "8096:8096"
    restart: unless-stopped
```

Already running it? Add these to its `volumes`:

```yaml
      - ${LIBRARY}:/library:ro
      - ${MOUNTS}:/mounts:ro,rslave
```

1. Open Emby at port 8096 and follow its setup.
2. Add `/library/movies` as a movie library and `/library/shows` as a TV library. Don't add `/mounts`: it would show everything in your account. Choose the settings below while you add each one.
3. In the TV library's options, turn on **TheMovieDb** and move it to the top in every list of metadata downloaders and image fetchers: for series, seasons and episodes. Emby prefers TheTVDB unless you change this. With another order than Cachearr's, some episodes get the wrong title or picture.
4. In its settings, open API Keys under Advanced and create one for Cachearr.

If Cachearr follows TheTVDB's episode order instead: In the TV library's options, turn on **TheTVDB** and move it to the top in every list of metadata downloaders and image fetchers: for series, seasons and episodes. Emby does this unless you change it.

> [!WARNING]
> **Turn these off first.** Your files aren't on your disk, so your debrid service has to send every file that gets read. Reading a whole library that way is terabytes, and it can get your account limited.
>
> - **In each library's options:** Set these to **Never**: Generate video preview thumbnails, Generate intro video markers, Generate credits video markers (from Emby 4.11).
> - **In each library's image fetchers:** Turn off **Image Capture**, which makes pictures by reading your videos.

### Jellyfin

[Documentation](https://jellyfin.org/docs/)

```yaml
  jellyfin:
    container_name: jellyfin
    image: lscr.io/linuxserver/jellyfin:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/jellyfin:/config
      - ${LIBRARY}:/library:ro
      - ${MOUNTS}:/mounts:ro,rslave
    ports:
      - "8096:8096"
    restart: unless-stopped
```

Already running it? Add these to its `volumes`:

```yaml
      - ${LIBRARY}:/library:ro
      - ${MOUNTS}:/mounts:ro,rslave
```

1. Open Jellyfin at port 8096 and follow its setup.
2. Add `/library/movies` as a movie library and `/library/shows` as a TV library. Don't add `/mounts`: it would show everything in your account. Choose the settings below while you add each one.
3. In the TV library's options, turn on **TheMovieDb** in every list of metadata downloaders and image fetchers: for series, seasons and episodes. If you use the TheTVDB plugin, keep TheMovieDb above it. With another order than Cachearr's, some episodes get the wrong title or picture.
4. In its dashboard, open API Keys and create one for Cachearr.

If Cachearr follows TheTVDB's episode order instead: Install the **TheTVDB** plugin under Plugins in the dashboard, and restart Jellyfin. Then, in the TV library's options, turn on **TheTVDB** and move it to the top in every list of metadata downloaders and image fetchers: for series, seasons and episodes.

> [!WARNING]
> **Turn these off first.** Your files aren't on your disk, so your debrid service has to send every file that gets read. Reading a whole library that way is terabytes, and it can get your account limited.
>
> - **In each library's options:** Turn off **Enable trickplay image extraction** and **Enable chapter image extraction**.
> - **In each library's image fetchers:** Turn off **Screen Grabber** and **Embedded Image Extractor**, which make pictures by reading your videos.
> - **Plugins:** Leave out plugins that look for intros or credits, such as Intro Skipper.

### Silo

[Documentation](https://github.com/Silo-Server/silo-server)

```yaml
  silo:
    container_name: silo
    image: ghcr.io/silo-server/silo-server:latest
    stop_grace_period: 2m
    environment:
      PUID: "${PUID:-1000}"
      PGID: "${PGID:-1000}"
      TZ: "${TZ:-Etc/UTC}"
      SECRET_KEY: "${SILO_SECRET_KEY:?Set SILO_SECRET_KEY in .env}"
      ENABLE_REDIS: "true"
    volumes:
      - ${CONFIG:?}/silo/config:/config
      - ${CONFIG:?}/silo/transcode:/tmp/silo-transcode
      - ${CONFIG:?}/silo/downloads:/tmp/silo-download-artifacts
      - ${LIBRARY}:/library:ro
      - ${MOUNTS}:/mounts:ro,rslave
    ports:
      - "8090:8080"
    restart: unless-stopped
```

Already running it? Add these to its `volumes`:

```yaml
      - ${LIBRARY}:/library:ro
      - ${MOUNTS}:/mounts:ro,rslave
```

Before the first start:

1. Run `openssl rand -base64 48` and add the result to `.env` as `SILO_SECRET_KEY=`. Keep a copy somewhere safe: without it, what Silo has encrypted can't be recovered.

Then:

1. Open Silo at port 8090 and follow its setup.
2. Add `/library/movies` as a movie library and `/library/shows` as a TV library. Don't add `/mounts`: it would show everything in your account. Choose the settings below while you add each one.
3. In the TV library's settings, open **Metadata**. Under **Episode order** choose **TMDB**, and under **Provider Priority** move **tmdb** above **tvdb** for series, seasons and episodes. With another order than Cachearr's, some episodes get the wrong title or picture.
4. Sign in as an admin, open API Keys in your settings and create one for Cachearr.

If Cachearr follows TheTVDB's episode order instead: In the TV library's settings, open **Metadata**. Under **Episode order** choose **TVDB**, and under **Provider Priority** move **tvdb** above **tmdb** for series, seasons and episodes.

> [!WARNING]
> **Turn these off first.** Your files aren't on your disk, so your debrid service has to send every file that gets read. Reading a whole library that way is terabytes, and it can get your account limited.
>
> - **In each library's advanced settings:** Turn off **Detect intro and credits markers**, which is on for new libraries, **Generate missing previews with FFmpeg** and **Generate chapter thumbnails**.

## Subtitles and Notifications

### Bazarr

Optional. It finds subtitles and saves them beside each video, so it needs to write to the library.

[Documentation](https://wiki.bazarr.media)

```yaml
  bazarr:
    container_name: bazarr
    image: lscr.io/linuxserver/bazarr:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/bazarr:/config
      - ${LIBRARY}:/library
      - ${MOUNTS}:/mounts:ro,rslave
    ports:
      - "6767:6767"
    restart: unless-stopped
```

Already running it? Add these to its `volumes`:

```yaml
      - ${LIBRARY}:/library
      - ${MOUNTS}:/mounts:ro,rslave
```

1. Open Bazarr at port 6767 and choose your languages and subtitle providers.
2. In Cachearr, open Subtitles under Services. It shows what to enter in Bazarr.

### ntfy

Sends notifications to your phone. You can use the free ntfy.sh instead of running your own.

[Documentation](https://docs.ntfy.sh)

```yaml
  ntfy:
    container_name: ntfy
    image: binwiederhier/ntfy:latest
    command: serve
    user: "${PUID:-1000}:${PGID:-1000}"
    environment: { TZ: "${TZ:-Etc/UTC}", NTFY_LISTEN_HTTP: ":8080", NTFY_CACHE_FILE: /data/cache.db }
    volumes:
      - ${CONFIG:?}/ntfy:/data
    ports:
      - "2586:8080"
    restart: unless-stopped
```

1. Install the ntfy app on your phone and subscribe to a topic. Use this server's address, or ntfy.sh if you don't run your own.
2. If you run your own, an admin adds its address in Settings, under Services and Notifications.
3. In My Profile, open Notifications, add ntfy and enter the same topic.

### Apprise

Passes notifications on to over a hundred other services.

[Documentation](https://github.com/caronc/apprise-api)

```yaml
  apprise:
    container_name: apprise
    image: caronc/apprise:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}", APPRISE_STATEFUL_MODE: simple }
    volumes:
      - ${CONFIG:?}/apprise:/config
    ports:
      - "8000:8000"
    restart: unless-stopped
```

1. Open Apprise at port 8000 and create a configuration with the services you want.
2. In My Profile, open Notifications, add Apprise and enter the name of that configuration as its key.
