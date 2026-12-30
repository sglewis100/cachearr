#!/usr/bin/env bash
# Asks which services you use, then writes a compose.yaml and .env for Cachearr and the ones you want installed.
# For services you already run, it looks at their containers and says what to change. It never changes them itself.
#
#   bash setup.sh
set -euo pipefail

b=$'\033[1m' y=$'\033[33m' g=$'\033[32m' n=$'\033[0m'
[ -t 1 ] && [ -z "${NO_COLOR:-}" ] || b='' y='' g='' n=''
say() { printf '%s\n' "$*"; }
title() { printf '\n%s%s%s\n' "$b" "$*" "$n"; }
die() { printf '\n%s\n' "$*" >&2; exit 1; }
answer=''
# ask "Question" "default"
ask() {
  printf '%s%s: ' "$1" "${2:+ [$2]}"
  IFS= read -r answer || die "Stopped. Nothing was written."
  answer=${answer:-${2:-}}
}
yes_no() { # yes_no "Question" y|n
  while :; do
    ask "$1 (y/n)" "$2"
    case $answer in [Yy]*) return 0 ;; [Nn]*) return 1 ;; esac
    say "Answer y or n."
  done
}

# type | name | service | port inside the container | port on the server | image | what it's for
services='decypharr|Decypharr|decypharr|8282|8282|blackhole,decypharr|Shows your debrid files as a folder. The best choice for most people.
rdtclient|rdt-client|rdtclient|6500|6500|rdtclient|An older way to use a debrid service. It needs a separate mount.
torbox_mount|TorBox WebDAV|torbox-webdav|0|0|rclone|Mounts TorBox with rclone. Slower than Decypharr, but it also shows Usenet.
prowlarr|Prowlarr|prowlarr|9696|9696|prowlarr|Searches your indexers. The best choice for most people.
jackett|Jackett|jackett|9117|9117|jackett|Searches torrent indexers.
byparr|Byparr|byparr|8191|0|byparr|Helps Prowlarr and Jackett with indexers that are behind Cloudflare.
nzbhydra2|NZBHydra2|nzbhydra2|5076|5076|nzbhydra2|Searches Usenet indexers.
ratssearch|Rats Search|rats-search|8095|0|rats-search,ratssearch|Finds torrents by joining the BitTorrent network itself.
plex|Plex|plex|32400|32400|plex,pms-docker|Media server.
jellyfin|Jellyfin|jellyfin|8096|8096|jellyfin|Media server.
emby|Emby|emby|8096|8096|emby,embyserver|Media server.
silo|Silo|silo|8080|8090|silo,silo-server|Media server.
bazarr|Bazarr|bazarr|6767|6767|bazarr|Finds subtitles.
ntfy|ntfy|ntfy|8080|2586|ntfy|Sends notifications to your phone.
apprise|Apprise|apprise|8000|8000|apprise,apprise-api|Passes notifications on to many other services.'
field() { printf '%s\n' "$services" | awk -F'|' -v t="$1" -v f="$2" '$1==t {print $f}'; }

# <examples>
snippet() {
  case "$1" in
  decypharr) cat <<'YAML'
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
YAML
    ;;
  rdtclient) cat <<'YAML'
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
YAML
    ;;
  torbox_mount) cat <<'YAML'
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
YAML
    ;;
  prowlarr) cat <<'YAML'
  prowlarr:
    container_name: prowlarr
    image: lscr.io/linuxserver/prowlarr:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/prowlarr:/config
    ports:
      - "9696:9696"
    restart: unless-stopped
YAML
    ;;
  jackett) cat <<'YAML'
  jackett:
    container_name: jackett
    image: lscr.io/linuxserver/jackett:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/jackett:/config
    ports:
      - "9117:9117"
    restart: unless-stopped
YAML
    ;;
  nzbhydra2) cat <<'YAML'
  nzbhydra2:
    container_name: nzbhydra2
    image: lscr.io/linuxserver/nzbhydra2:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}" }
    volumes:
      - ${CONFIG:?}/nzbhydra2:/config
    ports:
      - "5076:5076"
    restart: unless-stopped
YAML
    ;;
  ratssearch) cat <<'YAML'
  rats-search: # has no sign-in, so its port isn't published
    container_name: rats-search
    build: https://github.com/librats/rats-search.git
    volumes:
      - ${CONFIG:?}/rats-search:/data
    restart: unless-stopped
YAML
    ;;
  byparr) cat <<'YAML'
  byparr: # has no sign-in, so its port isn't published
    container_name: byparr
    image: ghcr.io/thephaseless/byparr:latest
    environment: { TZ: "${TZ:-Etc/UTC}" }
    shm_size: 1gb
    tmpfs:
      - /tmp:exec,mode=1777,size=1G # saves wear on the disk
    restart: unless-stopped
YAML
    ;;
  plex) cat <<'YAML'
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
YAML
    ;;
  emby) cat <<'YAML'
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
YAML
    ;;
  jellyfin) cat <<'YAML'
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
YAML
    ;;
  silo) cat <<'YAML'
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
YAML
    ;;
  bazarr) cat <<'YAML'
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
YAML
    ;;
  ntfy) cat <<'YAML'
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
YAML
    ;;
  apprise) cat <<'YAML'
  apprise:
    container_name: apprise
    image: caronc/apprise:latest
    environment: { PUID: "${PUID:-1000}", PGID: "${PGID:-1000}", TZ: "${TZ:-Etc/UTC}", APPRISE_STATEFUL_MODE: simple }
    volumes:
      - ${CONFIG:?}/apprise:/config
    ports:
      - "8000:8000"
    restart: unless-stopped
