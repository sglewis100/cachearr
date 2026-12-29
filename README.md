# Cachearr

Finds, links and looks after movies and TV that are already cached on your debrid services.

**Status: early development.** Today it handles movies and TV shows that are cached on TorBox, Real-Debrid or AllDebrid: it searches your indexers, scores the results, links the best one through your mount and tells your media server. It checks files regularly, replaces broken ones and keeps backup copies. People can request titles, and you can be notified by email, chat or push. It never starts a download on purpose: only releases that are already cached are used.

Real-Debrid and AllDebrid can't say what they have cached, so Cachearr tries the best few releases there and leaves the rest for later searches. A mount does the adding (see [Services](#services)). With Decypharr, each debrid service must also be set up there, and its name entered in Cachearr's Decypharr settings. Both are for personal use and don't allow dedicated, VPS or cloud servers.

## Run it

**[Install Cachearr](docs/install.md)** goes from nothing to a movie playing: Cachearr, Decypharr, Prowlarr and your media server, with every folder and setting.

| Guide or file | For |
|---|---|
| [setup.sh](setup.sh) | Asks which services you use and writes the compose file |
| [docs/install.md](docs/install.md) | Every step, starting from nothing |
| [docs/services.md](docs/services.md) | How to set up each service, and what to turn off in media servers |
| [docs/reverse-proxy.md](docs/reverse-proxy.md) | nginx, SWAG, Nginx Proxy Manager, Traefik and Caddy |
| [compose.stack.example.yaml](compose.stack.example.yaml) | Cachearr with Prowlarr and Decypharr |
| [compose.example.yaml](compose.example.yaml) | Cachearr alone, if you already run the others |

Every container uses the same paths, whatever the folders are called on your server. Links won't play if they differ, because each link stores the full path of its file.

| Inside the containers | What it holds |
|---|---|
| `/library/movies` | Cachearr's movie links, which your media server reads |
| `/library/shows` | The same for TV shows |
| `/mounts/torbox` | Decypharr's TorBox mount. Others go beside it, such as `/mounts/alldebrid` |
| `/backup` | Backups of Cachearr itself |

| Setting | Default | |
|---|---|---|
| `CACHEARR_ADDR` | `:8484` | Address and port to listen on |
| `CACHEARR_DATA` | `/data` | Folder for the database and key |

Each user can turn on two-step sign-in under **My Profile**. If the only admin loses both their app and their recovery keys, turn it off from the server:

```bash
docker compose exec cachearr cachearr reset-two-factor <username>
```

To reach Cachearr from outside, put it behind a [reverse proxy](docs/reverse-proxy.md).

## Services

| Kind | Choices |
|---|---|
| Debrid | TorBox, Real-Debrid, AllDebrid |
| Indexers | Prowlarr, Jackett, NZBHydra2, Rats Search |
| Mount | Decypharr, rdt-client, TorBox WebDAV |
| Media server | Silo, Plex, Emby, Jellyfin |
| Subtitles | Bazarr |
| Notifications | Email, ntfy, webhooks, and Apprise for more than a hundred others such as Discord, Slack and Telegram |

