# Hymnarr for HolyArrs

Keeps a music library in step with playlists on Spotify and YouTube. Paste a link in HolyArrs; new songs are found on YouTube, tagged and filed. If the Plugins page of HolyArrs does not list it yet, [Development](#development) says how to install it by hand.

- **Reads** playlists, albums and songs from Spotify, YouTube, SoundCloud and Bandcamp, and all songs of an artist on Spotify.
- **Only adds.** A song taken off a playlist stays. A song you deleted from the library is not fetched again unless you ask for it.
- **Takes no wrong song.** Remixes, live and sped up versions are told apart. When no upload is a sure match, the page shows the closest one and you decide.
- **Knows what you have.** Songs already in the library, from Lidarr for example, are used as they are. Before a download, MusicBrainz is asked whether a song is there under another name.
- **Shows doubles.** Lists songs that are in the library more than once, with folder, length and size. It never deletes one.
- **Files like Lidarr:** `Artist/Album (Year)/01 Title.opus`, or `Artist/Singles` for songs without an album. No file is ever replaced.
- **Tags** cover, synced lyrics, genre and volume, and writes `.m3u` playlists.

## Set up

You need HolyArrs 1.4 or newer in Docker, on a computer with an Intel, AMD or ARM processor, and about 250 MB of free space. HolyArrs must see your music folder and be allowed to write there.

1. **Install Hymnarr** on the Plugins page of HolyArrs and choose your **music folder**, the one that holds your artist folders. Leave the other folder empty.
2. Is the music folder still empty? Then turn on **My music folder is still empty** in the plugin's settings.
3. For **Spotify links**, make a free app at [developer.spotify.com](https://developer.spotify.com/dashboard) and enter its id and secret in the settings. Other links need no account.
4. Open Hymnarr and paste a link.

Everything Hymnarr needs is in the plugin. Downloads go out directly through HolyArrs. To send them through a VPN or a proxy of your own, use [the helper](#with-the-helper) instead.

YouTube changes often, and then yt-dlp needs an update. It comes with the next version of the plugin, which HolyArrs has to check first. The helper's image is built anew every week, so it is usually faster.

## From the helper to the plugin

Until 0.1.18 Hymnarr always needed a helper container. It still works as before, and you can keep it. To do without it:

1. Update the helper and the plugin to 0.2.0 or newer.
2. Enter your Spotify key in the plugin's settings, if you have one, and choose your music folder for the plugin **as well as** the shared folder. It must be the same music folder the helper uses.
3. Open Hymnarr and press **Move the work here**.
4. Once the page says that the work has moved, remove the helper container and take the shared folder away from the plugin.

Links, removed songs, playlists and downloads on their way come along, and nothing is downloaded twice. The two never work at the same time. Is your helper behind a VPN? Then keep it, as the plugin does not go through that VPN.

If the helper wrote its playlists to a folder outside your music folder, the plugin writes them into the music folder from then on. It does not replace playlists you made yourself.

To go back to the helper:

1. Take the music folder away from the plugin, and keep the shared folder.
2. Delete the file `moved` in the helper's `state` folder. In the shared folder, delete the file `inside` and, if it is there, the folder `moved`.
3. Restart the helper.

It goes on from where it stopped, without what happened in the plugin since. If you remove the plugin, its links and its list of removed songs are gone; go back to the helper this way and move again to get the helper's back. If you move to the plugin again later, downloads that still waited in the plugin are kept in `plugins/hymnarr/data/inbox-before-1` in the config folder of HolyArrs.

## With the helper

The helper is a container that does the work instead of the plugin. The two talk through one shared folder and open no port. The steps are for Docker Compose; without it, see [docker run](#docker-run) and [Unraid](#unraid). It runs on 64-bit Intel, AMD and ARM processors.

HolyArrs and the helper must run as the **same user**, or they cannot read each other's files. That is the `PUID` and `PGID` of HolyArrs: usually `1000:1000`, on Unraid `99:100`, on Synology often `1026:100` (`id <user>` shows it). Use yours wherever `1000:1000` stands below.

**1. Make the folders** next to your `compose.yml`, as that user. If Docker or root makes them, the helper cannot write there and stops; `sudo chown -R 1000:1000 hymnarr` puts that right.

```sh
mkdir -p hymnarr/desk hymnarr/state hymnarr/inbox
```

**2. Add the helper** to `compose.yml`, and give HolyArrs the `desk` folder too. Change `/path/to/music` to the folder that holds your artist folders. It must exist, and that user must be allowed to write there; on Synology you set that under Control Panel > Shared Folder > Edit > Permissions.

```yaml
services:
  holyarrs:                       # you have this already; add the one line
    volumes:
      - ./hymnarr/desk:/desk

  hymnarr-helper:
    image: ghcr.io/y4js0n/hymnarr-helper
    restart: unless-stopped
    user: "1000:1000"             # PUID and PGID of HolyArrs
    environment:
      SPOTIFY_CLIENT_ID: ""       # only for Spotify links, see below
      SPOTIFY_CLIENT_SECRET: ""
    command: serve -file -playlists /music -up .
    volumes:
      - ./hymnarr/desk:/desk      # shared with the plugin
      - ./hymnarr/state:/state    # what it remembers
      - ./hymnarr/inbox:/inbox    # downloads on their way
      - /path/to/music:/music
```

Is your music folder still empty? Then add `-new-library` to the end of `command`.

**3. Start it** with `docker compose up -d`.

**4. Install Hymnarr** on the Plugins page of HolyArrs and choose `/desk` as the folder shared with the helper. Leave the music folder empty. Open Hymnarr and paste a link.

### docker run

Make the folders and start the helper:

```sh
sudo mkdir -p /srv/hymnarr/desk /srv/hymnarr/state /srv/hymnarr/inbox
sudo chown -R 1000:1000 /srv/hymnarr
docker run -d --name hymnarr-helper --restart unless-stopped \
  --user 1000:1000 \
  -e SPOTIFY_CLIENT_ID="" -e SPOTIFY_CLIENT_SECRET="" \
  -v /srv/hymnarr/desk:/desk \
  -v /srv/hymnarr/state:/state \
  -v /srv/hymnarr/inbox:/inbox \
  -v /path/to/music:/music \
  ghcr.io/y4js0n/hymnarr-helper serve -file -playlists /music -up .
```

Then remove the HolyArrs container and start it again with your usual command plus `-v /srv/hymnarr/desk:/desk`. Go on with step 4.

### Unraid

1. In the Unraid terminal: `mkdir -p /mnt/user/appdata/hymnarr/{desk,state,inbox} && chown -R 99:100 /mnt/user/appdata/hymnarr`
2. Edit the HolyArrs container and add a path: container `/desk`, host `/mnt/user/appdata/hymnarr/desk`, read and write.
3. Add a container named `hymnarr-helper` and turn on the advanced view:
   - Repository: `ghcr.io/y4js0n/hymnarr-helper`
   - Extra Parameters: `--user 99:100`
   - Post Arguments: `serve -file -playlists /music -up .`
   - Paths: `/desk`, `/state` and `/inbox` to the three folders from step 1, and `/music` to your music folder
   - Variables, only for Spotify links: `SPOTIFY_CLIENT_ID` and `SPOTIFY_CLIENT_SECRET`
4. Turn on its auto-start and go on with step 4 above.

### Good to know

**Spotify links** need a free key: make an app at [developer.spotify.com](https://developer.spotify.com/dashboard). The plugin has it in its settings, and the helper in `compose.yml`. A Bandcamp page that leads to the artist's own website is not followed.

**Updates of the helper:** `docker compose pull && docker compose up -d`. The image is built again every week with the newest yt-dlp; a version such as `:0.2.0` stays as it was. If downloads start to fail, update first. With `docker run`: `docker pull ghcr.io/y4js0n/hymnarr-helper`, `docker rm -f hymnarr-helper`, then the command from above again.

**Removing the plugin does not stop a helper**; it goes on downloading. Stop it with `docker compose rm -sf hymnarr-helper` and take it out of `compose.yml`, or with `docker rm -f hymnarr-helper`. On Unraid, remove its container. Your music and playlists stay.

**Something wrong?** The log of HolyArrs says what, under the name of the plugin. With the helper, `docker compose logs hymnarr-helper` (or `docker logs hymnarr-helper`) says it. "Cannot write to the folder" and "the settings cannot be read" mostly mean that the two run as different users.

**"The site is refusing Hymnarr for now"?** Its bot check turned the download away. Since September 2026 Bandcamp does that to yt-dlp for many people, with and without a VPN ([yt-dlp #17618](https://github.com/yt-dlp/yt-dlp/issues/17618)), so Bandcamp links may not work at the moment. Hymnarr does not get around such checks; it tries again later, and waits longer each time a song is refused.

**"Could not read part of the library"?** The page names what Hymnarr may not read. It goes on without those folders, and songs it knew there still count as yours. Give the user of HolyArrs, or of the helper, the right to read them. If too much is locked, it downloads nothing until you do. Recycle bins and other system folders of a NAS, such as `#recycle` and `@eaDir`, are passed over, and so is everything that starts with a dot. Hymnarr does not follow links inside the music folder: if an artist folder is only a link to another place, the first two new songs for it wait in the inbox, and the rest are not downloaded until it is a real folder.

**White page, or "could not load its own files"?** A login page in front of HolyArrs, such as Authelia or Tinyauth, stops the page's files: HolyArrs shows plugin pages in a closed frame, which sends no login cookies. Let the path `/api/v1/plugin-page-files/` through without that login. HolyArrs protects those files with a random address of its own.

**"Is this the same song?"** An older version took a file in your library for the song you wanted, and the newer one is not sure any more. You decide; nothing is downloaded until then.

## Where the playlists go

The `.m3u` files lie directly in the music folder, beside the artist folders. HolyArrs takes every folder there for an artist, so the playlists get none of their own. Do not use a folder that starts with a dot: Navidrome, Jellyfin and Lyrion skip those, and the playlists with them. Plex does not import `.m3u` files by itself, wherever they are.

**Set up with `-playlists /music/_playlists`?** That keeps working. `_playlists` then shows up when HolyArrs scans the music folder; just do not add it as an artist. If you would rather have them directly in the music folder, let Hymnarr write them anew:

1. Stop the helper.
2. Move the whole folder `_playlists` out of the music folder and keep it as a copy.
3. Delete these playlists in Navidrome, if you use it: it keeps them even when their files are gone. Stars and changes you made to them there are lost. If you set its `PlaylistsPath`, change that to `.`.
4. Change the end of `command` to `-playlists /music -up .`, start the helper and press **Sync now** in Hymnarr.

Hymnarr writes only the playlists whose links it still has. If the folder also holds others, or some you changed by hand, better leave everything as it is: the paths in those files fit only the old folder.

Do not change `command` alone: the old files would stay, and every playlist would be there twice.

## Connection and pace

The plugin itself always goes out through HolyArrs. It cannot use your own proxy, and with one entered it downloads nothing rather than go out without it.

The plugin's settings in HolyArrs also decide how the helper reaches the internet. It connects **directly** unless you enter a **proxy** (`http://` or `socks5://`), such as the one of a VPN container. With a proxy set, everything the helper does goes through it, and it stops rather than connect without it. The address, with its password, is in `desk/settings.json`, which only the user of HolyArrs and the helper can read; delete that file once you have removed Hymnarr and stopped the helper. You can also put the whole helper into a VPN container's network with `network_mode: container:<name>` and leave the proxy empty.

YouTube refuses many VPN addresses, and any address that asks too fast. The settings for songs per sync, the pause between songs and the time between syncs keep it slow.

## Options of the helper

These go to the end of `command` (the end of the `docker run` line, or Post Arguments on Unraid). A folder or file you name must also be under `volumes`, as the helper sees nothing else. `docker compose run --rm hymnarr-helper serve -h` lists them all, such as `-dry` to download nothing, and `-sources` and `-archive` to take over the lists of spotdl and yt-dlp. How many songs and how often is set in the plugin.

- `-take-over`: replace `.m3u` files another program wrote, if they are named like a playlist here. This happens once for each playlist. Without it they stay as they are.
- `-no-musicbrainz`: do not ask MusicBrainz about songs that seem to be missing.
- `-new-library`: start with an empty library. Without it the helper takes an empty library folder for a disk that is not mounted, and downloads nothing.
- `-removed <folder>`: songs in this folder are never fetched again, even after it is emptied or deleted. It may be given several times.

## Development

`go test ./...` needs nothing else. The plugin is in the root folder, the helper in `cmd/helper` and `helper`, and the work both can do in `internal/work`. The programs the plugin carries come from [hymnarr-programs](https://github.com/Y4JS0N/hymnarr-programs).

- **Helper:** `docker build -f helper/Dockerfile -t hymnarr-helper .`, then `helper/check.sh hymnarr-helper` starts it once without internet and tries the page in both languages. `helper/sites.sh hymnarr-helper` reads a link from each real site; GitHub does that each week.
- **Plugin:** `CGO_ENABLED=0 go build -o plugin .`, put it with `holyarrs-plugin.json` and `icon.svg` into `<config>/plugins/_dev/hymnarr/`, and turn on developer mode on the Plugins page, install it there and choose your music folder.
- **Images:** GitHub builds `:edge` from main, and `:latest` from the newest version tag.

[EDGE-CASES.md](EDGE-CASES.md) lists the odd situations it handles.

Written with Claude.

## Websites it uses

Hymnarr calls Spotify, YouTube and YouTube Music, LRCLIB for lyrics, Deezer for genres and MusicBrainz to recognise songs, and SoundCloud or Bandcamp when a link is from there. Covers come from the site the song is from.

## Use it lawfully

Hymnarr is for private use, and only for music you are allowed to copy. What is allowed depends on where you live, and the terms of the sites count too: YouTube's do not allow downloads. You are responsible for what you download. Hymnarr holds no music, and it is not connected to or approved by Spotify, YouTube, SoundCloud, Bandcamp or any other site it uses.

## Licence

Copyright © 2026 Y4JS0N. [AGPL-3.0-only](LICENSE). The plugin and the helper's image also hold other programs with licences of their own: see [SOURCES.md](SOURCES.md) and [helper/NOTICE.md](helper/NOTICE.md).