YAML
    ;;
  esac
}
# </examples>

# --- What's on this server ---

command -v docker >/dev/null || die "Docker isn't installed. See https://docs.docker.com/engine/install/"
docker compose version >/dev/null 2>&1 || die "Docker Compose is missing. See https://docs.docker.com/compose/install/linux/"
docker ps >/dev/null 2>&1 || die "Can't talk to Docker. Run this as a user who can, or with sudo."

uid=${SUDO_UID:-$(id -u)} gid=${SUDO_GID:-$(id -g)} home=$HOME
if [ -n "${SUDO_USER:-}" ]; then home=$(getent passwd "$SUDO_USER" | cut -d: -f6); fi
if [ "$uid" = 0 ]; then uid=1000 gid=1000; fi

inspect() { docker inspect "$1" --format "$2" 2>/dev/null; }
# name | image | compose service | compose project | compose folder
containers=$(docker ps -a --format '{{.Names}}|{{.Image}}|{{.Label "com.docker.compose.service"}}|{{.Label "com.docker.compose.project"}}|{{.Label "com.docker.compose.project.working_dir"}}')

known() { grep -qxF -- "$2" <<<"$(cut -d'|' -f"$1" <<<"$containers")"; } # known column value

# Containers whose image, or own name, is one of the given names. With "mine", those from the compose file being replaced; without, all others.
matching() {
  printf '%s\n' "$containers" | awk -F'|' -v want="$1" -v mine="${2:-}" -v dir="$dir" '
    BEGIN { k = split(want, w, ",") }
    { i = $2; sub(/@.*/, "", i); sub(/.*\//, "", i); sub(/:.*/, "", i)
      for (j = 1; j <= k; j++) if ($1 != "" && ($5 == dir) == (mine != "") && (i == w[j] || $1 == w[j])) { print $1; next } }'
}

# The address other devices at home use for this server.
host=$( (ip -4 route get 1.1.1.1 2>/dev/null || true) | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -1)
host=${host:-your-server}

title "Set up Cachearr"
say "This asks which services you use, then writes the file that tells Docker what to run."
say "Not sure about a question? Press Enter: that picks the answer in [brackets], which suits most people."
say "Nothing is written until you say yes at the end, and you can run this again to change your answers."
say "Containers you already have are only looked at. Nothing about them is changed."

title "Where should the compose file go?"
say "The folder also gets .env and next-steps.txt."
dir=/srv/cachearr k=2
while [ -e "$dir/compose.yaml" ] || [ -e "$dir/compose.yml" ] || [ -e "$dir/docker-compose.yml" ] || known 4 "$(basename "$dir")"; do dir=/srv/cachearr-$k; k=$((k + 1)); done
plain='^/[A-Za-z0-9._/-]*[A-Za-z0-9_-]$' # nothing that means something else in .env or compose.yaml
free=$dir suggested=$dir
# A file this script made is most likely the one to change.
if grep -qs "^# Made by Cachearr's setup.sh" /srv/cachearr/compose.yaml; then suggested=/srv/cachearr; fi
while :; do
  ask "Folder" "$suggested"
  dir=${answer%/}
  case $dir in "~"/*) dir=$home/${dir#"~/"} ;; esac
  if ! [[ $dir =~ $plain ]]; then say "Use a full path with only letters, numbers, dots, dashes and underscores."; continue; fi
  project=$(basename "$dir" | tr '[:upper:]' '[:lower:]' | tr -cd 'a-z0-9_-' | sed 's/^[_-]*//')
  if [ -z "$project" ]; then say "Its name needs a letter or number."; continue; fi
  # Two folders with one name are one project to Docker Compose, which would replace the other's containers.
  other=$(printf '%s\n' "$containers" | awk -F'|' -v p="$project" -v d="$dir" '$4 == p && $5 != d {print $5; exit}')
  if [ -n "$other" ]; then say "The containers in $other already use the name $project. Choose a folder with another name."; continue; fi
  if [ -e "$dir/docker-compose.yml" ] || [ -e "$dir/compose.yml" ]; then say "That folder already has a compose file of its own. Choose another one."; continue; fi
  if [ -e "$dir/compose.yaml" ]; then
    say "That folder already has a compose.yaml. Anything you added to it yourself won't be in the new one, but a copy is kept."
    if ! yes_no "Replace it" n; then suggested=$free; continue; fi
  fi
  break
done

# --- Which services ---

# A container from the compose file that's being replaced has to stay in the new one. It keeps its settings.
ours() { printf '%s\n' "$containers" | awk -F'|' -v c="$1" -v d="$dir" '$1 == c && $5 == d {f = 1} END {exit !f}'; }
have='' # type|container, one per line
new=''  # types
away='' # types that run somewhere else
while IFS='|' read -r type name _ _ _ images about <&3; do
  found=$(matching "$images") mine=$(matching "$images" mine)
  title "Will you be using $name?"
  say "$about"
  if [ -n "$mine" ]; then say "It's in the compose file you're replacing. Choose 2 to keep it, with its settings."; fi
  say "  1 - Yes, and it's already installed${found:+ ($(printf '%s' "$found" | tr '\n' ' ' | sed 's/ /, /g'))}"
  say "  2 - Yes, add it to the compose file"
  say "  3 - No"
  default=3
  case $type in decypharr | prowlarr) default=2 ;; byparr) case " $new $have" in *" prowlarr"* | *prowlarr"|"* | *" jackett"* | *jackett"|"*) default=2 ;; esac ;; esac
  if [ -n "$found" ]; then default=1; fi
  if [ -n "$mine" ]; then default=2; fi
  while :; do ask "Choose" "$default"; case $answer in 1 | 2 | 3) break ;; esac; say "Answer 1, 2 or 3."; done
  case $answer in
  2) new="$new $type" ;;
  1)
    if [ -n "$found" ] && [ "$(printf '%s\n' "$found" | wc -l)" -eq 1 ]; then
      if yes_no "Found the container $found. Is that the one" y; then have="$have$type|$found"$'\n'; continue; fi
    elif [ -n "$found" ]; then
      say "Which ones? You can choose several, such as: 1 2"
      printf '%s\n' "$found" | awk '{print "  " NR " - " $0}'
      default=1
      if [ "$type" = decypharr ]; then default=$(printf '%s\n' "$found" | awk '{printf "%s%d", (NR > 1 ? " " : ""), NR}'); fi
      while :; do
        ask "Choose, or 0 for none of these" "$default"
        picked='' ok=1
        for i in $answer; do
          if ! [[ $i =~ ^[0-9]+$ ]]; then ok=''; break; fi
          if [ "$i" = 0 ]; then picked=''; break; fi
          c=$(printf '%s\n' "$found" | sed -n "${i}p")
          if [ -z "$c" ]; then ok=''; break; fi
          picked="$picked$type|$c"$'\n'
        done
        if [ -n "$ok" ]; then break; fi
        say "Use the numbers in the list."
      done
      if [ -n "$picked" ]; then have="$have$picked"; continue; fi
    else
      say "No container of $name was found on this server."
    fi
    while :; do
      ask "Its container name, or Enter if it runs somewhere else" ""
      if [ -z "$answer" ]; then away="$away $type"; break; fi
      if ours "$answer"; then say "$answer is in the compose file you're replacing, so it goes into the new one and keeps its settings."; new="$new $type"; break; fi
      if known 1 "$answer"; then have="$have$type|$answer"$'\n'; break; fi
      say "There's no container named $answer."
    done
    ;;
  esac
