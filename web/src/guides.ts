// How to set up each outside service. The wizard, the Services page and docs/services.md all show this text.
// Only `code`, **bold** and [links](https://…) are understood in it.
export type Guide = {
  name: string;
  links?: [string, string][];
  docker?: string; // goes under services: in compose.yaml
  volumes?: string; // for people who run it already
  before?: string[]; // needed before the container can start
  steps: string[];
  careful?: { text: string; settings: [string, string][] };
  note?: string;
  also?: string; // another guide that some people need with it
};

const who = `    environment: { PUID: "\${PUID:-1000}", PGID: "\${PGID:-1000}", TZ: "\${TZ:-Etc/UTC}" }`;
const fuse = `    devices: [/dev/fuse]
    cap_add: [SYS_ADMIN]
    security_opt: ["apparmor:unconfined"]`;
const shares = `      - type: bind
        source: \${MOUNTS}
        target: /mnt/mounts # not /mounts: Ubuntu only allows new mounts under /mnt
        bind: { propagation: rshared } # shares its mount with the others`;
export const seen = `      - \${LIBRARY}:/library:ro
      - \${MOUNTS}:/mounts:ro,rslave`;

const writes = seen.replace("/library:ro", "/library");

const simple = (name: string, image: string, port: number) => `  ${name}:
    container_name: ${name}
    image: ${image}
${who}
    volumes:
      - \${CONFIG:?}/${name}:/config
    ports:
      - "${port}:${port}"
    restart: unless-stopped`;
const viewer = (name: string, image: string, port: number, extra = "") => `  ${name}:
    container_name: ${name}
    image: ${image}
${who.replace(" }", extra + " }")}
    volumes:
      - \${CONFIG:?}/${name}:/config
${seen}
    ports:
      - "${port}:${port}"
    restart: unless-stopped`;

const libraries = "Add `/library/movies` as a movie library and `/library/shows` as a TV library. Don't add `/mounts`: it would show everything in your account.";
const why = "With another order than Cachearr's, some episodes get the wrong title or picture.";

export type EpisodeOrder = "TMDB" | "TheTVDB";
const orders: Record<string, Record<EpisodeOrder, string>> = {
  plex: {
    TMDB: "In the TV library's **Advanced** settings, set **Episode Ordering** to **The Movie Database (Aired)**, which is usual for new libraries.",
    TheTVDB: "In the TV library's **Advanced** settings, set **Episode Ordering** to **TheTVDB (Aired)**. Some versions of Plex call it **Alternate**.",
  },
  emby: {
    TMDB: "In the TV library's options, turn on **TheMovieDb** and move it to the top in every list of metadata downloaders and image fetchers: for series, seasons and episodes. Emby prefers TheTVDB unless you change this.",
    TheTVDB: "In the TV library's options, turn on **TheTVDB** and move it to the top in every list of metadata downloaders and image fetchers: for series, seasons and episodes. Emby does this unless you change it.",
  },
  jellyfin: {
    TMDB: "In the TV library's options, turn on **TheMovieDb** in every list of metadata downloaders and image fetchers: for series, seasons and episodes. If you use the TheTVDB plugin, keep TheMovieDb above it.",
    TheTVDB: "Install the **TheTVDB** plugin under Plugins in the dashboard, and restart Jellyfin. Then, in the TV library's options, turn on **TheTVDB** and move it to the top in every list of metadata downloaders and image fetchers: for series, seasons and episodes.",
  },
  silo: {
    TMDB: "In the TV library's settings, open **Metadata**. Under **Episode order** choose **TMDB**, and under **Provider Priority** move **tmdb** above **tvdb** for series, seasons and episodes.",
    TheTVDB: "In the TV library's settings, open **Metadata**. Under **Episode order** choose **TVDB**, and under **Provider Priority** move **tvdb** above **tmdb** for series, seasons and episodes.",
  },
};

