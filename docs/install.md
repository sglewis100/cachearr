# Install Cachearr

These steps start from nothing and end with a movie playing. You need a Linux server with Docker and Docker Compose, and an account with TorBox, Real-Debrid or AllDebrid. Real-Debrid and AllDebrid are for personal use and don't allow dedicated, VPS or cloud servers.

## The four folders

| On your server | In the containers | What it holds | Who needs it |
|---|---|---|---|
| `/srv/config` | `/config`, `/data` or `/app` | Each container's settings, such as `/srv/config/prowlarr`. Cachearr's database and keys are in `/srv/config/cachearr` | Each container, only its own |
| `/srv/library` | `/library` | Cachearr's links, in `movies` and `shows` | Cachearr, media servers |
| `/srv/mounts` | `/mounts` | Your debrid mounts, such as `/mounts/torbox` | Cachearr, media servers. Decypharr has it as `/mnt/mounts` |
| `/srv/backup` | `/backup` | Backups of Cachearr itself, best on another disk | Cachearr |

The folders on your server can be anywhere. **The `/library` and `/mounts` paths inside the containers must be the same everywhere.** Only what creates a mount, such as Decypharr, sees the mounts folder as `/mnt/mounts`, because Ubuntu doesn't allow new mounts outside `/mnt`. Each link in `/library` holds the full path of its file in `/mounts`, and your media server follows that path by itself. If its paths differ, titles show up but don't play.

## 1. Run the setup script

[setup.sh](../setup.sh) asks about each service: Decypharr, rdt-client, Prowlarr, Jackett, Byparr, NZBHydra2, Rats Search, Plex, Jellyfin, Emby, Silo, Bazarr and more. For each one you choose:

1. **Yes, and it's already installed.** The script looks at its container and says which volumes to add or change. It never changes the container itself.
2. **Yes, add it to the compose file.** The script writes it with the right paths.
3. **No.**

Copy `setup.sh` to your server and run it as the user who should own the files:

```bash
bash setup.sh
```

It suggests free ports and folders, and writes nothing until you confirm at the end. You get `compose.yaml`, `.env`, and `next-steps.txt` with what's left to do and the addresses to enter in Cachearr. If Cachearr's folder has a compose file made by the script, run it again to change your choices. It keeps a copy of the old files.

Prefer to do it by hand? See [Install by hand](#install-by-hand).

### While this repository is private

GitHub asks for a sign-in before it gives out the image. Create a [personal access token (classic)](https://github.com/settings/tokens/new?scopes=read:packages&description=Cachearr%20image) with only `read:packages`, then sign in on the server with your GitHub username. Paste the token when it asks for a password.

```bash
docker login ghcr.io
```

## 2. Start it

Follow `next-steps.txt`. Then run this in Cachearr's folder:

```bash
docker compose up -d
```

Open Cachearr at `http://your-server:8484` and **create the admin account right away**. Until then, anyone who can reach the page can create it.

## 3. Follow the setup wizard

It goes through your debrid services, mounts, indexers, TMDB, library folders and media servers, with instructions for each. It checks every connection, and reads your media servers' settings to warn about the ones that use up your bandwidth. You can leave and continue later, or open it again from Settings.

[Set up each service](services.md) has the same instructions.

> [!WARNING]
> **Before you add a library to a media server, turn off everything that reads whole files:** preview thumbnails, chapter images, and intro and credits detection. Your debrid service has to send every one of those files. For a whole library that's terabytes, and it can get your account limited.

## 4. Try it

Add a movie in Cachearr. It should go from searching to ready in under a minute if it's cached, then play in your media server.

| What you see | What to check |
|---|---|
| Decypharr's mount folder is empty | `docker compose logs decypharr`, and that `/dev/fuse` exists on the server. `mount failed: Permission denied` usually means its mount path isn't under `/mnt`: use `/mnt/mounts/torbox` in Decypharr and `/mounts/torbox` everywhere else |
| Cachearr can't write to a folder | The folder's owner, and `PUID` and `PGID` in `.env` |
| It's ready in Cachearr but doesn't play | The two `volumes` lines on your media server, including `rslave` |
| Prowlarr or Bazarr doesn't accept the name in the address | Add its container name, such as `prowlarr`, to the allowed hosts in its Settings, General, then restart it |
| Names like `decypharr` can't be found | Both containers must be on the same Docker network |

## Install by hand

1. Create the four folders, and `cachearr`, `prowlarr` and `decypharr` in `/srv/config`. They must belong to the user in `.env`. If Docker has to create them, they belong to root and Cachearr can't write there. Create `/srv/cachearr` for the next two files.
2. Save [compose.stack.example.yaml](../compose.stack.example.yaml) as `compose.yaml` and [.env.example](../.env.example) as `.env`. If you already run Prowlarr and Decypharr, use [compose.example.yaml](../compose.example.yaml) instead, and set `MOUNTS` to the folder one level above your mounts.
3. Fill in `.env`. The number of your user is what `id` shows.
4. Add any other service from [Set up each service](services.md). Create its folder first.
5. Give a media server you already have these two volumes:

```yaml
      - /srv/library:/library:ro
      - /srv/mounts:/mounts:ro,rslave
```

`rslave` lets it see a mount again after the mount restarts. Without it, you'd have to restart the media server too.

## Reach it from outside

See [Reverse proxy](reverse-proxy.md). Don't open port 8484 to the internet directly.

## Update

```bash
docker compose pull && docker compose up -d
```

Everything is kept in `/srv/config/cachearr`. Back up the whole folder, or use App Backups in Cachearr with `/backup`. `secret.key` unlocks your saved API keys, and without it they have to be entered again.

Updates never change `compose.yaml`, so what you add to it stays. Running `setup.sh` again in the same folder does replace it, and keeps a copy. To add things of your own that the script leaves alone, put them in `compose.override.yaml` beside it. Docker Compose reads both:

```yaml
services:
  prowlarr:
    mem_limit: 512m
  something-else:
    image: example/something-else:latest
```

## Start over

This removes the containers. Your debrid account isn't changed.

```bash
docker compose down
```

Then delete `/srv/cachearr`, the folders of these containers in `/srv/config`, and what's in `/srv/library`. Leave `/srv/mounts` alone until `ls` shows it's empty: while a mount is still there, deleting from it deletes from your debrid account.