done 3<<<"$services"
has_new() { case " $new " in *" $1 "*) return 0 ;; esac; return 1; }
label() { case $1 in torbox) printf TorBox ;; realdebrid) printf Real-Debrid ;; *) printf AllDebrid ;; esac; }
of() { printf '%s' "$have" | awk -F'|' -v t="$1" '$1 == t {print $2}'; }

debrid=''
if has_new decypharr; then
  title "Which debrid services do you have?"
  say "  1 - TorBox"
  say "  2 - Real-Debrid"
  say "  3 - AllDebrid"
  before='' each=1 # what the compose file being replaced has
  if ours decypharr-torbox; then before=1 each=2; fi
  if ours decypharr-realdebrid; then before="$before 2" each=2; fi
  if ours decypharr-alldebrid; then before="$before 3" each=2; fi
  before=${before# } before=${before:-1}
  while :; do
    ask "Choose one or more, such as: 1 2" "$before"
    debrid='' ok=1
    for i in $answer; do case $i in 1) d=torbox ;; 2) d=realdebrid ;; 3) d=alldebrid ;; *) ok=''; break ;; esac
      case " $debrid " in *" $d "*) ;; *) debrid="$debrid $d" ;; esac
    done
    if [ -n "$ok" ] && [ -n "$debrid" ]; then break; fi
    say "Use the numbers in the list."
  done
  debrid=${debrid# }
  if [ "$debrid" != "${debrid% *}" ]; then
    say
    say "One Decypharr can hold them all. With one for each, a backup copy can be the very same release on another service."
    say "  1 - One for all of them"
    say "  2 - One for each"
    while :; do ask "Choose" "$each"; case $answer in 1 | 2) break ;; esac; say "Answer 1 or 2."; done
    if [ "$answer" = 1 ]; then debrid=${debrid%% *}; fi
  fi
fi

# --- Folders ---

# Every mount a container has: folder on the server | path in the container | propagation | writable
mounts_of() { inspect "$1" '{{range .Mounts}}{{if eq .Type "bind"}}{{.Source}}|{{.Destination}}|{{.Propagation}}|{{.RW}}{{"\n"}}{{end}}{{end}}' | sed '/^$/d'; }
# The mounts that debrid tools have open on this server now.
debrid_mounts=''
if [ -r /proc/mounts ]; then
  debrid_mounts=$(awk '$3 ~ /^fuse\.(decypharr|rclone|zurg)/ || $1 ~ /^(decypharr|zurg)/ && $3 ~ /^fuse/ {gsub(/\\040/, " ", $2); print $2}' /proc/mounts | sort -u)