// How to make a media server number episodes like Cachearr does.
export function orderSetting(type: string, to: EpisodeOrder) {
  return orders[type]?.[to] ?? `Set its TV library to ${to}'s episode order.`;
}
const orderStep = (type: string, to: EpisodeOrder) => `${orderSetting(type, to)} ${why}`;

// A guide's steps, for the order the library follows.
export const stepsFor = (type: string, to: EpisodeOrder = "TMDB") => guides[type]!.steps.map((s) => (s === orderStep(type, "TMDB") ? orderStep(type, to) : s));
const whole = "Your files aren't on your disk, so your debrid service has to send every file that gets read. Reading a whole library that way is terabytes, and it can get your account limited.";

export const guides: Record<string, Guide> = {
  torbox: {
    name: "TorBox", links: [["Sign up", "https://torbox.app"], ["Get your API key", "https://torbox.app/settings"]],
    steps: ["Create an account and choose a plan. Usenet needs the Pro plan; torrents work on any paid plan.", "Open your TorBox settings and copy the API key."],
  },
  realdebrid: {
    name: "Real-Debrid", links: [["Sign up", "https://real-debrid.com"], ["Get your API token", "https://real-debrid.com/apitoken"]],
    steps: ["Create an account and add premium time.", "Open the API token page and copy the private token."],
    note: "It's for personal use from one place at a time, and doesn't allow dedicated, VPS or cloud servers. It can't say what it has cached, so Cachearr tries the best few releases.",
  },
  alldebrid: {
    name: "AllDebrid", links: [["Sign up", "https://alldebrid.com/register"], ["Create an API key", "https://alldebrid.com/apikeys"]],
    steps: ["Create an account and add premium time.", "Open the API keys page, create a key named Cachearr and copy it."],
    note: "It's for personal use, and doesn't allow dedicated, VPS or cloud servers. It can't say what it has cached, so Cachearr tries the best few releases.",
  },
  usenet: {
    name: "Usenet via Decypharr", links: [["Decypharr's Usenet settings", "https://docs.decypharr.com/guides/quick-start/"]],
    steps: [
      "You need an account with a Usenet provider, and a Usenet indexer in Prowlarr or NZBHydra2.",
      "In Decypharr, open Settings, then **Usenet**, and enter your provider's server, port, username, password and number of connections. Leave a few connections free if you use the provider elsewhere too. Turn on **SSL** and use the provider's SSL port, usually 563. Without it, your password is sent unprotected.",
      "On the same page, set **NZB Import Availability Sample %** to 10. Decypharr then checks more of each post before accepting it, so fewer old or removed posts get through. The usual 1 misses many of them.",
      "Restart Decypharr, then add this service in Cachearr with Decypharr's address and API token.",
      "The mount folder is the one that contains `nzbs`, such as `/mounts/torbox` if it's the same Decypharr.",
    ],
    note: "This streams from your own Usenet provider. It has nothing to do with TorBox's Usenet, which is a setting of TorBox. Cachearr uses it only when nothing suitable is cached, unless you choose otherwise. It isn't used for backup copies.",
  },
  decypharr: {
    name: "Decypharr", links: [["Documentation", "https://sirrobot01.github.io/decypharr"]],
    docker: `  decypharr:
    container_name: decypharr
    image: cy01/blackhole:latest
${who}
    volumes:
      - \${CONFIG:?}/decypharr:/app
${shares}
    ports:
      - "8282:8282"
${fuse}
    restart: unless-stopped`,
    steps: [
      "Open Decypharr at port 8282. It has a short setup of its own. Under **Authentication**, choose a username and password.",
      "Under **Debrid Account**, choose your service and enter the same API key as in Cachearr. Skip Usenet, unless you have a Usenet provider of your own. You can add it later.",
      "For the **Download Folder**, enter `/app/downloads`. Cachearr doesn't use it, but Decypharr asks for one.",
      "Under **Mount System**, choose DFS. Set the mount path to `/mnt/mounts/torbox`, `/mnt/mounts/realdebrid` or `/mnt/mounts/alldebrid`, the cache directory to `/app/cache`, and the disk cache size to at least `10GB`, or `50GB` if you have room. With the usual `500MB`, files stop being readable when many are added or played at once.",
      "Finish its setup. Then open Settings, then Auth, and copy the API token.",
      "In Settings, turn off **Hearsay**, unless you want to share with other Decypharr users which releases your debrid service has. It's on by default, and saving Decypharr's settings later can turn it on again, so look at it after each change. If you have several Decypharrs, do this in each one.",
      "In Cachearr, the mount folder is the same one without `/mnt`, such as `/mounts/torbox`.",
    ],
    note: "One Decypharr can hold several debrid services. With one for each, a backup copy can be the very same release on another service. You can start with one and split later.",
  },
  rdtclient: {
    name: "rdt-client", links: [["Documentation", "https://github.com/rogerfar/rdt-client"], ["Zurg, for mounting Real-Debrid", "https://github.com/debridmediamanager/zurg-testing"]],
    docker: `  rdtclient:
    container_name: rdtclient
    image: rogerfar/rdtclient:latest
${who}
    volumes:
      - \${CONFIG:?}/rdtclient/db:/data/db
      - \${CONFIG:?}/rdtclient/downloads:/data/downloads
    ports:
      - "6500:6500"
    restart: unless-stopped`,
    steps: [
      "Open rdt-client at port 6500 and choose a username and password.",
      "Choose your debrid service and enter its API key.",
      "In its settings, turn off automatic import and automatic delete, so it leaves the rest of your account alone. For what happens when a torrent is finished, choose **No Action**, and for downloading, **Don't download any files to host**.",
      "It doesn't show files by itself. Mount the same account under `/mounts`, with rclone or Zurg, and enter that folder below. For TorBox, follow the TorBox WebDAV instructions.",
    ],
    note: "Decypharr does both jobs in one, and is far faster with TorBox. Choose rdt-client only if you already use it.",
  },
  torbox_mount: {
    name: "TorBox WebDAV", links: [["Get your API key", "https://torbox.app/settings"], ["rclone's documentation", "https://rclone.org/webdav/"]],
    before: [
      "Create the mount folder on your server, such as `/srv/mounts/torbox-webdav`, and `/srv/config/rclone`.",
      "Run `docker compose run --rm torbox-webdav config`. Add a new remote named `torbox`, of the type `webdav`, with the address `https://webdav.torbox.app` and the vendor `other`. The username is `torbox` and the password is your API key.",
    ],
    docker: `  torbox-webdav:
    container_name: torbox-webdav
    image: rclone/rclone:latest
    command: >
      mount torbox: /mnt/mounts/torbox-webdav --read-only --allow-other
      --uid \${PUID:-1000} --gid \${PGID:-1000} --umask 022
      --dir-cache-time 5m --vfs-read-chunk-size 16M
    volumes:
      - \${CONFIG:?}/rclone:/config/rclone
${shares}
${fuse}
    restart: unless-stopped`,
    steps: ["Start it, and check that the folder on your server lists what's in your TorBox account.", "Enter `/mounts/torbox-webdav` as the mount folder below."],
    note: "TorBox takes several minutes to show new releases this way, and files read several times slower than through Decypharr. Use it for Usenet, or if you can't run Decypharr. Keep it read-only: deleting one file there deletes the whole release from TorBox.",
  },
  prowlarr: {
    name: "Prowlarr", links: [["Documentation", "https://wiki.servarr.com/prowlarr"]],
    docker: simple("prowlarr", "lscr.io/linuxserver/prowlarr:latest", 9696),
    steps: ["Open Prowlarr at port 9696 and choose a sign-in.", "Open Indexers, choose **Add Indexer**, and add the ones you use.", "Open Settings, then General, and copy the API key."],
    note: "The best choice for most people. It covers torrent and Usenet indexers.", also: "byparr",
  },
  jackett: {
    name: "Jackett", links: [["Documentation", "https://github.com/Jackett/Jackett"]],
    docker: simple("jackett", "lscr.io/linuxserver/jackett:latest", 9117),
    steps: ["Open Jackett at port 9117.", "Choose **Add indexer** and add the ones you use.", "Copy the API key at the top right."],
    note: "Torrents only. If the same indexers are already in Prowlarr, adding them here only makes more requests.", also: "byparr",
  },
  nzbhydra2: {
    name: "NZBHydra2", links: [["Documentation", "https://github.com/theotherp/nzbhydra2"]],
    docker: simple("nzbhydra2", "lscr.io/linuxserver/nzbhydra2:latest", 5076),
    steps: ["Open NZBHydra2 at port 5076.", "Open Config, then Indexers, and add the ones you use.", "Open Config, then Main, and copy the API key."],
    note: "Mostly for Usenet, which needs TorBox Pro and the TorBox WebDAV mount.",
  },
  ratssearch: {
    name: "Rats Search", links: [["Documentation", "https://github.com/librats/rats-search"]],
    docker: `  rats-search: # has no sign-in, so its port isn't published
    container_name: rats-search
    build: https://github.com/librats/rats-search.git
    volumes:
      - \${CONFIG:?}/rats-search:/data
    restart: unless-stopped`,
    steps: ["Start it once, so that it creates `/srv/config/rats-search/rats.json`, then stop it.", 'In that file, set `"restApi": true`. To keep its collection to yourself, also set `"databaseSharing": false`.', "Start it again. It needs hours or days to collect enough torrents to be useful."],
    note: "It joins the BitTorrent network itself, so others there see your address. Think about running it behind a VPN. It works best beside another indexer.",
  },
  byparr: {
    name: "Byparr", links: [["Documentation", "https://github.com/ThePhaseless/Byparr"]],
    docker: `  byparr: # has no sign-in, so its port isn't published
    container_name: byparr
    image: ghcr.io/thephaseless/byparr:latest
    environment: { TZ: "\${TZ:-Etc/UTC}" }
    shm_size: 1gb
    tmpfs:
      - /tmp:exec,mode=1777,size=1G # saves wear on the disk
    restart: unless-stopped`,
    steps: [
      "In Prowlarr, open Settings, then Indexers. Under **Indexer Proxies**, add FlareSolverr: Byparr answers in its place. Enter `http://byparr:8191` as the host, and a tag such as `byparr`.",
      "Give the same tag to each indexer that needs it. The others don't use Byparr.",
      "In Jackett, enter that address as the **FlareSolverr API URL** in its settings instead.",
    ],
    note: "Some indexers are behind Cloudflare, which Prowlarr and Jackett can't get past alone. Byparr opens those pages in a real browser. It doesn't always succeed, and can use about 1 GB of memory.",
  },
  tmdb: {
    name: "TMDB", links: [["Sign up", "https://www.themoviedb.org/signup"], ["Get your API key", "https://www.themoviedb.org/settings/api"]],
    steps: ["Create a free account and confirm your email address.", "Open the API page in your account settings and request a key for personal use.", "Copy the API key. The longer read access token works too."],
  },
  tvdb: {
    name: "TheTVDB", links: [["Get a key", "https://www.thetvdb.com/dashboard/account/apikey"], ["How its keys work", "https://www.thetvdb.com/api-information"]],
    note: "Optional. Releases often follow TheTVDB's numbers, which split or join some episodes differently than TMDB. With its list, Cachearr can tell which episode such a file really is. You can also number your whole library like TheTVDB. Without a key it uses TVmaze's list, which needs none but covers less. TheTVDB is sent only a show's number.",
    steps: ["Create an account and sign in.", "Open **API Keys** in your dashboard and create a v4 key for yourself. Say that it's for personal use with Cachearr.", "Copy the key and enter it here.", "If you chose end-user subscriptions as the way it's paid for, enter the PIN from your TheTVDB subscription too. Otherwise leave the PIN empty."],
  },
  omdb: {
    name: "OMDb", links: [["Get a key", "https://www.omdbapi.com/apikey.aspx"]],
    steps: ["Choose the **free** account, and enter your email address and what the key is for.", "Open the email from OMDb and follow its link to turn the key on.", "Copy the key from that email."],
    note: "Optional. Shows the scores of IMDb and of Rotten Tomatoes' critics on the pages of your movies and shows. A free key is for personal use and allows 1,000 lookups a day; Cachearr makes one when a page is opened, and keeps the answer for two weeks.",
  },
  mdblist: {
    name: "MDBList", links: [["Get a key", "https://mdblist.com/preferences/"]],
    steps: ["Sign in at MDBList, or create a free account.", "Open **Preferences**, find **API Access** and create a key.", "Copy the key and enter it here."],
    note: "Optional. Fills the [Lists](guide.md#lists) page with charts of what others watch, and adds more collections. One key serves everybody. Cachearr keeps a copy of each list and reads it a few times a day at most, so a free account is enough. People who also want their own lists there connect their own account under Tracking in My Profile.",
  },
  plex: {
    name: "Plex", links: [["Get a claim code", "https://www.plex.tv/claim"], ["How to find your token", "https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/"]],
    docker: viewer("plex", "lscr.io/linuxserver/plex:latest", 32400, `, VERSION: docker, PLEX_CLAIM: "\${PLEX_CLAIM:-}"`), volumes: seen,
    before: ["Get a claim code and add it to `.env` as `PLEX_CLAIM=`. It works for 4 minutes, and only the first start needs it."],
    steps: ["Open Plex at port 32400, at `/web`, and sign in.", "Turn off the settings below **before** you add a library.", libraries, orderStep("plex", "TMDB"), "Find your token, and enter it here."],
    careful: { text: whole, settings: [
      ["Settings, then Library", "Set these to **Never**: Generate video preview thumbnails, Generate intro video markers, Generate credits video markers, Generate ad video markers, Generate voice activity data, Generate chapter thumbnails"],
      ["Settings, then Scheduled Tasks", "Turn off **Perform extensive media analysis during maintenance**"],
      ["Settings, then Library", "Turn off **Empty trash automatically after every scan**. With it on, Plex can drop titles while a mount is briefly down, and later add them again without your collections and posters"],
    ] },
  },
  emby: {
    name: "Emby", links: [["Documentation", "https://emby.media/support/articles/Home.html"]],
    docker: viewer("emby", "lscr.io/linuxserver/emby:latest", 8096), volumes: seen,
    steps: ["Open Emby at port 8096 and follow its setup.", libraries + " Choose the settings below while you add each one.", orderStep("emby", "TMDB"), "In its settings, open API Keys under Advanced and create one for Cachearr."],
    careful: { text: whole, settings: [["In each library's options", "Set these to **Never**: Generate video preview thumbnails, Generate intro video markers, Generate credits video markers (from Emby 4.11)"], ["In each library's image fetchers", "Turn off **Image Capture**, which makes pictures by reading your videos"]] },
  },
  jellyfin: {
    name: "Jellyfin", links: [["Documentation", "https://jellyfin.org/docs/"]],
    docker: viewer("jellyfin", "lscr.io/linuxserver/jellyfin:latest", 8096), volumes: seen,
    steps: ["Open Jellyfin at port 8096 and follow its setup.", libraries + " Choose the settings below while you add each one.", orderStep("jellyfin", "TMDB"), "In its dashboard, open API Keys and create one for Cachearr."],
    careful: { text: whole, settings: [
      ["In each library's options", "Turn off **Enable trickplay image extraction** and **Enable chapter image extraction**"],
      ["In each library's image fetchers", "Turn off **Screen Grabber** and **Embedded Image Extractor**, which make pictures by reading your videos"],
      ["Plugins", "Leave out plugins that look for intros or credits, such as Intro Skipper"],
    ] },
  },
  silo: {
    name: "Silo", links: [["Documentation", "https://github.com/Silo-Server/silo-server"]],
    docker: `  silo:
    container_name: silo
    image: ghcr.io/silo-server/silo-server:latest
    stop_grace_period: 2m
    environment:
      PUID: "\${PUID:-1000}"
      PGID: "\${PGID:-1000}"
      TZ: "\${TZ:-Etc/UTC}"
      SECRET_KEY: "\${SILO_SECRET_KEY:?Set SILO_SECRET_KEY in .env}"
      ENABLE_REDIS: "true"
    volumes:
      - \${CONFIG:?}/silo/config:/config
      - \${CONFIG:?}/silo/transcode:/tmp/silo-transcode
      - \${CONFIG:?}/silo/downloads:/tmp/silo-download-artifacts
${seen}
    ports:
      - "8090:8080"
    restart: unless-stopped`, volumes: seen,
    before: ["Run `openssl rand -base64 48` and add the result to `.env` as `SILO_SECRET_KEY=`. Keep a copy somewhere safe: without it, what Silo has encrypted can't be recovered."],
    steps: ["Open Silo at port 8090 and follow its setup.", libraries + " Choose the settings below while you add each one.", orderStep("silo", "TMDB"), "Sign in as an admin, open API Keys in your settings and create one for Cachearr."],
    careful: { text: whole, settings: [["In each library's advanced settings", "Turn off **Detect intro and credits markers**, which is on for new libraries, **Generate missing previews with FFmpeg** and **Generate chapter thumbnails**"]] },
  },
  bazarr: {
    name: "Bazarr", links: [["Documentation", "https://wiki.bazarr.media"]],
    docker: `  bazarr:
    container_name: bazarr
    image: lscr.io/linuxserver/bazarr:latest
${who}
    volumes:
      - \${CONFIG:?}/bazarr:/config
${writes}
    ports:
      - "6767:6767"
    restart: unless-stopped`, volumes: writes,
    steps: ["Open Bazarr at port 6767 and choose your languages and subtitle providers.", "In Cachearr, open Subtitles under Services. It shows what to enter in Bazarr."],
    note: "Optional. It finds subtitles and saves them beside each video, so it needs to write to the library.",
  },
  ntfy: {
    name: "ntfy", links: [["Documentation", "https://docs.ntfy.sh"]],
    docker: `  ntfy:
    container_name: ntfy
    image: binwiederhier/ntfy:latest
    command: serve
    user: "\${PUID:-1000}:\${PGID:-1000}"
    environment: { TZ: "\${TZ:-Etc/UTC}", NTFY_LISTEN_HTTP: ":8080", NTFY_CACHE_FILE: /data/cache.db }
    volumes:
      - \${CONFIG:?}/ntfy:/data
    ports:
      - "2586:8080"
    restart: unless-stopped`,
    steps: ["Install the ntfy app on your phone and subscribe to a topic. Use this server's address, or ntfy.sh if you don't run your own.", "If you run your own, an admin adds its address in Settings, under Services and Notifications.", "In My Profile, open Notifications, add ntfy and enter the same topic."],
    note: "Sends notifications to your phone. You can use the free ntfy.sh instead of running your own.",
  },
  apprise: {
    name: "Apprise", links: [["Documentation", "https://github.com/caronc/apprise-api"]],
    docker: `  apprise:
    container_name: apprise
    image: caronc/apprise:latest
    environment: { PUID: "\${PUID:-1000}", PGID: "\${PGID:-1000}", TZ: "\${TZ:-Etc/UTC}", APPRISE_STATEFUL_MODE: simple }
    volumes:
      - \${CONFIG:?}/apprise:/config
    ports:
      - "8000:8000"
    restart: unless-stopped`,
    steps: ["Open Apprise at port 8000 and create a configuration with the services you want.", "In My Profile, open Notifications, add Apprise and enter the name of that configuration as its key."],
    note: "Passes notifications on to over a hundred other services.",
  },
};

