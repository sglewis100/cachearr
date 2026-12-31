# Version history

What changed in each version of Cachearr, newest first.

> **Why can't I download versions before 0.8.5?** They were made while Cachearr was private, and they lack the safer setup and sign-in that came with 0.8.5. Their images and downloads were removed so that nobody installs one by accident. The notes below stay for reference, and the older code is still in the repository's commit history.

## 1.0b2 (2026-12-31)

The second beta of 1.0. To try it, see [Try a beta](docs/install.md#try-a-beta). Make a backup first (Settings, under App Backups), because an older version can't open the newer database.

- **Sports, Archives:** a new tab with wrestling, boxing and MMA from more than five years ago, as far back as the schedule goes, with a search of its own. Get one event, or a whole program at once, such as every WrestleMania. See [Sports](docs/guide.md#sports).
- **Sports:** the list of past events of a league has a search.
- **Fixed:** a movie's page didn't open, and a show's could fail too, after you matched a release that Cachearr would have ruled out. Pages already affected open again after the update.

## 1.0b1 (2026-12-31)

The first beta of 1.0. To try it, see [Try a beta](docs/install.md#try-a-beta). `latest` stays on 0.9.x until 1.0 is ready. Make a backup first (Settings, under App Backups), because an older version can't open the newer database.

- **Sports, experimental and off by default:** follow leagues, teams, fighters and the Olympics, and Cachearr links their events once they're cached. Turn it on in Settings, under Library. See [Sports](docs/guide.md#sports).
  - Browse, Upcoming, Past, Following and Find Sports in the Library, with events also on Home and in the Calendar and Watch History.
  - A Confidence score for each program says how likely it is that a copy turns up.
  - Choose what to get from each league, and fetch a single past event with one button.
  - Fight cards as separate events or as one event in parts. Scores and winners stay hidden unless you want them.
  - Not there yet for sports: backup copies, upgrades, notifications, and use through the API or MCP server.
- **Sort by** is remembered separately for Movies, TV Shows, Sports and All.
- **Tasks:** Update watch history says "Nothing new" when there was nothing, instead of still showing an older result.

## 0.9.5 (2026-12-31)

- **Fixed:** a movie's page didn't open, and a show's could fail too, after you matched a release that Cachearr would have ruled out. Pages already affected open again after the update.

## 0.9.4 (2026-12-30)

- **A shorter menu:** nine items instead of fifteen. Every page is still there, and old links and bookmarks still work.
  - **Library** replaces Movies and TV Shows. Choose Movies, TV Shows or both at the top.
  - **Requests** also has Wanted, as a second tab.
  - **Admin** has Notifications, File Health, Blacklist, Activity and Tasks. People who can't open it keep Notifications in the menu.
- **Simkl:** mark what you finish as watched on Simkl too. Connect it in My Profile, under Tracking, with a code. Cachearr stays within the limits of a free account.
- **Long histories reach trackers sooner:** the next part goes after 2 minutes instead of up to 15, and My Profile shows how many titles are waiting.
- **Backups while repairs are paused:** movies and episodes that can't be read switch to a backup that can. You can turn this off in Settings, under Timing. See [When repairs are paused](docs/guide.md#when-repairs-are-paused).
- **A hint when Decypharr needs a restart:** File Health says so when a mount refuses files without reading them.
- **Lists:** pick one list to fill the page with its titles, or show all of them in rows. The page now uses the full width of the screen.
- Selected text has a color that suits the theme, and a double-click on a button no longer selects words in the window it opens.

## 0.9.3 (2026-12-30)

- **Lists:** a new page to find something to watch, with one button to open, add or request each title. See [Lists](docs/guide.md#lists).
  - Popular, trending, most watched and most anticipated movies and TV shows from MDBList, with their choices for day, week and month. An admin adds one free MDBList key for everyone and chooses which lists there are. You turn them on or off and put them in order in My Profile, and can add your own MDBList lists.
  - Collections of films that belong together, which you can add or request all at once.
  - Winners and nominees of the Oscars, Golden Globes, BAFTA, Emmys, Cannes, Venice, Berlin, Sundance, Toronto and the Razzies, by year.
- **Paused repairs go on by themselves:** when many files fail at once, Cachearr still pauses repairs. An hour later it now reads those files again. If most are fine, it replaces only the rest. If too many still fail, it asks for your help. **Repair them anyway** now reads every failed file once more right away, and replaces the ones that fail again.
- **Timing:** a new page in Settings to change how often Cachearr checks and searches, how long failed releases stay on the Blacklist, and more, each within a sensible range.
- "Take back" for requests is now called "Remove request".

## 0.9.2 (2026-12-30)

- **Watch history:** Cachearr can keep one history of what you watch on Plex, Emby, Jellyfin and Silo. An admin links people to their accounts, and each person turns it on in My Profile, under Tracking. Only you can see yours. See [Watch history and trackers](docs/guide.md#watch-history-and-trackers).
- **Trackers:** what you finish is marked as watched on MDBList, Scrob and Yamtrack. You can use several at once, and send older history if you like, with or without the titles that have no date.
- **Your Viewing** on Home shows hours and titles for each day, week or month. Choose anything to see what's behind it in the new Watch History page.
- **Watched marks** on posters and episodes, which you can turn off.
- **Alerts about services** are sent only after a second failed check in a row, so a short hiccup no longer sends one. Home and Services still show a problem at once.
- **Previews** need less memory.
- Codes such as `&amp;` in titles and descriptions from TMDB and TheTVDB show as they should. Release names stay exactly as they were uploaded.
- AI apps and scripts can read your own watch history with your API key.

## 0.9.1 (2026-12-30)

- **Home and notifications for each person:** everyone arranges their own Home page and chooses their own notifications in My Profile, which now has tabs. Notification services set up before move to the first admin's profile. Settings keeps the default Home page, the mail server and your own ntfy server.
- **Tasks:** a new page shows everything Cachearr does on a schedule, how it went and when it runs next. You can start a task early.
- **Running times in Interactive search:** see how long each file runs next to how long it should be, with a warning when it's probably the wrong one. It works for torrents and Usenet.
- **Shorter Check folder window:** what's ready to add is one line that opens, renames are in a Preview, and only what needs your choice takes up room.
- **Links from a service's trouble** lead to that service. One with a problem is checked every 5 minutes until it works again.
- **Requests** can show everyone's or only your own. People who can't approve requests see their own, and others' once approved.
- People with the Limited or Read only role no longer see releases, scores and searches on title pages, in Activity or in notifications.
- The Blacklist says more clearly why each release is there and when it can be used again.

## 0.9.0 (2026-12-30)

- **Choose the episode order:** your TV library can follow TheTVDB instead of TMDB, with your own key. Cachearr shows every change first, checks that your media servers use the same order, renames the files, and puts back what people watched. You can switch back at any time. New libraries still follow TMDB. See [Episode order](docs/guide.md#episode-order).
- **Links open the episode:** what's playing, coming up, in the calendar, in Activity, in File Health and in notifications leads to the episode or season, not only to the show.
- The search list on the left no longer lets the page show through.
- Removing shows is faster in large libraries.

## 0.8.6 (2026-12-29)

- The setup wizard and the guides say how to set a TV library to TMDB's episode order in Plex, Emby, Jellyfin and Silo. With another order, some episodes get the wrong title or picture.
- They also say to turn off Emby's Image Capture and Jellyfin's Screen Grabber, which make pictures by reading your videos.

## 0.8.5 (2026-12-29)

- **Safer setup:** a new Cachearr asks for a setup code before anyone can create the admin or restore a backup. The setup script shows it.
- **Safer sign-in:** wrong passwords bring a wait that gets longer, by username and by address. People on your local network don't wait. `docker exec cachearr cachearr unlock <username>` ends the wait from the server.
- App backups ask for your password when you set their password, download one or restore one.
- Changing a webhook's address clears its saved Authorization header. Tailscale's IPv6 addresses no longer count as local.
- Episodes show their cast, crew and scores. The API and MCP server give those too, and say what's inside a file.
- Interactive search says when a Usenet release was tried before, and how that went.

## 0.8.4 (2026-12-29)

- A search bar, Wanted and Blacklist pages, and a skin editor.
- API keys, an API guide, and an MCP server for AI apps. Each can be on everywhere, on for your local network only, or off.
- Check folder works for the whole library, and for folders in a mount.
- Trusted proxies, fewer false doubts about episode numbers, and no more "database is locked" errors.

## 0.8.3 (2026-12-29)

- Matches other sites' episode numbers to TMDB's, with lists from TVmaze and, with your own key, TheTVDB.
- A Metadata page for TMDB, TheTVDB and OMDb.
- Clues for files that may be the wrong episode.

## 0.8.2 (2026-12-29)

- Episodes that come in several files, and adding titles without getting them yet.
- Checks of a file's length and language.
- Scores from IMDb and Rotten Tomatoes through OMDb, and more filters for interactive search.

## 0.8.1 (2026-12-29)

- Learns the order in which releases number their episodes, warns when a season's files follow another order, and fixes it with one button.
- Matches complete series that are numbered straight through, and specials numbered as regular episodes.

## 0.8.0 (2026-12-29)

- Interactive search: see every release, and choose one yourself.
- Matches releases by title, and searches in rounds.

## 0.7 (2026-12-28 and 2026-12-29)

- Naming profiles for folders and files, with a preview and undo.
- Check folder finds files that were added or removed outside Cachearr.
- Streams from your own Usenet provider through Decypharr.
- Searches under a title's other names, and groups single episodes of a season into one search.
- Graphs on Home, and illustrated guides.

## 0.6 (2026-12-28)

- The setup wizard, and a script that writes the Docker files.
- Settings moved to `/srv/config`, and simpler container names.
- Better matching of complete series, specials, and shows with the same name.

## 0.5 (2026-12-28)

- The first versions: movies and shows from TorBox, Real-Debrid and AllDebrid, scores, file checks, backup copies, requests, notifications, encrypted app backups, a calendar, Bazarr, and imports from Sonarr and Radarr.