fi
mounts_default='' library_default=''
for type in decypharr rdtclient torbox_mount; do
  for c in $(of $type); do
    while IFS='|' read -r src _ _ _; do
      [ -n "$src" ] || continue
      while IFS= read -r m; do
        case $m/ in "$src"/*) mounts_default=${mounts_default:-$(dirname "$m")} ;; esac
      done <<<"$debrid_mounts"
    done <<<"$(mounts_of "$c")"
  done
done
for type in plex jellyfin emby silo bazarr; do
  for c in $(of $type); do
    while IFS='|' read -r src dst _ _; do
      case $dst in /library) library_default=${library_default:-$src} ;; /mounts) mounts_default=${mounts_default:-$src} ;; esac
    done <<<"$(mounts_of "$c")"
  done
done

folder() { # folder NAME "Question" default
  while :; do
    ask "$2" "$3"
    answer=${answer%/}
    if [[ $answer =~ $plain ]] && [[ $answer != *..* ]]; then break; fi
    say "Use a full path, such as $3, with only letters, numbers, dots, dashes and underscores."
  done
  printf -v "$1" '%s' "$answer"
}
# from a file this script wrote here before
before() { sed -n "s#^$1=\(/.*\)#\1#p" "$dir/.env" 2>/dev/null | head -1 || true; }
config_before=$(before CONFIG) old=$(before LIBRARY)
library_default=${old:-$library_default}
old=$(before MOUNTS)
mounts_now=$mounts_default mounts_default=${old:-$mounts_default}
backup_default=$(before BACKUP)
title "Folders on this server"
say "They can be anywhere. Inside the containers, the last three are always /library, /mounts and /backup, so every path matches."
say
say "Config: each new container keeps its settings here, in a folder of its own, such as prowlarr."
folder CONFIG "Config folder" "${config_before:-/srv/config}"
while :; do
  say
  say "Library: where Cachearr puts a link to each file. Your media server reads it."
  folder LIBRARY "Library folder" "${library_default:-/srv/library}"
  if [ -n "$(find "$LIBRARY" -mindepth 1 -maxdepth 3 -type f 2>/dev/null | head -1)" ]; then
    say "${y}That folder has files in it.$n Cachearr needs a folder of its own, not one that Sonarr or Radarr manages."
    yes_no "Use it anyway" n || continue
  fi
  say
  say "Mounts: the folder that holds your debrid mounts, one level above each of them."
  if [ -n "$mounts_now" ]; then say "Your debrid mounts are in $mounts_now now."; fi
  folder MOUNTS "Mounts folder" "${mounts_default:-/srv/mounts}"
  case $LIBRARY/ in "$MOUNTS"/*) say "The library can't be inside the mounts folder."; continue ;; esac
  case $CONFIG/ in "$LIBRARY"/* | "$MOUNTS"/*) say "The config folder ($CONFIG) can't be inside these."; continue ;; esac
  case $MOUNTS/ in "$LIBRARY"/*) say "The mounts can't be inside the library folder."; continue ;; esac
  say
  say "Backup: where Cachearr can keep backups of itself. Best on another disk."
  folder BACKUP "Backup folder" "${backup_default:-/srv/backup}"
  break
done

title "The rest"
say "The user and group that own these folders. The numbers of yours are already filled in."
while :; do ask "User number" "$uid"; [[ $answer =~ ^[1-9][0-9]*$ ]] && break; say "Use a number above 0."; done
PUID=$answer
while :; do ask "Group number" "$gid"; [[ $answer =~ ^[0-9]+$ ]] && break; say "Use a number."; done
PGID=$answer
zone=$(cat /etc/timezone 2>/dev/null || readlink /etc/localtime 2>/dev/null | sed 's#.*/zoneinfo/##' || true)
while :; do ask "Time zone" "${zone:-Etc/UTC}"; [[ $answer =~ ^[A-Za-z0-9_+/-]+$ ]] && break; say "Use a name such as America/New_York."; done
TZ_NAME=$answer
gpu=''
if [ -e /dev/dri/renderD128 ]; then
  if yes_no "This server has a graphics chip. Let the new media servers and Cachearr use it for video" y; then gpu=$(stat -c %g /dev/dri/renderD128); fi
fi

# --- Ports ---

taken=" $( (ss -Hltn 2>/dev/null || true) | awk '{sub(/.*:/, "", $4); print $4}' | sort -un | tr '\n' ' ') "
if [ -e "$dir/compose.yaml" ]; then # its own ports aren't taken, only in use by what's being replaced
  for p in $(docker ps --filter "label=com.docker.compose.project.working_dir=$dir" --format '{{.Ports}}' | grep -oE ':[0-9]+->' | tr -cd '0-9\n' | sort -u); do taken=${taken/" $p "/ }; done
fi
port='' # the answer
choose_port() { # choose_port "Name" default
  local p=$2
  while [[ $taken == *" $p "* ]]; do p=$((p + 1)); done
  while :; do
    ask "Port for $1" "$p"
    if ! [[ $answer =~ ^[1-9][0-9]{0,4}$ ]] || [ "$answer" -gt 65535 ]; then say "Use a number up to 65535."; continue; fi
    if [[ $taken == *" $answer "* ]]; then say "Something on this server already uses port $answer."; continue; fi
    break
  done
  port=$answer
  taken="$taken$port "
}
title "Ports on this server"
say "Free ones are already filled in."
choose_port Cachearr 8484
CACHEARR_PORT=$port