const groups: [string, string[]][] = [["Debrid Services", ["torbox", "realdebrid", "alldebrid", "usenet"]], ["Mounts", ["decypharr", "rdtclient", "torbox_mount"]], ["Indexers", ["prowlarr", "jackett", "nzbhydra2", "ratssearch", "byparr"]], ["Metadata", ["tmdb", "tvdb", "mdblist", "omdb"]], ["Media Servers", ["plex", "emby", "jellyfin", "silo"]], ["Subtitles and Notifications", ["bazarr", "ntfy", "apprise"]]];

// The same instructions as a page for the repository.
export function page() {
  const out = ["# Set up each service", "", "The setup wizard shows the same instructions. The Docker examples go under `services:` in the `compose.yaml` from [Install Cachearr](install.md) and use its `.env`. In a Compose file of your own, replace `${CONFIG:?}`, `${LIBRARY}` and `${MOUNTS}` with your folders. Create a container's folder in `/srv/config` before its first start, or Docker creates it as root.", "", "<!-- Made from web/src/guides.ts. Change it there, then run: UPDATE=1 npm test -->"];
  for (const [title, types] of groups) {
    out.push("", `## ${title}`);
    for (const [t, g] of types.map((t) => [t, guides[t]!] as const)) {
      out.push("", `### ${g.name}`);
      if (g.note) out.push("", g.note);
      if (g.links) out.push("", g.links.map(([n, u]) => `[${n}](${u})`).join(" · "));
      if (g.docker) out.push("", "```yaml", g.docker, "```");
      if (g.volumes) out.push("", "Already running it? Add these to its `volumes`:", "", "```yaml", g.volumes, "```");
      if (g.before) out.push("", "Before the first start:", "", ...g.before.map((s, n) => `${n + 1}. ${s}`), "", "Then:");
      out.push("", ...g.steps.map((s, n) => `${n + 1}. ${s}`));
      if (orders[t]) out.push("", `If Cachearr follows TheTVDB's episode order instead: ${orders[t].TheTVDB}`);
      if (g.careful) out.push("", "> [!WARNING]", `> **Turn these off first.** ${g.careful.text}`, ">", ...g.careful.settings.map(([w, s]) => `> - **${w}:** ${s}.`));
    }
  }
  return out.join("\n") + "\n";
}

// The Docker examples as a part of setup.sh, so that the script writes exactly what's shown here.
export const script = () => ["snippet() {", '  case "$1" in', ...Object.entries(guides).flatMap(([type, g]) => (g.docker ? [`  ${type}) cat <<'YAML'`, g.docker, "YAML", "    ;;"] : [])), "  esac", "}"].join("\n");

// Splits a line into plain text, code, bold and links.
export function parts(text: string): { kind: "text" | "code" | "bold" | "link"; text: string; to?: string }[] {
  return text.split(/(`[^`]+`|\*\*[^*]+\*\*|\[[^\]]+\]\(https:[^)]+\))/).filter(Boolean).map((x) => {
    const link = /^\[([^\]]+)\]\((https:[^)]+)\)$/.exec(x);
    return link ? { kind: "link", text: link[1]!, to: link[2] } : x.length > 2 && x.startsWith("`") ? { kind: "code", text: x.slice(1, -1) } : x.length > 4 && x.startsWith("**") ? { kind: "bold", text: x.slice(2, -2) } : { kind: "text", text: x };
  });
}