- **Indexers:** one is enough. If you add several, Cachearr searches them all at the same time and lists each torrent once. One that's down doesn't stop the rest. If Prowlarr already has your indexers, adding Jackett or NZBHydra2 with the same ones only makes more requests.
- **[Rats Search](https://github.com/librats/rats-search)** collects torrents by joining the BitTorrent network itself, so others there see the address it runs from. Think about running it behind a VPN. It has no sign-in, and anyone who can reach its port can change or delete what it holds, so don't publish the port. It also shares its collection with others unless you turn off `databaseSharing`.
- **Mounts** must be visible to Cachearr and your media server at the same path. Keep them all under `/mounts`, each in a folder of its own, and one volume covers them.
- **Limits:** each debrid service can have a number of GB that Cachearr may add in 30 days (no limit unless you set one). TorBox also has a largest download, 200 GB unless you change it. A release over one service's limit can still come from another.
- **Usenet** is off until you turn it on in the TorBox settings. It needs TorBox Pro, the TorBox WebDAV mount and a Usenet indexer in Prowlarr or NZBHydra2. Only releases TorBox already has are used.
- **Your own Usenet provider** can be used too, through Decypharr, which streams releases instead of downloading them. Enter the provider in Decypharr, then add "Usenet via Decypharr" under Services. Cachearr uses it only when nothing suitable is cached, or by score alone if you choose that.
- **Plex** should have "Empty trash automatically after every scan" turned off, or Plex can drop titles while a mount is briefly down and add them again later as new, without your collections and custom posters. With it off, titles you remove keep a trash can in Plex until you choose Empty Trash for that library.
- **Bazarr** reads a library only from Radarr and Sonarr, so Cachearr answers in their place, read-only, at `/radarr` and `/sonarr`. Add Bazarr in Services, and the Subtitles page shows what to enter. Bazarr needs to see the library folders at the same paths and be able to write there. It follows one Radarr and one Sonarr, so if yours follows real ones, run a second Bazarr. When a video is replaced by another release or removed, its subtitles go too, so that Bazarr finds matching ones. Turn that off in the Bazarr settings if you add your own.

So far, only Silo, Decypharr, Bazarr and the indexers have been used fully with real servers. Plex, Emby and Jellyfin have picked up new titles and removals for real, and Cachearr has noticed what's playing on all four media servers. Emby shows new titles after about 90 seconds, which is its own default delay. Email and ntfy notifications work for real. TorBox WebDAV works for real with cached torrents, but slowly: new releases take several minutes to show up, and files read several times slower than through Decypharr, so use Decypharr if you can. rdt-client works for real with TorBox, with the same delay, since it needs that mount too. So do webhooks and Apprise. Usenet, through TorBox or your own provider, is tested against stand-ins only.

## Requests

People with the Limited role can search for titles and request them. Admins and people with the Full role approve or decline requests, with a reason if they like. Under Settings you can limit how many each person makes in a week, or approve everything automatically, and under Users you can choose differently for one person. "Approve all" on the Requests page answers everything that's waiting, or one person's requests.

## Moving from Sonarr and Radarr

Connect them under Services in Settings, then choose titles under Import. You can filter the list, import a few titles or all of them, and copy which episodes Sonarr monitors. Cachearr only reads from Sonarr and Radarr. It finds its own release for each title, one title at a time and up to 30 an hour unless you change that, and prefers a release that's already in your account when it scores about as well as the best one. Cachearr uses its own library folders, so nothing you have now is moved. Once a title is imported, stop Sonarr or Radarr from managing it: they may delete a release that Cachearr also uses.

## Names and folders

Under Naming in Settings you choose how folders and files are called, for movies and for shows. The usual names work in Plex, Emby, Jellyfin and Silo. You can pick another profile, build your own with a live preview, or copy the names your Sonarr and Radarr use. New files get the chosen names. For files you already have, Cachearr shows every old and new name and renames them only when you confirm. Only links are renamed, never what's in your debrid account.

**Check folder**, on the page of a movie or show, compares its folder with what Cachearr has on record. It can add files that something else put there, and put back or let go of ones that were removed. It changes nothing until you confirm, and it never deletes a file that isn't a link.

## Notifications

Services and Users are tabs in Settings. Add a notification service under Services, then choose which events it sends, quiet hours or one message a day. Cachearr waits two minutes before sending, so things that happen close together arrive as one message; the Notifications page shows what is still waiting, and when it goes out. Each one says who did it or asked for it. People can also be told about sign-ins, account changes, added and removed titles, and changed settings; those start turned off, except removed titles. Each person can also get news about their own requests: by email, if an email service is connected, or through ntfy, which they add in My Profile. That only reaches ntfy.sh or an ntfy server an admin connected, so nobody can use it to reach other machines on your network. Times follow the container's `TZ`. For links in messages, enter Cachearr's address under Services, then Notifications.

The Notifications page keeps news for 90 days. Each person chooses what they see there in My Profile, separately from what's sent to them. Admins set what everyone sees until they choose, also under Services, then Notifications.

## Backups of Cachearr

Cachearr can back up its own data: the library list, users, settings, history and saved keys. The videos and links aren't included.

1. Under Services, then Backup Storage, add a folder or S3 storage (Amazon S3, or anything that speaks the same language). You can add several, such as a local folder and S3. The example Docker files give Cachearr `/backup` for this. For another folder, add a volume that its container can write to. Keep it on another disk or machine than Cachearr's own data.
2. Under App Backups in Settings, choose a backup password. Then give each place its own schedule and number of backups to keep, such as daily keeping 7 in a local folder and weekly keeping 12 on S3. For two schedules in the same storage, add it twice with different folders.

Backups are encrypted with AES-256-GCM, with a key made from the backup password by Argon2id. **Don't lose that password.** Without it nobody can open the backups. Keep a copy outside Cachearr. If you change it, older backups still need the old one.

Restore from the App Backups page, or on a new install from its welcome screen, with a backup file and the password. A backup can be restored by the same version of Cachearr or a newer one. What it replaces stays in the data folder as `cachearr.db.before-restore.bak` and `secret.key.before-restore.bak`; those hold your data unencrypted or the key to it, so delete them when you don't need them.

## Backup Copies

With two or more debrid services, Cachearr can keep a second copy of each movie and episode on the others. The media server sees only the linked file. When that breaks, a backup takes over without a search. Choose how many under File Health.

A mount can hold each release only once. If your services share one, a backup is a different release, so its quality or subtitles can differ. With one mount for each service, a backup can be the same release. Backups count toward your accounts' limits, and Cachearr doesn't delete anything from them.

### One Decypharr or several

| | One for all services | One for each service |
|---|---|---|
| Containers | One | One per service |
| A backup is | Always a different release | The same release where it's cached, otherwise a different one |
| When a file breaks | Quality or subtitles can change | The same release plays on from another service |
| When a Decypharr stops | Nothing plays | Files on the other services still play |

You can start with one and split later. [compose.decypharr.example.yaml](compose.decypharr.example.yaml) runs one more for Real-Debrid and one for AllDebrid:

1. Start it, and add one debrid service in each new Decypharr. Leave its repair and Hearsay off.
2. In Cachearr, open Services, then Mounts, and choose **Give it its own** beside the service.
3. Wait until everything has moved. Cachearr finds the same files in the new mount and changes their paths. Nothing is added or downloaded again.
4. Remove the service from the first Decypharr. Until then both of them ask your debrid account for its list, which uses more of its request limit.

Afterwards Cachearr tries, once for each title, to get the linked release itself as the backup. To go back to one Decypharr, add the service there first, then remove the extra one from Cachearr.

## Upgrades

Cachearr comes with four quality profiles: 4K - Best, 4K - Moderate, 1080p - Balanced and Low Bandwidth - Smallest Files. Each has a largest file size and a highest and lowest resolution, which are never crossed. You can change them, or add your own.

Each quality profile says how many points are good enough (80 to start with). Until a file scores that much, Cachearr looks for a better release now and then, and uses one if it's cached and at least 10 points better. Backups are upgraded the same way. The old copy stays until the new one has been read.

- A file that's playing isn't swapped unless you choose a release by hand and tell Cachearr to replace it anyway, so upgrades of linked files need a media server that can say what's playing. Silo, Plex, Emby and Jellyfin all can, with an administrator's key.
- A file you chose by hand stays.
- A release you report as wrong is never used for that movie or episode again, unless you allow it under File Health.
- Under File Health, you can turn upgrades off, or stop them some days after a title's release.

## Graphics cards

Previews convert short clips so a browser can play them. Cachearr uses a graphics card if it can, and the processor if not, so this part is optional.

| Card | What to add |
|---|---|
| Intel or AMD | `compose.gpu.example.yaml`, with `RENDER_GID` set in `.env` |
| NVIDIA | `compose.nvidia.example.yaml`, after installing NVIDIA's Container Toolkit |

Intel is tested. AMD and NVIDIA aren't yet: if yours doesn't work, previews still do, and the preview window says what converted the clip.

## Privacy

Cachearr collects no usage data. It contacts only the services you connect.

This product uses the TMDB API but is not endorsed or certified by TMDB. Exact air times come from [TVmaze](https://www.tvmaze.com) (CC BY-SA). It needs no key, and Cachearr sends it only a show's public ID number.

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
