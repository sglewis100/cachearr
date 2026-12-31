# Privacy policy

*Last updated: December 30, 2026*

Cachearr is free software that you run on your own server. **The project never receives your data.** There's no Cachearr account and no Cachearr server, and the app sends no usage data, statistics or crash reports to anyone.

In this policy, "the project" is Cachearr's maintainer, [sglewis100 on GitHub](https://github.com/sglewis100). "The admin" is whoever runs a copy of Cachearr.

## What your copy keeps

All of this stays on your own server, in Cachearr's data folder:

| What | How it's kept |
|---|---|
| **Each person's** username, and their name and email address if they're entered | In Cachearr's database |
| **Passwords** | Only as a hash (Argon2id), which can't be turned back into the password |
| **Two-step sign-in, API keys and sign-ins** | The two-step secret is encrypted. Recovery keys, API keys and sign-ins are kept only as hashes |
| **Keys and passwords for your services**, such as TorBox or Plex | Encrypted (AES-256-GCM). The key is in the file `secret.key`, in the same folder |
| **Your library:** titles, linked files, search results, requests and settings | In the database |
| **History:** who did what, and when | In the database |
| **Watch history**, only for people who turn it on: what they watched, when, on which media server and device, and for how long | In the database. Keys for trackers are encrypted |

Cachearr asks your media server what's playing, so it doesn't replace a file someone is watching. It uses the title and how far along it is, and doesn't keep it.

A watch history is kept only for someone who turned it on in My Profile. Cachearr's pages show it to nobody else, admins included. Like everything in the database, someone with access to the server's files could read it.

Failed sign-ins are counted by network address for a short time, to slow down guessing.

**In your browser,** Cachearr keeps one cookie that signs you in, one that recognizes a browser you've used before, and your choices for how pages look. It has no ads and no tracking, and its pages load nothing from other sites.

## What it sends, and to whom

Cachearr contacts only the services below, and only if you use them. As with any website, each one also sees your server's internet address. Each has its own privacy policy.

| Service | What Cachearr sends |
|---|---|
| **TorBox, Real-Debrid, AllDebrid** | Your API key for that service, and the identifiers of releases it asks about or adds. See below for TorBox |
| **Prowlarr, Jackett, NZBHydra2, Rats Search** | The title, year, season or ID to search for. They pass it on to your indexers. For some files, Cachearr contacts the indexer's site itself |
| **Decypharr, rdt-client** | The releases to add |
| **Plex, Jellyfin, Emby, Silo, Bazarr, Sonarr, Radarr** | Your key for that app, and requests about your library |
| **TMDB** | Your key, the titles you look up and their ID numbers. Cachearr fetches the pictures too |
| **TVmaze** | A show's public ID number |
| **Sportarr**, for sports | What you search for, and the ID numbers of the leagues you follow. Only if you turn sports on. Its data and pictures come from **TheSportsDB**, so Cachearr may fetch a picture there, which sends only its address |
| **TheTVDB, OMDb** | Your key, and public ID numbers. Only if you add a key |
| **MDBList** for lists | Your server's key for it, and which lists to show. For someone's own lists, that person's key |
| **Notifications** (email, ntfy, Apprise) | The message, and the address or topic it goes to |
| **Trackers** (MDBList, Simkl, Scrob, Yamtrack) | Your key or sign-in for it, and the ID numbers of what you finished with the time. Only the ones you connect yourself |
| **Backups** you store elsewhere | An encrypted copy of Cachearr's data, which only your backup password opens |
| **Apps you give an API key**, such as scripts or AI apps | Whatever they ask for, within what that key allows |

### TorBox

With your TorBox API key, Cachearr:

- reads your plan and when it ends
- asks whether releases are in TorBox's cache
- looks through the list of items in your account, to see whether one is still there
- adds releases you or your settings asked for, itself or through Decypharr
- reads small parts of linked files through your mount, to check that they still work.

What it learns is used only to run your own library. It's never sold, used for advertising, used to train AI models, or shared with the project or with other people's copies of Cachearr. Cachearr never deletes anything from your TorBox account.

## How long it's kept

- **Sign-ins** end after 30 days without use, and **notifications in the app** are removed after 90 days.
- **Your library, requests and history** stay until you remove them or delete Cachearr's data.
- **A watch history** stays until its owner removes entries or deletes all of it. Trackers keep what they were sent.
- **A person who is deleted** loses their account, sign-ins, API keys, notification settings, watch history and trackers right away. Requests that were already decided, and the history, keep their username and name.
- **A service you remove** is deleted together with its key.
- **Backups** keep what was in them until they're deleted.

To erase everything, stop Cachearr and delete its data folder and its backups. You can also cancel its API key in your account at each service.

## If someone else runs the Cachearr you use

The admin decides what's kept and who can see it. Admins can see the names, email addresses, requests and history of the people who use it, but not what they watched. Ask them to see, correct or delete your details. The project can't, because it has no access.

If you're the admin, privacy laws may apply to you when you let others in.

## On GitHub

The code, the downloads and the issues are on GitHub, which has its [own privacy statement](https://docs.github.com/en/site-policy/privacy-policies/github-general-privacy-statement). The project sees GitHub's totals, such as the number of downloads, and whatever people write there. Issues are public, so leave out keys, passwords, addresses and names.

## Security problems

[SECURITY.md](../SECURITY.md) says how to report one privately. If a problem in Cachearr could have exposed people's keys or data, the project says so publicly on GitHub, with what to do about it, and tells the services it concerns.

## Changes and questions

Changes to this policy appear on this page, and GitHub keeps every earlier version. For questions, [open an issue](https://github.com/sglewis100/cachearr/issues).
