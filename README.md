# Music Links for HolyArrs

Keeps a music library in step with playlists on Spotify and YouTube. Paste a link in HolyArrs; new songs are found on YouTube, tagged and filed. Work in progress, not published yet.

- **Reads** playlists, albums and songs from Spotify, YouTube, SoundCloud and Bandcamp, and all songs of an artist on Spotify.
- **Only adds.** A song taken off a playlist stays. A song you deleted from the library is not fetched again unless you ask for it.
- **Takes no wrong song.** Remixes, live and sped up versions are told apart. When no upload is a sure match, the page shows the closest one and you decide.
- **Knows what you have.** Songs already in the library, from Lidarr for example, are used as they are.
- **Shows doubles.** Lists songs that are in the library more than once, with folder, length and size. It never deletes one.
- **Files like Lidarr:** `Artist/Album (Year)/01 Title.opus`, or `Artist/Singles` for songs without an album. No file is ever replaced.
- **Tags** cover, synced lyrics, genre and volume, and writes `.m3u` playlists.

## Two parts

A HolyArrs plugin may not run other programs, and downloading needs yt-dlp and ffmpeg. So there is a **plugin**, which is the page, and a **helper**, a container that does the work. They talk through one shared folder and open no port.

```yaml
services:
  holyarrs:
    volumes:
      - ./desk:/desk            # shared folder
  music-links-helper:
    build: { context: ., dockerfile: helper/Dockerfile }
    user: "1000:1000"           # the same user as HolyArrs
    environment: [SPOTIFY_CLIENT_ID, SPOTIFY_CLIENT_SECRET]
    command: serve -file -playlists /music/_playlists
    volumes:
      - ./desk:/desk
      - ./state:/state          # what it remembers
      - ./inbox:/inbox          # downloads on their way
      - /path/to/music:/music
```

For Spotify links, make an app at [developer.spotify.com](https://developer.spotify.com/dashboard) and pass its id and secret. Other links need no account.

Then build the plugin with `CGO_ENABLED=0 go build -o plugin .`, put it with `holyarrs-plugin.json` into `<config>/plugins/_dev/music-links/`, turn on developer mode on the Plugins page, install it and choose `/desk` as its folder.

## Connection and pace

The plugin's settings in HolyArrs decide how the helper reaches the internet. It connects **directly** unless you enter a **proxy** (`http://` or `socks5://`), such as the one of a VPN container. With a proxy set, everything the helper does goes through it, and it stops rather than connect without it. You can also put the whole helper into a VPN container's network with `network_mode: container:<name>` and leave the proxy empty.

YouTube refuses many VPN addresses, and any address that asks too fast. The settings for songs per sync, the pause between songs and the time between syncs keep it slow.

## Options

`helper serve -h` lists every option, such as `-every`, `-limit`, `-dry`, and `-sources` and `-archive` to take over the lists of spotdl and yt-dlp.

- `-take-over`: replace `.m3u` files another program wrote, if they are named like a playlist here. Without it they stay as they are.
- `-new-library`: start with an empty library. Without it the helper takes an empty library folder for a disk that is not mounted, and stops.
- `-removed <folder>`: songs in this folder are never fetched again, even after it is emptied or deleted. It may be given several times.

## Development

`go test ./...` needs nothing else. The plugin is in the root folder, the helper in `cmd/helper` and `helper`. Written with Claude.

## Websites it uses

The plugin calls none. The helper calls Spotify, YouTube and YouTube Music, LRCLIB for lyrics and Deezer for genres, and SoundCloud or Bandcamp when a link is from there. Covers come from the site the song is from.

## Licence

[AGPL-3.0](LICENSE)
