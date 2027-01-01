# Programs in the plugin

The plugin carries yt-dlp, Python, mutagen, QuickJS and FFmpeg, and the libraries they need. All of them are packages of [Alpine Linux](https://alpinelinux.org), unchanged. They come from the Go module [hymnarr-programs](https://github.com/Y4JS0N/hymnarr-programs) in the version `go.mod` names, and its checksum is in `go.sum`.

- **Every file** with its source, licence and SHA-256: [SOURCES.md of hymnarr-programs v0.1.0](https://github.com/Y4JS0N/hymnarr-programs/blob/v0.1.0/SOURCES.md)
- **The licence texts:** [licences](https://github.com/Y4JS0N/hymnarr-programs/tree/v0.1.0/licences) in the same place

| Program | Licence | What it does here |
| --- | --- | --- |
| yt-dlp, yt-dlp-ejs | Unlicense | Reads links and downloads songs |
| Python | PSF-2.0 | Runs yt-dlp and mutagen |
| mutagen | GPL-2.0-or-later | Reads and writes the tags |
| QuickJS | MIT | Runs the part of YouTube's script that yt-dlp needs for a working link |
| FFmpeg | GPL-2.0-or-later and LGPL-2.1-or-later | Converts songs and covers and measures the volume |

Other Go code in the plugin: [golang.org/x/sys](https://pkg.go.dev/golang.org/x/sys) (BSD-3-Clause) and Go's standard library (BSD-3-Clause).

The helper's image holds other builds of these programs: see [helper/NOTICE.md](helper/NOTICE.md).
