# Install Cachearr

These steps start from nothing and end with a movie playing. You don't need to know Docker. Whenever something should appear on your screen, this page says what.

1. [Get ready](#1-get-ready)
2. [Open a terminal on your server](#2-open-a-terminal-on-your-server)
3. [Run the setup script](#3-run-the-setup-script)
4. [Start it and create your account](#4-start-it-and-create-your-account)
5. [Follow the setup wizard](#5-follow-the-setup-wizard)
6. [Try it](#6-try-it)

Stuck? See [If something doesn't work](#if-something-doesnt-work).

## 1. Get ready

| You need | Where to get it |
|---|---|
| A Linux server that stays on, such as a mini PC with Ubuntu or Debian | At home. Real-Debrid and AllDebrid are for personal use and don't allow dedicated, VPS or cloud servers |
| Docker, which runs Cachearr and the programs around it | [Install Docker](https://docs.docker.com/engine/install/), and choose your Linux version there. Docker Compose comes with it |
| A debrid account. One is enough | [TorBox](https://torbox.app), [Real-Debrid](https://real-debrid.com) or [AllDebrid](https://alldebrid.com) |
| A TMDB account, for titles and posters. It's free | [Sign up at TMDB](https://www.themoviedb.org/signup) |
| At least one indexer, which is a site that lists releases | You choose from Prowlarr's list in step 5 |
| A media server. You can add one now or use yours | Plex, Jellyfin, Emby or Silo |

**Some words you'll see:**

- A **container** is a program that Docker runs, kept apart from the rest of your server. Cachearr is one, and so is Prowlarr.
- A **mount** is a folder that shows the files in your debrid account as if they were on your server. Decypharr makes it.
- A **port** is the number after the colon in an address, such as `8484` in `http://192.168.1.50:8484`. It says which program you want.
- An **API key** is a long password that lets one program use another. You copy it from one page and paste it into another.

## 2. Open a terminal on your server

A terminal is a window where you type commands. If your server has a screen, open the Terminal app there. From another computer, open Terminal (Mac or Linux) or PowerShell (Windows), and type this with your own username and your server's address:

```bash
ssh you@192.168.1.50
```

Enter your password when it asks. Nothing shows while you type it, which is normal.

Now check that Docker is ready:

```bash
docker ps
```

You should see a line that starts with `CONTAINER ID`. If you see something else:

| You see | Do this |
|---|---|
| `command not found` | [Install Docker](https://docs.docker.com/engine/install/) first |
| `permission denied` | Run `sudo usermod -aG docker $USER`, then sign out of the server and back in |

## 3. Run the setup script

Paste this line and press Enter. It downloads the script, and shows nothing if it worked:

```bash
curl -fsSL https://raw.githubusercontent.com/sglewis100/cachearr/main/setup.sh -o setup.sh
```

Then start it, as the user who should own the files:

```bash
bash setup.sh
```

It asks one question at a time. **If you're not sure, press Enter.** That picks the answer in [brackets], which suits most people. Nothing is written until you say yes at the end.

### What it asks

| Question | What to answer |
|---|---|
| Where should the compose file go? | Press Enter for `/srv/cachearr`. The folder holds the file that tells Docker what to run |
| Will you be using Decypharr, Prowlarr, and so on? | One question for each program. See below |
| Which debrid services do you have? | The numbers of yours, such as `1` for TorBox, or `1 2` for two of them |
| One Decypharr or one for each? | It asks this only if you chose several. One is simpler. One for each makes better backup copies. You can [change it later](guide.md#one-decypharr-or-several) |
| Folders on this server | Press Enter for each. If you have a second disk, put the backup folder there |
| User, group and time zone | Press Enter. They're already filled in for you |
| Graphics chip | Press Enter. It asks only if your server has one |
| Ports | Press Enter. It has already looked for free ones |
| Write them? | Press Enter to say yes, or `n` to stop without changing anything |

For each program you can choose:

1. **Yes, and it's already installed.** The script looks at its container and says which lines to add or change. It never changes the container itself.
2. **Yes, add it to the compose file.** The script adds it with the right settings.
3. **No.**

It knows Decypharr, rdt-client, TorBox WebDAV, Prowlarr, Jackett, Byparr, NZBHydra2, Rats Search, Plex, Jellyfin, Emby, Silo, Bazarr, ntfy and Apprise. **Starting from nothing?** Enter gives you Decypharr, Prowlarr and Byparr, which is a good start. Answer `2` for the media server you want.

At the end it may ask for your password, because it creates folders that need it.

You now have three files in `/srv/cachearr`: `compose.yaml`, `.env` with your answers, and `next-steps.txt` with every address you need in step 5. To change your answers, run the script again. It keeps a copy of the old files.

Prefer to do it by hand? See [Install by hand](#install-by-hand).

## 4. Start it and create your account

Read what the script printed. **If it lists something to do first,** such as lines to add to a container you already have, do that. It's also saved in `next-steps.txt`.

If nothing has to be done first, the script asks **Start it now**. Press Enter. Otherwise, start it yourself:

```bash
cd /srv/cachearr
```

```bash
docker compose up -d
```

The first start downloads a few programs, so it can take some minutes. At the end, each one says `Started`.

Now open Cachearr in a browser. The script shows the address, such as `http://192.168.1.50:8484`. It asks for a **setup code**, so that nobody else who finds the page can become the admin. This shows the code:

```bash
docker exec cachearr cachearr setup-code
```

It's also in the container's log. Enter it and create the admin account. After that, the code is gone and never needed again.

## 5. Follow the setup wizard

After you create the account, the wizard opens by itself. It has a step for each part, tells you where to click and which key to copy, and checks every connection.

<img src="images/wizard.webp" alt="The setup wizard: steps on the left, and two debrid services marked Working">

| Step | What you do |
|---|---|
| Debrid services | Paste the API key from your debrid account |
| Mounts | Open Decypharr in another tab, go through its short setup, and copy its API token to Cachearr. Also turn off **Hearsay** there (see below) |
| Indexers | Open Prowlarr in another tab, add the indexers you want, and copy its API key to Cachearr. |
| Titles and artwork | Paste your TMDB API key |
| Library folders | Press **Save and continue**. The folders are already filled in |
| Media servers | Connect Plex, Jellyfin, Emby or Silo. Set the TV library to the same episode order as Cachearr (TMDB's, unless you chose TheTVDB's), or some episodes get the wrong title or picture. The wizard shows where, and warns you about settings that use up your bandwidth |
| Quality | Choose what you want for new titles, such as 1080p or 4K |
| Test title | Add a movie to see that it all works |

> [!TIP]
> **Two kinds of addresses.** In your browser, you open Prowlarr at `http://192.168.1.50:9696`. But programs find each other by name, so in Cachearr you enter `http://prowlarr:9696`. `next-steps.txt` lists both.

**One setting to change in Decypharr: Hearsay.** It tells other Decypharr users which releases your debrid service has, and it's on by default. If you don't want to share that, open Decypharr's Settings, then **Hearsay**, clear **Enable local Hearsay** and save. Look at it again whenever you've changed other settings in Decypharr, because saving can turn it back on. If you have several Decypharrs, do this in each one.

You can leave the wizard and continue later, or open it again from Settings. [Set up each service](services.md) has the same instructions on one page.

> [!WARNING]
> **Before you add a library to a media server, turn off everything that reads whole files:** preview thumbnails, chapter images, and intro and credits detection. Your debrid service has to send every one of those files. For a whole library that's terabytes, and it can get your account limited.

In your media server, add `/library/movies` as a movie library and `/library/shows` as a TV library. Don't add `/mounts`: it would show everything in your account.

## 6. Try it

In Cachearr, choose **Library**, then **Add movie**, and pick one that's out to stream or buy. The search comes back so you can add more. Choose **Open** beside the movie you added. It should go from searching to **Ready to watch** in under a minute if it's cached. Then play it in your media server.

That's it. Next, you may want to [bring your titles over from Sonarr and Radarr](guide.md#moving-from-sonarr-and-radarr), [turn on backups](guide.md#backups-of-cachearr), or [invite people to request titles](guide.md#requests).

## If something doesn't work

Run commands that start with `docker compose` in Cachearr's folder: type `cd /srv/cachearr` first.

| What you see | What to check |
|---|---|
| Cachearr's page doesn't open | Wait half a minute and reload. Then run `docker compose ps`: each line should say `Up`. If Cachearr's doesn't, `docker compose logs cachearr` says why |
| `denied` or `unauthorized` when it starts | An old GitHub sign-in on the server can cause this. Cachearr's image needs none: run `docker logout ghcr.io`, then try again |
| Decypharr's mount folder is empty | `docker compose logs decypharr`, and that `/dev/fuse` exists on the server. `mount failed: Permission denied` usually means its mount path isn't under `/mnt`: use `/mnt/mounts/torbox` in Decypharr and `/mounts/torbox` everywhere else |
| Cachearr can't write to a folder | The folder's owner, and `PUID` and `PGID` in `.env` |
| It's ready in Cachearr but doesn't play | The two `volumes` lines on your media server, including `rslave`. See [the folders](#how-the-folders-work) |
| Prowlarr or Bazarr doesn't accept the name in the address | Add its container name, such as `prowlarr`, to the allowed hosts in its Settings, General, then restart it |
| Names like `decypharr` can't be found | Both containers must be on the same Docker network |

## How the folders work

The setup script takes care of this. It's good to know if you change something later, or already run a media server.

| On your server | In the containers | What it holds | Who needs it |
|---|---|---|---|
| `/srv/config` | `/config`, `/data` or `/app` | Each container's settings, such as `/srv/config/prowlarr`. Cachearr's database and keys are in `/srv/config/cachearr` | Each container, only its own |
| `/srv/library` | `/library` | Cachearr's links, in `movies` and `shows` | Cachearr, media servers |
| `/srv/mounts` | `/mounts` | Your debrid mounts, such as `/mounts/torbox` | Cachearr, media servers. Decypharr has it as `/mnt/mounts` |
| `/srv/backup` | `/backup` | Backups of Cachearr itself, best on another disk | Cachearr |

The folders on your server can be anywhere. **The `/library` and `/mounts` paths inside the containers must be the same everywhere.** Only what creates a mount, such as Decypharr, sees the mounts folder as `/mnt/mounts`, because Ubuntu doesn't allow new mounts outside `/mnt`. Each link in `/library` holds the full path of its file in `/mounts`, and your media server follows that path by itself. If its paths differ, titles show up but don't play.

## Install by hand

This does what the setup script does, for people who prefer to write the files themselves.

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

Go to Cachearr's folder, then get the new version and restart:

```bash
cd /srv/cachearr
```

```bash
docker compose pull && docker compose up -d
```

Your library, users and settings stay as they are. The version is shown at the bottom of the menu.

Everything is kept in `/srv/config/cachearr`. Back up the whole folder, or use App Backups in Cachearr with `/backup`. `secret.key` unlocks your saved API keys, and without it they have to be entered again.

Updates never change `compose.yaml`, so what you add to it stays. Running `setup.sh` again in the same folder does replace it, and keeps a copy. To add things of your own that the script leaves alone, put them in `compose.override.yaml` beside it. Docker Compose reads both:

```yaml
services:
  prowlarr:
    mem_limit: 512m
  something-else:
    image: example/something-else:latest
```

### Try a beta

Betas have new features that need more testing. The setup script and `latest` always give you the last full version, so you only get a beta if you choose it. The [version history](../CHANGELOG.md) says which one is newest.

1. **Make a backup** in Cachearr, under **Settings**, **App Backups**. You need it if you want to go back, because an older version can't open a newer database.
2. **Choose the version.** In Cachearr's folder, put this in `compose.override.yaml`. If the file already starts with `services:`, add only the two lines below that. If your container has another name in `compose.yaml`, use that instead of `cachearr`.

   ```yaml
   services:
     cachearr:
       image: ghcr.io/sglewis100/cachearr:1.0b1
   ```

3. **Get it and restart:**

   ```bash
   docker compose pull cachearr && docker compose up -d cachearr
   ```

For a new install, run the setup script first, then do steps 2 and 3.

A beta stays on that version until you change the number. When the full version is out, remove those lines and update as usual.

**To go back to the version before:**

1. Remove those lines, and run `docker compose down cachearr`.
2. Move everything inside `/srv/config/cachearr` somewhere safe, but keep the folder itself.
3. Run `docker compose up -d cachearr`, open Cachearr, and choose to restore on its welcome screen. You need the backup file and its password.

## Start over

This removes the containers in Cachearr's folder. Your debrid account isn't changed.

```bash
cd /srv/cachearr
```

```bash
docker compose down
```

Then delete `/srv/cachearr`, the folders of these containers in `/srv/config`, and what's in `/srv/library`. Leave `/srv/mounts` alone until `ls` shows it's empty: while a mount is still there, deleting from it deletes from your debrid account.