# --- Networks: Cachearr joins the ones your containers are on, so it can reach them by name ---

joined='' use_host=''
address='' # of the container last looked at
locate() { # locate container port
  local c=$1 mode nets net published
  address=''
  mode=$(inspect "$c" '{{.HostConfig.NetworkMode}}')
  case $mode in
  container:*) # it uses the network of another container, such as a VPN
    c=$(inspect "${mode#container:}" '{{.Name}}'); c=${c#/}
    if [ -z "$c" ]; then return; fi
    mode=$(inspect "$c" '{{.HostConfig.NetworkMode}}') ;;
  esac
  if [ "$mode" = host ]; then use_host=1; address=http://host.docker.internal:$2; return; fi
  nets=$(inspect "$c" '{{range $k, $v := .NetworkSettings.Networks}}{{$k}}{{"\n"}}{{end}}' | sed '/^$/d')
  while IFS= read -r net; do # one it already joined, if there is one
    if [ -n "$net" ] && [[ " $joined ${project}_default " == *" $net "* ]]; then address=http://$c:$2; return; fi
  done <<<"$nets"
  net=$(printf '%s\n' "$nets" | grep -vxE 'bridge|host|none|' | head -1 || true)
  if [ -n "$net" ]; then joined="${joined:+$joined }$net"; address=http://$c:$2; return; fi
  published=$(docker port "$c" "$2/tcp" 2>/dev/null | grep -vE '^(127\.|\[::1\])' | head -1 | sed 's/.*://' || true) # Docker's own bridge has no names
  if [ -n "$published" ]; then use_host=1; address=http://host.docker.internal:$published; fi
}
addresses='' # name|address
byparr='' # its address
apart='' # existing Prowlarr or Jackett that a new Byparr can't share a network with
while IFS='|' read -r type c; do
  [ -n "$type" ] && [ "$type" != torbox_mount ] || continue
  locate "$c" "$(field "$type" 4)"
  case $type in
  byparr) byparr=$address; continue ;; # Cachearr itself doesn't use it
  prowlarr | jackett) if [[ $address != "http://$c:"* ]]; then apart="$apart $c"; fi ;;
  esac
  addresses="$addresses$(field "$type" 2) ($c)|${address:-not reachable yet: publish its port $(field "$type" 4), or put it on a Docker network with a name}"$'\n'
done <<<"$have"

# A container's name has to be the only one on the server. And on a shared network, two services with one name would
# answer in turn. So a name that's in use gets a number.
used=" $(printf '%s\n' "$containers" | awk -F'|' -v d="$dir" -v j="$joined" '$5 != d {print $1; if (j != "") print $3}' | sort -u | tr '\n' ' ') "
free_name() {
  local name=$1 k=2
  while [[ $used == *" $name "* ]]; do name=$1-$k; k=$((k + 1)); done
  printf '%s' "$name"
}
me=$(free_name cachearr)

# Two containers can't share one settings folder. So a folder that another container uses gets a number too.
elsewhere=$(docker ps -aq | xargs -r docker inspect --format '{{$d := index .Config.Labels "com.docker.compose.project.working_dir"}}{{range .Mounts}}{{.Source}}|{{$d}}{{"\n"}}{{end}}' 2>/dev/null | awk -F'|' -v d="$dir" '$1 != "" && $2 != d {print $1}' || true)
config_name() {
  local name=$1 k=2
  while grep -qE "^$CONFIG/${name//./\\.}(/|\$)" <<<"$elsewhere"; do name=$1-$k; k=$((k + 1)); done
  printf '%s' "$name"
}
kept='' # folders that already have settings in them

# --- compose.yaml ---

out=$(mktemp) env=$(mktemp)
trap 'rm -f "$out" "$env"' EXIT
my_config=$(config_name "$me")
folders=$my_config # to create in $CONFIG
{
  say "# Made by Cachearr's setup.sh. The folders, ports and user are in .env."
  say "# Running the script here again replaces this file. Put your own additions in compose.override.yaml beside it:"
  say "# Docker Compose reads both, and the script leaves that one alone."
  say "services:"
  say "  $me:"
  say "    container_name: $me"
  cat <<'YAML'
    image: ghcr.io/sglewis100/cachearr:latest
    user: "${PUID:-1000}:${PGID:-1000}"
    environment:
      TZ: ${TZ:-Etc/UTC}
    volumes:
      - ${CONFIG:?Set CONFIG in .env}/@config@:/data
      - type: bind # Cachearr's links, which your media server reads
        source: ${LIBRARY:?Set LIBRARY in .env}
        target: /library
        bind: { create_host_path: false }
      - type: bind # every debrid mount, each in a folder of its own
        source: ${MOUNTS:?Set MOUNTS in .env}
        target: /mounts
        read_only: true
        bind: { create_host_path: false, propagation: rslave } # follows a mount when it restarts
      - type: bind # backups of Cachearr itself
        source: ${BACKUP:?Set BACKUP in .env}
        target: /backup
        bind: { create_host_path: false }
    ports:
      - "${CACHEARR_PORT:-8484}:8484"
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
YAML
  if [ -n "$gpu" ]; then say "    devices: [/dev/dri:/dev/dri]"; say "    group_add: [\"$gpu\"] # may use the graphics chip"; fi
  if [ -n "$use_host" ]; then say '    extra_hosts: ["host.docker.internal:host-gateway"] # reaches services that run on the server itself'; fi
  if [ -n "$joined" ]; then
    say "    networks: # its own, and those of the containers you already have"
    say "      - default"
    for net in $joined; do say "      - $net"; done
  fi
  say "    restart: unless-stopped"
} | sed "s#@config@#$my_config#" >"$out"

