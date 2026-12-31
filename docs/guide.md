# Using Cachearr

What each part of Cachearr does, and the choices you have. To set it up, start with [Install Cachearr](install.md).

- [Services in more detail](#services-in-more-detail)
- [Finding your way](#finding-your-way)
- [Sports](#sports)
- [Requests](#requests)
- [Moving from Sonarr and Radarr](#moving-from-sonarr-and-radarr)
- [Names and folders](#names-and-folders)
- [Your Home page](#your-home-page)
- [Notifications](#notifications)
- [Tasks](#tasks)
- [Running times](#running-times)
- [Backup Copies](#backup-copies)
- [Upgrades](#upgrades)
- [Wanted and Blacklist](#wanted-and-blacklist)
- [Backups of Cachearr](#backups-of-cachearr)
- [Graphics cards](#graphics-cards)
- [Themes and your own skins](#themes-and-your-own-skins)
- [Signing in](#signing-in)
- [Other apps](#other-apps)
- [Container settings](#container-settings)

## Services in more detail

[Set up each service](services.md) has the steps for each one. This is what to know when choosing.

- **Indexers:** one is enough. If you add several, Cachearr searches them all at the same time and lists each torrent once. One that's down doesn't stop the rest. If Prowlarr already has your indexers, adding Jackett or NZBHydra2 with the same ones only makes more requests.
- **[Rats Search](https://github.com/librats/rats-search)** collects torrents by joining the BitTorrent network itself, so others there see the address it runs from. Think about running it behind a VPN. It has no sign-in, and anyone who can reach its port can change or delete what it holds, so don't publish the port. It also shares its collection with others unless you turn off `databaseSharing`.
- **Mounts** must be visible to Cachearr and your media server at the same path. Keep them all under `/mounts`, each in a folder of its own, and one volume covers them.
- **Limits:** each debrid service can have a number of GB that Cachearr may add in 30 days (no limit unless you set one). TorBox also has a largest download, 200 GB unless you change it. A release over one service's limit can still come from another.
- **Usenet** is off until you turn it on in the TorBox settings. It needs TorBox Pro, the TorBox WebDAV mount and a Usenet indexer in Prowlarr or NZBHydra2. Only releases TorBox already has are used.
- **Your own Usenet provider** can be used too, through Decypharr, which streams releases instead of downloading them. Enter the provider in Decypharr, then add "Usenet via Decypharr" under Services. Cachearr uses it only when nothing suitable is cached, or by score alone if you choose that.
- **Plex** should have "Empty trash automatically after every scan" turned off, or Plex can drop titles while a mount is briefly down and add them again later as new, without your collections and custom posters. With it off, titles you remove keep a trash can in Plex until you choose Empty Trash for that library.
- **TV libraries** in your media server should follow the same [episode order](#episode-order) as Cachearr, and prefer its details and pictures. That's TMDB's unless you change it. [Set up each service](services.md#media-servers) shows where the setting is. If you change it for a library you already have, refresh its metadata afterwards.
- **Bazarr** reads a library only from Radarr and Sonarr, so Cachearr answers in their place, read-only, at `/radarr` and `/sonarr`. Add Bazarr in Services, and the Subtitles page shows what to enter. Bazarr needs to see the library folders at the same paths and be able to write there. It follows one Radarr and one Sonarr, so if yours follows real ones, run a second Bazarr. When a video is replaced by another release or removed, its subtitles go too, so that Bazarr finds matching ones. Turn that off in the Bazarr settings if you add your own.

## Searching by hand

Cachearr searches by itself, but you can also choose. **Search results**, on a movie, season or episode, lists what the last search found. **Interactive search** looks for whatever you type and shows everything your indexers return, including releases Cachearr would skip, with the reason. Choose one to see its files. For a show, you then say which episode each file is, which helps when a release is numbered differently or named badly. Cachearr fills in the ones it's sure of, and nothing is linked until you confirm.

"Try this" adds the release to a debrid service that can't say in advance what it has. "Check this", for Usenet, gets the NZB file, which counts toward your daily limit. If a post was tried and didn't work, it says when, why and how long Cachearr leaves it alone. "Try again" tries it anyway.

**Fix the order**, on a season, appears when some episodes seem to have another episode's file. Shows such as The Muppet Show or Star Trek: Voyager are numbered differently on discs, on streaming services and on TMDB. Cachearr compares the titles in file names and in other releases with TMDB's, and puts each file with the episode it really is. If a season only says that files were matched by number, play one or two to check.

The menus above the results narrow them down: torrents or Usenet, and for shows, releases with the whole series, whole seasons or single episodes.

### Adding something without getting it

To choose every file yourself, untick **Get this movie** when you add a movie, or pick **Nothing for now, I'll choose myself** for a show. It's added, and nothing is searched or downloaded. Then use Interactive search on its page. You can change your mind there later.

### Episodes in several files

Some long episodes come as two or three files. Cachearr links them together and names them alike, with `- pt1` and `- pt2` at the end. Silo, Jellyfin and Plex recognize such names as parts of one episode, though not every Plex app plays them in a row. Emby doesn't support them. When you add such files by hand, set them to the same episode and choose which part each one is.

### Check this one

Cachearr looks at how long a file runs and which language it's in. If the length doesn't fit the episode, the file is linked anyway, so there's something to watch, but the episode says **Check this one** and why. The episode's window shows the file's name and which episodes that name could mean. Use **Preview** to play some of it, with **Longer clips** if 15 seconds aren't enough, then choose **It's the right one** or report it as wrong. If a file seems to be only half of an episode, **Fix**, then **It won't play**, checks it at once and adds the other half if the release has it. File Health lists all of them. For the few files that stay doubtful, Cachearr may also read some lines of the file's own subtitles. That reads at most about 200 MB of the file, once.

### When releases number episodes differently

Your library follows one [episode order](#episode-order). Many releases follow another site or a streaming service, where a long episode is split in two, a two-parter is one episode, or the season starts with a movie. After one such difference, every later number is off.

Cachearr compares up to four lists: TMDB's own, the other orders that TMDB keeps (such as "Disney+" or "DVD"), TVmaze's, and TheTVDB's if you add [your own key](services.md#thetvdb). It looks at the titles in the file names, how many files there are, and how big they are, and uses the one list that fits. Then it names everything the way your library does:

- One file with two episodes becomes `S01E01-E02`.
- One episode in two files becomes `- pt1` and `- pt2`.

If two lists fit equally well, the episode is linked anyway and says **Check this one**.

### Episode order

TMDB and TheTVDB count some episodes differently. For example, the first episode of Star Trek: Voyager is one long episode on TMDB and two on TheTVDB, so every later number in that season differs by one. Most shows are the same on both.

Cachearr numbers and names your episodes like TMDB. If you prefer TheTVDB, open **Services** in Settings, then **Metadata**, and look for **Episode Order**. It applies to your whole TV library, and needs [your own TheTVDB key](services.md#thetvdb). TMDB still gives the titles of shows, their descriptions and posters.

**If you have shows already**, Cachearr first compares them and changes nothing. You see which shows get other numbers, each file's old and new name, and what's left to do:

1. Set the TV library in each media server to the new order. Cachearr tells you where, and doesn't switch before it's done.
2. Choose **Review and switch**. Cachearr copies its database to `cachearr.db.before-switch.bak`, then renames the links. Your videos stay as they are, and nothing is downloaded again.
3. Cachearr puts back what people watched and where they stopped, once the media server has found the new names. That can take a while.

To undo it, switch back the same way. Every name returns to what it was.

- **Watched marks:** in Emby and Jellyfin they're moved for everyone. Plex allows it only for the server's owner, and Silo only for the account whose key you entered, without profiles that have a PIN. If others use your server, Cachearr names them and asks you twice before it switches.
- **Shows that can't be switched** keep TMDB's numbers: those TheTVDB doesn't have, or where it isn't clear which episode is which. Cachearr lists them with the reason, and you can try them again later.

### Scores from IMDb and Rotten Tomatoes

The pages of movies and shows have TMDB's user score. Connect [OMDb](services.md#omdb) with your own free key, and they show IMDb's score and the Rotten Tomatoes critics' score too. Not every title has both.

## Finding your way

**Library** has your movies and TV shows. Choose **Movies**, **TV Shows** or **Both** at the top, and Cachearr remembers it for the next visit. With sports on, there's also **Sports**, and **Both** is called **All**. Each keeps its own **Sort by**. **Requests** also has what's still wanted. **Admin** has notifications, File Health and the Blacklist, and for admins also Activity and Tasks. People who can't open Admin have Notifications in the menu instead, and people who can only look have Wanted there.

The search at the top of the menu finds any title in your library. Press `/` on a keyboard to jump to it. If a title isn't there yet, it offers to search for it so you can add or request it.

## Sports

Cachearr can follow leagues, teams and fighters, and link their events once they're cached. This is experimental and off until an admin turns it on.

1. **Turn it on.** In **Settings**, under **Library**, choose **Enable Sports (experimental)** and a folder for sports, apart from movies and shows.
2. **Add that folder to your media server** as a library of its own. **Settings**, under **Sports**, has the steps for Plex, Jellyfin, Emby and Silo. Turn off online metadata there and leave local NFO files on, because Cachearr saves the details and pictures itself.
3. **Follow something.** Open **Library**, **Sports**, then **Find Sports**. Choose whether to get only future events, or the last 30 days too.

What's under **Sports**:

- **Browse** has what's ready or being looked for. Choose a sport or a league, or **Group by sport**.
- **Upcoming** has what's scheduled.
- **Past** has what's over in what you follow. Choose **Get** for a single event you want.
- **Archives** has wrestling, boxing and MMA from more than five years ago, as far back as the schedule goes, such as every WrestleMania since 1985. It has a search of its own, by name, year, league and program. Nothing in it is looked for until you ask:
  - **One event:** choose **Get** beside it.
  - **A whole program:** choose a league and a program, then **Get all**. Cachearr looks once for each event you don't have, the recent ones too, and can keep looking for new ones as they happen. It takes them in turns, up to 120 an hour, so new events still come first. **Stop looking** takes back what hasn't had its turn.
  - What it finds is in **Browse** with everything else.
- **Following** has your leagues, teams and fighters. Open one to choose what to get from it.

Good to know:

- **Confidence** is a score from 0 to 10 for how likely it is that a copy turns up. It starts as an estimate and learns from what Cachearr finds. Choose it to see how it got there.
- **Programs** sort a league's events by name, such as a weekly show or a big event. For each, choose to get all, only games of your teams, optional, or none. **Define a program** adds your own.
- **Fight cards** are separate events for early prelims, prelims and main card, or one event in parts. You choose in Settings, or for each program.
- **Scores and winners are hidden** unless an admin turns them on.
- **Lost files** are replaced for 90 days after an event, unless you change that or mark it **Always search**. One from the archives is only replaced if it's marked.
- **Not there yet for sports:** backup copies, upgrades to a better copy, notifications, and use through the API or MCP server. Sports never go to your trackers.

Schedules come from [Sportarr](https://sportarr.net), with data from [TheSportsDB](https://www.thesportsdb.com). Cachearr includes no pictures of its own, and downloads them only for what you follow.

## Requests

People with the Limited role can search for titles and request them. Admins and people with the Full role approve or decline requests, with a reason if they like. Under Settings you can limit how many each person makes in a week, or approve everything automatically, and under Users you can choose differently for one person. "Approve all" on the Requests page answers everything that's waiting, or one person's requests.

## Lists

**Lists** in the menu helps you find something to watch. It has three tabs, and nothing is ever added or requested by itself. Every title has one button: **Open** when it's in the library, **Add** if you may add titles, **Request** if you may ask for them, or **Remove request** when you already did.

- **Lists** shows what's popular, trending, most watched and most anticipated, from MDBList. Every list has a row of its own. Choose one from the menu beside the first list to fill the page with it, and **Show All** to go back. Where a list has choices, such as the last day, week or month, Cachearr remembers yours.
- **Collections** has films that belong together, such as a series and its sequels. Open one to see every title, then choose **Add all** or **Request all**. You see how many that is first, and titles that are already there are skipped. Each requested title counts toward your weekly limit. People who can approve requests can approve a whole collection at once.
- **Awards** has the winners and nominees of ten awards and festivals by year: the Oscars, Golden Globes, BAFTA, Emmys, Cannes, Venice, Berlin, Sundance, Toronto and the Razzies.

To set it up:

1. **An admin adds MDBList** under Services in Settings. One free key is enough for everyone. Collections from TMDB and the awards work without it.
2. **An admin chooses which lists there are** in Settings, under Lists.
3. **Everyone arranges their own** in **My Profile**, then **Lists**: turn lists on or off, and put them in order. If you connected your own MDBList account under Tracking, your lists there appear too. They start turned off, and only you see them.

Cachearr refreshes lists a few times a day, and everyone shares the same copy. When MDBList can't be reached, the last one stays.

**Where the awards come from:** Wikipedia's pages about each year, matched to TMDB through Wikidata. That was done once, for the file that comes with Cachearr, so your server asks neither. New winners arrive with new versions of Cachearr. A few old titles aren't on TMDB, so they're shown without a button. If you find a mistake, please report it on GitHub.

## Moving from Sonarr and Radarr

Connect them under Services in Settings, then choose titles under Import. You can filter the list, import a few titles or all of them, and copy which episodes Sonarr monitors. Cachearr only reads from Sonarr and Radarr. It finds its own release for each title, one title at a time and up to 30 an hour unless you change that, and prefers a release that's already in your account when it scores about as well as the best one. Cachearr uses its own library folders, so nothing you have now is moved. Once a title is imported, stop Sonarr or Radarr from managing it: they may delete a release that Cachearr also uses.

## Names and folders

**Cachearr manages the folders of its movies and shows.** Files you add there yourself, such as your own artwork, may be replaced or removed. Keep them somewhere else.

Under Naming in Settings you choose how folders and files are called, for movies and for shows. The usual names work in Plex, Emby, Jellyfin and Silo. You can pick another profile, build your own with a live preview, or copy the names your Sonarr and Radarr use. New files get the chosen names. For files you already have, Cachearr shows every old and new name and renames them only when you confirm. Only links are renamed, never what's in your debrid account.

**Change title**, on the page of a movie or show, lets you choose another of the names TMDB has for it. Cachearr shows that name and searches for it first. The folder and files keep their names until you rename them under Naming.

**Check folder**, on the page of a movie or show, compares its folder with what Cachearr has on record. It can add files that something else put there, and put back or let go of ones that were removed. It changes nothing until you confirm, and it never deletes a file that isn't a link.

- **Files that are in your debrid account but not in the library?** Choose **Find files in a mount** in the same window, look for the release's folder by name, and tick what you want. Cachearr links it into the title's folder with your usual names.
- **The whole library at once:** under File Health, choose **Check all folders**. It lists the titles whose folder differs, and folders that belong to no title.

## Your Home page

Everyone can arrange their own Home page in **My Profile**, then **Home**: choose what's on it and in what order. Until you do, you see the one an admin set under **Default Home** in Settings, and you can go back to that at any time.

## Notifications

Each person chooses what they get and how, in **My Profile**, then **Notifications**. There you can turn on email to your own address, and add ntfy. For each one, choose the events, quiet hours, or one message a day. People who can manage services can also send to other email addresses, to a webhook or through Apprise, which reaches Discord, Slack, Telegram and more than a hundred others.

Email needs a mail server, which an admin adds once under Services in Settings, then Notifications. ntfy.sh needs nothing there. Your own ntfy server can be added in the same place, so that people can use it. Everyone else can only use ntfy.sh or that server, so nobody can use notifications to reach other machines on your network. For links in messages, enter Cachearr's address there too. Times follow the container's `TZ`.

Cachearr waits a little before sending, usually two minutes, so things that happen close together arrive as one message. The Notifications page shows what is still waiting, and when it goes out. Each one says who did it or asked for it. You can also be told about sign-ins, account changes, added and removed titles, and changed settings; those start turned off, except removed titles.

People only get news they may see. Someone who can only request hears about their own requests, and when a title is ready to watch, without how it scored or where it came from.

The Notifications page keeps news for 90 days, unless an admin changed that. What you see there is your own choice too, in the same place in My Profile.

## Watch history and trackers

Cachearr can keep one history of what you watch, whichever media server you watch it on, and tell trackers about it. It's off until you turn it on, and only you can see yours. Not even an admin can.

1. **An admin links the accounts.** In Settings, under Users, choose **Link accounts** and say whose each account on Plex, Emby, Jellyfin and Silo is. On Silo, that's a profile.
2. **You turn it on** in **My Profile**, then **Tracking**.
3. **Connect trackers there if you like:** MDBList, Simkl, Scrob or Yamtrack. You can use several at once. Cachearr checks for new viewings every 15 minutes, unless an admin changed that, and marks what you finished as watched on each.

**Watch History** in the menu has everything, with filters. **Your Viewing** on your Home page shows how much you watched, and choosing a number or a bar opens what's behind it. Movies and episodes you've seen get a mark in the library, which you can turn off.

Good to know:

- **Use one route to each tracker.** If a tracker has its own link to Plex, Emby or Jellyfin, or Silo sends to it with an add-on, turn that off. Otherwise everything arrives twice.
- **A new tracker gets what you finish from then on.** To send older history too, choose **Send older history**. It shows how many titles that is first, and lets you add the ones without a date. Simkl, Yamtrack and Scrob can show those as watched on an unknown date. MDBList can't, so there they get January 1, 1970.
- **A long history goes out in parts,** with 2 minutes between them. My Profile shows how many titles are waiting, and when the next part goes.
- **Simkl has a daily limit,** shared by all apps you connected to it. Cachearr sends slowly and leaves a part of it for the others, so an older history can take more than a day. It goes on by itself. Titles you already have there stay as they are, so watching something again doesn't add a second date on Simkl.
- **The same title on two servers** at about the same time counts once. Watching it again days later counts again.
- **Marking something as watched by hand** in your media server counts as watched here and on your trackers, but adds no viewing time.
- **What you watched before** is there too, as far as your media server still knows it. Titles it has no date for are under Date Unknown. They add no viewing time.
- **Viewing time is worked out:** the running time of what you finished, and how far you got in the rest. Silo says how long you really watched, so that's used where it can be.
- **For people who aren't the owner of a Plex server,** Plex only says what they finished. What they stop partway and what they mark by hand can't be seen. For the owner, and on the other media servers, there's no such limit.
- **Removing something from your history** doesn't remove it from your trackers or your media server.
- Cachearr only reads from your media servers for this. It never changes what's watched there, and never copies it from one to another.

To connect Simkl, choose **Connect** and enter the code Cachearr shows on Simkl's page. You don't need a key, and a free account is enough.

Scrob and Yamtrack run on your own server. Anyone who can manage services can enter their address. Others can use the address an admin already uses, so nobody can point Cachearr at other machines on your network.

## Tasks

**Tasks**, under **Admin** in the menu, lists everything it does on a schedule: what each task is for, when it ran, how that went, and when it runs next. **Run now** starts one early.

Services that work are checked every 15 minutes. One that has a problem is checked every 5 minutes until it works again.

## Timing

Admins can change how long Cachearr waits for things in **Settings**, under **Timing**: how often it checks services and files, how long it waits between searches, how long a failed release stays on the Blacklist, and more. Each value shows its range and its default. The times in this guide are the defaults.

Changes count from then on. What's on the Blacklist already keeps its dates. **Use all defaults** puts everything back.

## When repairs are paused

When a file can't be read any more, Cachearr replaces it. When many fail within an hour, something bigger is probably wrong, such as a mount that's down. Cachearr then pauses repairs, searches for nothing new and blames no release.

**Backups keep things playing.** During the pause, a movie or episode that can't be read switches to its backup, if Cachearr has one and it can be read. A file that's playing is left alone. The first file is kept, and File Health shows how many have switched. To turn this off, go to **Settings**, then **Timing**, and clear **Use backups during a pause**.

An hour later it reads all of the failed files again:

- **Most can be read:** repairs go on by themselves, and only the files that still fail are replaced.
- **Too many still fail:** repairs stay paused, and Cachearr asks for your help. Check that your debrid service works and that the mount shows files. Once the files can be read again, repairs go on by themselves. To not wait, choose **Repair them anyway** on the File Health page, under **Admin**. Cachearr then reads them once more right away, and starts to replace the ones that fail again.

**If Decypharr refuses files at once,** File Health says so and names the mount. Decypharr can remember a failed check until it's restarted, even when the files are fine. Restart it when nobody is watching, because that stops what's playing. Cachearr then reads the files again by itself.

"Many" means at least 5 files from 3 releases, and either 20 files or more than 1 in 20 of all your files.

## Running times

In Interactive search, Cachearr can tell how long each file in a release runs, next to how long the movie or episode should be. A file that's much shorter or longer gets a warning, because it may be the wrong one. The comparison follows what you set the file to, and files that are parts of one episode are added up.

- **Checked on its own** when looking inside meant adding the release, as with Usenet.
- **When you ask,** with **Check running times**, where the debrid service listed the files from its cache. That adds the release to your account, if it isn't there already.

In a pack with more than 30 files, the season you searched for is read first. The rest are read when you ask. A file whose length can't be read can still be linked.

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

You can start with one and split later. [compose.decypharr.example.yaml](../compose.decypharr.example.yaml) runs one more for Real-Debrid and one for AllDebrid:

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
- A release you report as wrong is never used for that movie or episode again, unless you allow it under Blacklist.
- Under File Health, you can turn upgrades off, or stop them some days after a title's release.

## Wanted and Blacklist

**Wanted**, a tab of the Requests page, lists every movie and episode that's out but has no file yet, with the reason, and when Cachearr looks next. **Search now** looks for one right away. Titles that aren't out yet are in the Calendar.

**Blacklist**, under **Admin**, lists the releases Cachearr leaves alone:

- Ones whose file couldn't be read, for 1 day the first time, then 3 days, then 180 days. An admin can change those under Timing.
- Ones someone reported as wrong.
- Ones a debrid service refused or removed. Cachearr never adds those to that service again, and that can't be changed, because it keeps your account in good standing.

You can allow the first two kinds again.

## Backups of Cachearr

Cachearr can back up its own data: the library list, users, settings, history and saved keys. The videos and links aren't included.

1. Under Services, then Backup Storage, add a folder or S3 storage (Amazon S3, or anything that speaks the same language). You can add several, such as a local folder and S3. The example Docker files give Cachearr `/backup` for this. For another folder, add a volume that its container can write to. Keep it on another disk or machine than Cachearr's own data.
2. Under App Backups in Settings, choose a backup password. Then give each place its own schedule and number of backups to keep, such as daily keeping 7 in a local folder and weekly keeping 12 on S3. For two schedules in the same storage, add it twice with different folders.

Backups are encrypted with AES-256-GCM, with a key made from the backup password by Argon2id. **Don't lose that password.** Without it nobody can open the backups. Setting it, downloading a backup and restoring one also ask for the password you sign in with, because a backup holds all your keys. Keep a copy outside Cachearr. If you change it, older backups still need the old one.

Restore from the App Backups page, or on a new install from its welcome screen, with a backup file and the password. A backup can be restored by the same version of Cachearr or a newer one. What it replaces stays in the data folder as `cachearr.db.before-restore.bak` and `secret.key.before-restore.bak`; those hold your data unencrypted or the key to it, so delete them when you don't need them.

## Graphics cards

Previews convert short clips so a browser can play them. Cachearr uses a graphics card if it can, and the processor if not, so this part is optional.

| Card | What to add |
|---|---|
| Intel or AMD | `compose.gpu.example.yaml`, with `RENDER_GID` set in `.env` |
| NVIDIA | `compose.nvidia.example.yaml`, after installing NVIDIA's Container Toolkit |

Intel is tested. AMD and NVIDIA aren't yet: if yours doesn't work, previews still do, and the preview window says what converted the clip.

**Memory:** Cachearr has no memory limit unless you set one, for example with `mem_limit`. If you do, allow at least 1 GB if you have 4K videos, or 512 MB for 1080p and lower. Without a graphics card, as in Docker on a Mac, previews use more memory the more cores your processor has. If there isn't enough, Cachearr tries again in a slower way that needs less. Previews are made one at a time, so several people can use them without more memory.

## Themes and your own skins

Choose a skin, and day, night or automatic, in My Profile. To make your own, choose **Make a skin** there. The window shows real parts of Cachearr in your colors, the page behind it changes along, and it says when something would be hard to read.

**Export** saves a skin as a file that you can give to someone else, and **Import a skin file** opens one. A skin only holds colors, so a file from someone else can't do anything but change them. A skin is yours alone until an admin ticks **Let everyone use it** on one they made. Only a shared skin can be the default.

## Signing in

Each user can turn on two-step sign-in under **My Profile**. If the only admin loses both their app and their recovery keys, turn it off from the server:

```bash
docker exec cachearr cachearr reset-two-factor <username>
```

**Too many wrong passwords?** After 5, Cachearr makes you wait 30 seconds before each new try. After 10 it's a minute, and after 20 it's 5 minutes. Wrong passwords stop counting after an hour. They count for the username and for the address they come from. Two groups are treated differently:

- **People on your home network** never wait. If you use a reverse proxy, that works only once [Cachearr knows your proxy](reverse-proxy.md#tell-cachearr-about-your-proxy).
- **A browser that signed in to that account before** has its own count, so a stranger who guesses at your username can't lock you out.

Wrong two-step codes count for everyone. To end the wait at once, run this on the server, then sign in within 15 minutes:

```bash
docker exec cachearr cachearr unlock <username>
```

**A password manager that doesn't fill the form?** Proton Pass in Safari can stop filling on `http://` pages when the saved login also holds a 2FA code and "Auto-copy 2FA code" is on. Turn that setting off, remove the code from the saved login, or open Cachearr over `https://` with a [reverse proxy](reverse-proxy.md).

## Other apps

Scripts, dashboards and AI apps can use Cachearr with an API key, which you make in My Profile. A key can be read only, or read and write, and never does more than your own account may. Changing your password doesn't stop your keys, so delete a key you no longer trust. When an admin sets a new password for someone, that person's keys are deleted.

An admin chooses where apps can connect from in **Settings**, under **Users**: everywhere, the LAN only, or off. The API and the MCP server each have their own choice. To begin with, the API is on for the LAN only and the MCP server is off.

The [API guide](api.md) lists every call and explains the MCP server for AI apps such as Claude.

## Container settings

These are optional, and go under `environment` in the compose file.

| Setting | Default | |
|---|---|---|
| `CACHEARR_ADDR` | `:8484` | Address and port to listen on |
| `CACHEARR_DATA` | `/data` | Folder for the database and key |
