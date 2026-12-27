# Hymnarr for HolyArrs

Keeps a music library in step with playlists on Spotify and YouTube. Paste a link in HolyArrs; new songs are found on YouTube, tagged and filed. If the Plugins page of HolyArrs does not list it yet, [Development](#development) says how to install it by hand.

- **Reads** playlists, albums and songs from Spotify, YouTube, SoundCloud and Bandcamp, and all songs of an artist on Spotify.
- **Only adds.** A song taken off a playlist stays. A song you deleted from the library is not fetched again unless you ask for it.
- **Takes no wrong song.** Remixes, live and sped up versions are told apart. When no upload is a sure match, the page shows the closest one and you decide.
- **Knows what you have.** Songs already in the library, from Lidarr for example, are used as they are.
- **Shows doubles.** Lists songs that are in the library more than once, with folder, length and size. It never deletes one.
- **Files like Lidarr:** `Artist/Album (Year)/01 Title.opus`, or `Artist/Singles` for songs without an album. No file is ever replaced.
- **Tags** cover, synced lyrics, genre and volume, and writes `.m3u` playlists.

## Two parts

A HolyArrs plugin may not bring other programs along, and downloading needs yt-dlp and ffmpeg. So there is a **plugin**, which is the page, and a **helper**, a container that does the work. They talk through one shared folder and open no port.

## Set up

You need HolyArrs 1.4 or newer in Docker, on a computer with a 64-bit Intel, AMD or ARM processor.

**1. Make the folders** next to your `compose.yml`, as the user HolyArrs runs as (its `PUID`, usually 1000). If Docker or root makes them, the helper cannot write there and stops; `sudo chown -R 1000:1000 hymnarr` puts that right.

```sh
mkdir -p hymnarr/desk hymnarr/state hymnarr/inbox
```

**2. Add the helper** to `compose.yml`, and give HolyArrs the `desk` folder too. Change `/path/to/music` to your music folder, which must exist and belong to the same user.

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
    command: serve -file -playlists /music/_playlists
    volumes:
      - ./hymnarr/desk:/desk      # shared with the plugin
      - ./hymnarr/state:/state    # what it remembers
      - ./hymnarr/inbox:/inbox    # downloads on their way
      - /path/to/music:/music
```

Is your music folder still empty? Then add `-new-library` to the end of `command`.

**3. Start it** with `docker compose up -d`.

**4. Install Hymnarr** on the Plugins page of HolyArrs and choose `/desk` as its folder. Open Hymnarr and paste a link.

**Spotify links** need a free key: make an app at [developer.spotify.com](https://developer.spotify.com/dashboard) and enter its id and secret above. Other links need no account. A Bandcamp page that leads to the artist's own website is not followed.

**Updates:** `docker compose pull && docker compose up -d`. The image is built again every week with the newest yt-dlp; a version such as `:0.1.5` stays as it was. If downloads start to fail, update first.

**Something wrong?** `docker compose logs hymnarr-helper` says what.

**White page, or "could not load its own files"?** A login page in front of HolyArrs, such as Authelia or Tinyauth, stops the page's files: HolyArrs shows plugin pages in a closed frame, which sends no login cookies. Let the path `/api/v1/plugin-page-files/` through without that login. HolyArrs protects those files with a random address of its own.

## Connection and pace

The plugin's settings in HolyArrs decide how the helper reaches the internet. It connects **directly** unless you enter a **proxy** (`http://` or `socks5://`), such as the one of a VPN container. With a proxy set, everything the helper does goes through it, and it stops rather than connect without it. The address, with its password, is in `desk/settings.json`, which only the user of HolyArrs and the helper can read; delete that file if you remove Hymnarr. You can also put the whole helper into a VPN container's network with `network_mode: container:<name>` and leave the proxy empty.

YouTube refuses many VPN addresses, and any address that asks too fast. The settings for songs per sync, the pause between songs and the time between syncs keep it slow.

## Options

These go to the end of `command`. `docker compose run --rm hymnarr-helper serve -h` lists them all, such as `-dry` to download nothing, and `-sources` and `-archive` to take over the lists of spotdl and yt-dlp. How many songs and how often is set in the plugin.

- `-take-over`: replace `.m3u` files another program wrote, if they are named like a playlist here. This happens once for each playlist. Without it they stay as they are.
- `-new-library`: start with an empty library. Without it the helper takes an empty library folder for a disk that is not mounted, and stops.
- `-removed <folder>`: songs in this folder are never fetched again, even after it is emptied or deleted. It may be given several times.

## Development

`go test ./...` needs nothing else. The plugin is in the root folder, the helper in `cmd/helper` and `helper`.

- **Helper:** `docker build -f helper/Dockerfile -t hymnarr-helper .`, then `helper/check.sh hymnarr-helper` starts it once without internet.
- **Plugin:** `CGO_ENABLED=0 go build -o plugin .`, put it with `holyarrs-plugin.json` and `icon.svg` into `<config>/plugins/_dev/hymnarr/`, and turn on developer mode on the Plugins page, install it there and choose `/desk`.
- **Images:** GitHub builds `:edge` from main, and `:latest` from the newest version tag.

Written with Claude.

## Websites it uses

The plugin calls none. The helper calls Spotify, YouTube and YouTube Music, LRCLIB for lyrics and Deezer for genres, and SoundCloud or Bandcamp when a link is from there. Covers come from the site the song is from.

## Use it lawfully

Hymnarr is for private use, and only for music you are allowed to copy. What is allowed depends on where you live, and the terms of the sites count too: YouTube's do not allow downloads. You are responsible for what you download. Hymnarr holds no music, and it is not connected to or approved by Spotify, YouTube, SoundCloud, Bandcamp or any other site it uses.

## Licence

Copyright © 2026 Y4JS0N. [AGPL-3.0-only](LICENSE). The helper's image also holds other programs with [licences of their own](helper/NOTICE.md).