pages='' # name|address in a browser
joins() { # adds the networks of the existing containers to a service
  if [ -z "$joined" ]; then printf '%s\n' "$1"; else printf '%s\n' "$1" | sed "s#^    restart:#    networks: [default, ${joined// /, }]\\n&#"; fi
}
add() { # add type service "Name"
  local type=$1 svc cfg name=$3 text old inside usual
  svc=$(free_name "$2")
  cfg=$(config_name "$svc")
  old=$(field "$type" 3) inside=$(field "$type" 4) usual=$(field "$type" 5)
  text=$(snippet "$type" | sed "s#^  $old:#  $svc:#; s#^    container_name: .*#    container_name: $svc#; s#- \${CONFIG:?}/$old\([:/]\)#- \${CONFIG:?}/$cfg\1#")
  if [ "$usual" != 0 ]; then
    choose_port "$name" "$usual"
    text=$(printf '%s\n' "$text" | sed "s#- \"$usual:#- \"$port:#")
    pages="$pages$name|http://$host:$port"$'\n'
  fi
  if [ -n "$gpu" ]; then case $type in plex | jellyfin | emby | silo) text=$(printf '%s\n' "$text" | sed 's#^    restart:#    devices: [/dev/dri:/dev/dri]\n&#') ;; esac; fi
  # Byparr and what uses it need a network in common.
  case $type in
  byparr) if [ -n "$(of prowlarr)$(of jackett)" ]; then text=$(joins "$text"); fi ;;
  prowlarr | jackett)
    if [ -n "$(of byparr)" ]; then text=$(joins "$text"); fi
    if [[ $byparr == *host.docker.internal* ]]; then text=$(printf '%s\n' "$text" | sed 's#^    restart:#    extra_hosts: ["host.docker.internal:host-gateway"]\n&#'); fi ;;
  esac
  printf '\n%s\n' "$text" >>"$out"
  folders="$folders $(printf '%s\n' "$text" | sed -n 's#^ *- \${CONFIG:?}/\([^:]*\):.*#\1#p' | tr '\n' ' ')"
  if [ "$type" = byparr ]; then byparr=http://$svc:$inside; return; fi
  if [ "$inside" != 0 ]; then addresses="$addresses$name|http://$svc:$inside"$'\n'; fi
}
for type in $new; do
  if [ "$type" = decypharr ]; then
    for d in $debrid; do
      if [ "$d" = "$debrid" ]; then add decypharr decypharr Decypharr; else add decypharr "decypharr-$d" "Decypharr for $(label "$d")"; fi
    done
  else
    add "$type" "$(field "$type" 3)" "$(field "$type" 2)"
  fi
done
if [ -n "$joined" ]; then
  printf '\nnetworks: # these already exist\n' >>"$out"
  for net in $joined; do say "  $net: { external: true }" >>"$out"; done
fi

claim='' secret=''
if has_new plex; then
  say
  say "Plex links a new server to your account with a claim code from https://www.plex.tv/claim. It works for 4 minutes."
  while :; do ask "Claim code, or Enter to add it to .env yourself later" ""; [[ $answer =~ ^[A-Za-z0-9_-]*$ ]] && break; say "That doesn't look like a claim code."; done
  claim=$answer
fi
if has_new silo; then # what Silo has encrypted needs the same key forever
  secret=$(sed -n 's/^SILO_SECRET_KEY=//p' "$dir/.env" 2>/dev/null | head -1 || true)
  secret=${secret:-$(head -c 48 /dev/urandom | base64 | tr -d '\n')}
fi
{
  say "# Folders on this server"
  say "CONFIG=$CONFIG"
  say "LIBRARY=$LIBRARY"
  say "MOUNTS=$MOUNTS"
  say "BACKUP=$BACKUP"
  say
  say "# The user that owns them"
  say "PUID=$PUID"
  say "PGID=$PGID"
  say "TZ=$TZ_NAME"
  say
  say "CACHEARR_PORT=$CACHEARR_PORT"
  if has_new plex; then say "PLEX_CLAIM=$claim"; fi
  if [ -n "$secret" ]; then say; say "# Keep a copy somewhere safe. Without it, what Silo has encrypted can't be recovered."; say "SILO_SECRET_KEY=$secret"; fi
} >"$env"
docker compose -p "$project" --env-file "$env" -f "$out" config -q || die "Docker Compose doesn't accept the result. Nothing was written. Please report this."

title "Ready to write"
say "  $dir/compose.yaml"
say "  $dir/.env"
for f in $folders; do if [ -z "$config_before" ] && [ -n "$(ls -A "$CONFIG/$f" 2>/dev/null)" ]; then kept="$kept $CONFIG/$f"; fi; done
if [ -n "$kept" ]; then say "${y}These already have settings in them, which the new containers will use:$n$kept"; fi
yes_no "Write them, and create the folders that don't exist yet" y || die "Stopped. Nothing was written."

