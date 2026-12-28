# Install Cachearr

These steps start from nothing and end with a movie playing. You need a Linux server with Docker and Docker Compose, and an account with TorBox, Real-Debrid or AllDebrid. Real-Debrid and AllDebrid are for personal use and don't allow dedicated, VPS or cloud servers.

Already running Prowlarr and Decypharr? Use [compose.example.yaml](../compose.example.yaml) in step 2, and set `MOUNTS` to the folder one level above your existing mount.

## The three folders

| On your server | In the containers | What it holds | Who needs it |
|---|---|---|---|
| `/srv/library` | `/library` | Cachearr's links, in `movies` and `shows` | Cachearr, media servers |
| `/srv/mounts` | `/mounts` | Your debrid mounts, such as `/mounts/torbox` | Cachearr, Decypharr, media servers |
| `/srv/backup` | `/backup` | Backups of Cachearr itself, best on another disk | Cachearr |

The folders on your server can be anywhere. **The paths inside the containers must be the same everywhere.** Each link in `/library` holds the full path of its file in `/mounts`, and your media server follows that path by itself. If its paths differ, titles show up but don't play.

## 1. Create the folders

```bash
sudo mkdir -p /srv/library /srv/mounts /srv/backup
```

```bash
sudo chown "$(id -u):$(id -g)" /srv/library /srv/mounts /srv/backup
```

Make a folder for Cachearr's own files, with a folder in it for each container. Create them yourself, or Docker creates them as root and Cachearr can't write there.

```bash
mkdir -p ~/cachearr/data ~/cachearr/prowlarr ~/cachearr/decypharr && cd ~/cachearr
```

## 2. Add the two files

Copy these into `~/cachearr`:

- [compose.stack.example.yaml](../compose.stack.example.yaml), saved as `compose.yaml`
- [.env.example](../.env.example), saved as `.env`

Open `.env` and set your time zone, and the numbers `id` shows for your user. If a port is taken, change it there.

### While this repository is private

GitHub asks for a sign-in before it gives out the image. Create a [personal access token (classic)](https://github.com/settings/tokens/new?scopes=read:packages&description=Cachearr%20image) with only `read:packages`, then sign in on the server with your GitHub username. Paste the token when it asks for a password.

```bash
docker login ghcr.io
```

## 3. Start it

```bash
docker compose up -d
```

Open Cachearr at `http://your-server:8484` and **create the admin account right away**. Until then, anyone who can reach the page can create it.

## 4. Set up Decypharr

Open `http://your-server:8282`. It has a short setup of its own:

1. **Authentication:** choose a username and password.
2. **Debrid account:** choose your service and enter its API key: [TorBox](https://torbox.app/settings), [Real-Debrid](https://real-debrid.com/apitoken) or [AllDebrid](https://alldebrid.com/apikeys/).
3. **Usenet:** skip it.
4. **Download folder:** `/app/downloads`. Cachearr doesn't use it, but Decypharr asks for one.
5. **Mount system:** choose DFS. Set the mount path to `/mounts/torbox`, `/mounts/realdebrid` or `/mounts/alldebrid`, and the cache directory to `/app/cache`.

Then check on the server that the mount is there. It should list a folder named `__all__`:

```bash
ls /srv/mounts/torbox
```

For more debrid services, see [One Decypharr or several](../README.md#one-decypharr-or-several).

## 5. Set up Prowlarr

Open `http://your-server:9696`, choose a sign-in, and add your indexers. Its API key is under Settings, then General.

## 6. Connect everything in Cachearr

In Cachearr's settings, open **Services** and add:

| Service | Address | Also needed |
|---|---|---|
| Your debrid service | | The same API key as in Decypharr |
| Decypharr | `http://decypharr:8282` | The API token from its settings, under Auth, and the mount path from step 4 |
| Prowlarr | `http://prowlarr:9696` | Its API key |
| TMDB | | A free API key: [sign up](https://www.themoviedb.org/signup), then [create it](https://www.themoviedb.org/settings/api) |

The library folders, `/library/movies` and `/library/shows`, are already filled in.

## 7. Connect your media server

Add these two lines to its `volumes`. They go in whatever file runs it now:

```yaml
      - /srv/library:/library:ro
      - /srv/mounts:/mounts:ro,rslave
```

`rslave` lets the media server see a mount again after Decypharr restarts. Without it, you'd have to restart the media server too.

Don't have one yet? This adds Jellyfin to the end of `compose.yaml`. Run `mkdir jellyfin` first.

```yaml
  jellyfin:
    image: jellyfin/jellyfin:latest
    user: "${PUID:-1000}:${PGID:-1000}"
    volumes:
      - ./jellyfin:/config
      - ${LIBRARY}:/library:ro
      - ${MOUNTS}:/mounts:ro,rslave
    ports:
      - "8096:8096"
    restart: unless-stopped
```

> [!WARNING]
> **Before you add a library, turn off everything that reads whole files.** Your files aren't on your disk, so your debrid service has to send every one of them. For a whole library that's terabytes, and it can get your account limited. Turn off:
>
> - video preview thumbnails (Jellyfin calls them trickplay)
> - chapter images or thumbnails
> - intro, credits and ad detection
> - loudness analysis, and any other deep audio or video analysis
>
> Check both the library's own settings and the scheduled tasks. In Plex, also turn off "Empty trash automatically after every scan", or it can drop titles while a mount is briefly down.

Then add `/library/movies` as a movie library and `/library/shows` as a TV library. Don't add `/mounts`: it would show everything in your account.

Last, add the media server under Services in Cachearr, so new titles show up there right away.

## 8. Try it

Add a movie in Cachearr. It should go from searching to ready in under a minute if it's cached, then play in your media server.

| What you see | What to check |
|---|---|
| Decypharr's mount folder is empty | `docker compose logs decypharr`, and that `/dev/fuse` exists on the server |
| Cachearr can't write to a folder | The folder's owner, and `PUID` and `PGID` in `.env` |
| It's ready in Cachearr but doesn't play | The two `volumes` lines on your media server, including `rslave` |
| Names like `decypharr` can't be found | Both containers must be on the same Docker network |

## Reach it from outside

See [Reverse proxy](reverse-proxy.md). Don't open port 8484 to the internet directly.

## Update

```bash
docker compose pull && docker compose up -d
```

Everything is kept in `data`. Back up the whole folder, or use App Backups in Cachearr with `/backup`. `secret.key` unlocks your saved API keys, and without it they have to be entered again.

## Start over

This removes the containers. Your debrid account isn't changed.

```bash
docker compose down
```

Then delete `~/cachearr` and what's in `/srv/library`. Leave `/srv/mounts` alone until `ls` shows it's empty: while a mount is still there, deleting from it deletes from your debrid account.