# make folder...: creates missing ones for the chosen user. What exists is left as it is.
make() {
  local f
  for f in "$@"; do
    if [ -d "$f" ]; then continue; fi
    if mkdir -p "$f" 2>/dev/null; then
      if [ "$(id -u)" = 0 ]; then chown "$PUID:$PGID" "$f"; fi
    else
      command -v sudo >/dev/null || die "Can't create $f. Create it yourself, owned by $PUID:$PGID, then run this again."
      say "Creating $f needs sudo."
      sudo mkdir -p "$f" && sudo chown "$PUID:$PGID" "$f" || die "Couldn't create $f."
    fi
  done
}
make "$dir" "$CONFIG"
for f in $folders; do case $f in */*) make "$CONFIG/${f%%/*}" ;; esac; make "$CONFIG/$f"; done
make "$LIBRARY" "$LIBRARY/movies" "$LIBRARY/shows" "$MOUNTS" "$BACKUP"
if has_new torbox_mount; then make "$MOUNTS/torbox-webdav"; fi
stamp=$(date +%Y%m%d-%H%M%S)
for f in compose.yaml .env; do if [ -e "$dir/$f" ]; then cp -p "$dir/$f" "$dir/$f.$stamp.old"; fi; done
cat "$out" >"$dir/compose.yaml"
(umask 077 && cat "$env" >"$dir/.env")
chmod 600 "$dir/.env"
if [ "$(id -u)" = 0 ]; then chown "$PUID:$PGID" "$dir/compose.yaml" "$dir/.env"; fi

# --- What's left to do ---

notes=$dir/next-steps.txt
where() { # the compose file and service a container came from
  local files svc
  files=$(inspect "$1" '{{index .Config.Labels "com.docker.compose.project.config_files"}}') svc=$(inspect "$1" '{{index .Config.Labels "com.docker.compose.service"}}')
  if [ -n "$files" ] && [ "$files" != "<no value>" ]; then say "   In ${files//,/ or }, under ${b}$svc$n:"; else say "   It wasn't made with Docker Compose, so make these changes wherever you manage it:"; fi
}
real() { readlink -f "$1" 2>/dev/null || printf '%s' "$1"; }
# need container path folder ro|rw plain|rslave: prints a change if the container doesn't have it
need() {
  local src dst prop rw mode=$4 line changes=''
  line="$3:$2" flags=''
  if [ "$mode" = ro ]; then flags=ro; fi
  if [ "$5" = rslave ]; then flags="${flags:+$flags,}rslave"; fi
  line="$line${flags:+:$flags}"
  while IFS='|' read -r src dst prop rw; do
    if [ "$dst" != "$2" ]; then continue; fi
    if [ "$(real "$src")" != "$(real "$3")" ]; then changes="   ${y}Change$n   - $src:$dst
   to       - $line
            ${y}Careful:$n it uses $dst for something else now, and would lose sight of those files. Give them another path first."
    elif [ "$5" = rslave ] && [[ $prop != *slave* && $prop != *shared* ]]; then changes="   ${y}Change$n its $dst volume so it follows a mount that restarts:
            - $line"
    elif [ "$mode" = rw ] && [ "$rw" = false ]; then changes="   ${y}Change$n its $dst volume so it can write there:
            - $line"
    else return 0; fi
    say "$changes"
    return 0
  done <<<"$(mounts_of "$1")"
  say "   ${y}Add$n      - $line"
}
{
  title "Before you start it"
  count=0
  if has_new torbox_mount; then
    count=1
    say "TorBox WebDAV needs your account. In $dir, run:"
    say "   docker compose run --rm torbox-webdav config"
    say "Add a remote named torbox, of the type webdav, with the address https://webdav.torbox.app and the vendor other. The username is torbox and the password is your API key."
  fi
  if has_new plex && [ -z "$claim" ]; then count=1; say "Plex: get a claim code from https://www.plex.tv/claim and add it to $dir/.env as PLEX_CLAIM. It works for 4 minutes."; fi
  if [ -n "$secret" ]; then count=1; say "Silo: keep a copy of SILO_SECRET_KEY from $dir/.env somewhere safe."; fi
  if [ "$count" = 0 ]; then say "Nothing."; fi

  if [ -n "$have" ]; then
    title "Containers you already have"
    say "Keep the volumes they have now, unless it says to change one."
    while IFS='|' read -r type c; do
      [ -n "$type" ] || continue
      say
      say "$b$(field "$type" 2) ($c)$n"
      todo=''
      case $type in
      plex | jellyfin | emby | silo) todo=$(need "$c" /library "$LIBRARY" ro plain; need "$c" /mounts "$MOUNTS" ro rslave) ;;
      bazarr) todo=$(need "$c" /library "$LIBRARY" rw plain; need "$c" /mounts "$MOUNTS" ro rslave) ;;
      decypharr | torbox_mount)
        inside=''
        while IFS='|' read -r src _ prop _; do
          if [ -z "$src" ] || [[ $prop != *shared* ]]; then continue; fi
          while IFS= read -r m; do
            if [ -n "$m" ] && [[ $m/ == "$src"/* ]] && [ "$(real "$(dirname "$m")")" = "$(real "$MOUNTS")" ]; then inside=1; fi
          done <<<"$debrid_mounts"
        done <<<"$(mounts_of "$c")"
        if [ -z "$inside" ]; then todo="   No mount of it shows up in $MOUNTS. Give it this volume:
   ${y}Add$n      - $MOUNTS:/mnt/mounts:rshared
   Then set its mount path to /mnt/mounts/torbox, or whichever service it holds."; fi ;;
      esac
      if [ -z "$todo" ]; then say "   ${g}No changes needed.$n"; continue; fi
      where "$c"
      say "$todo"
      svc=$(inspect "$c" '{{index .Config.Labels "com.docker.compose.service"}}') wd=$(inspect "$c" '{{index .Config.Labels "com.docker.compose.project.working_dir"}}')
      if [ -n "$svc" ] && [ "$svc" != "<no value>" ]; then say "   Then, in $wd: docker compose up -d $svc"; fi
      case $type in plex | jellyfin | emby | silo) say "   Add /library/movies and /library/shows as libraries, not /mounts. Turn off its risky settings first, and set the TV library to TMDB's episode order: Cachearr's setup wizard shows where." ;; esac
    done <<<"$have"
  fi

  title "Start it"
  say "   cd $dir && docker compose up -d"
  say "Then get your setup code:"
  say "   docker exec $me cachearr setup-code"
  say "Open http://$host:$CACHEARR_PORT in a browser, enter the code and create the admin account. The setup wizard takes it from there."
  if [ "$host" = your-server ]; then say "In place of your-server, use this server's name or IP address."; fi

  if [ -n "$pages" ]; then
    title "Where to open the new services"
    printf '%s' "$pages" | while IFS='|' read -r name to; do printf '   %-34s %s\n' "$name" "$to"; done
  fi

  if has_new byparr || [ -n "$(of byparr)" ]; then
    title "Connect Byparr"
    if has_new prowlarr || [ -n "$(of prowlarr)" ]; then say "In Prowlarr: Settings, Indexers, Indexer Proxies, then add FlareSolverr with the host ${byparr:-(not reachable yet: put Byparr on a Docker network with a name)} and a tag such as byparr. Give that tag to each indexer that needs it."; fi
    if has_new jackett || [ -n "$(of jackett)" ]; then say "In Jackett: enter that address as the FlareSolverr API URL."; fi
    if has_new byparr && [ -n "$apart" ]; then say "${y}First$n put these on a Docker network with a name, or they can't reach Byparr:$apart"; fi
  fi

  title "What to enter in the setup wizard"
  say "Containers reach each other by name, so these differ from the addresses in your browser."
  printf '%s' "$addresses" | while IFS='|' read -r name to; do printf '   %-34s %s\n' "$name" "$to"; done
  for type in $away; do printf '   %-34s %s\n' "$(field "$type" 2)" "its address on the other server"; done
  if [ -n "$debrid" ]; then
    for d in $debrid; do printf '   %-34s %s\n' "Mount folder for $(label "$d")" "/mounts/$d"; done
    for d in $debrid; do printf '   %-34s %s\n' "In Decypharr itself, $(label "$d")" "/mnt/mounts/$d"; done
  fi
  while IFS= read -r m; do
    if [ -n "$m" ] && [ "$(real "$(dirname "$m")")" = "$(real "$MOUNTS")" ]; then printf '   %-34s %s\n' "Mount folder found now" "/mounts/$(basename "$m")"; fi
  done <<<"$debrid_mounts"
  if [[ " $new " == *" bazarr "* ]] || [ -n "$(of bazarr)" ]; then printf '   %-34s %s\n' "Cachearr, as Bazarr reaches it" "http://$me:8484"; fi
} | tee >(sed $'s/\033\\[[0-9;]*m//g' >"$notes")
sleep 0.2 # for the copy to finish
if [ "$(id -u)" = 0 ]; then chown "$PUID:$PGID" "$notes"; fi
say
say "This is also saved in $notes"

# Only if nothing has to be done first.
if ! has_new torbox_mount && ! { has_new plex && [ -z "$claim" ]; }; then
  say
  if yes_no "Start it now" y; then
    if (cd "$dir" && docker compose up -d); then
      say
      code=
      for _ in $(seq 30); do # it can take a moment to start
        code=$(docker exec "$me" cachearr setup-code 2>/dev/null </dev/null) && break
        code=
        sleep 1
      done
      say "${g}It's running.$n Open http://$host:$CACHEARR_PORT in a browser. If the page doesn't open yet, wait a few seconds and reload it."
      if [ -n "$code" ]; then
        say "Enter this setup code there and create the admin account:"
        say
        say "   $b$code$n"
        say
        say "To see the code again: docker exec $me cachearr setup-code"
      else
        say "It may ask for a setup code. To see it: docker exec $me cachearr setup-code"
      fi
    else
      say
      say "${y}It didn't start.$n Your answers are saved, so there's no need to run this script again."
      say "If it says denied or unauthorized, an old GitHub sign-in may be the cause: docker logout ghcr.io"
      say "Then try again: cd $dir && docker compose up -d"
    fi
  fi
fi
