"""Read the tags of the songs named on standard input, one JSON path per line."""
import json
import re
import sys
from concurrent.futures import ThreadPoolExecutor

import mutagen

UPLOAD = re.compile(r"(?:youtu\.be/|[?&]v=)([A-Za-z0-9_-]{11})")
SPOTIFY = re.compile(r"open\.spotify\.com/(?:intl-\w+/)?track/([A-Za-z0-9]{22})")
NAMES = {
    "title": ("title", "\xa9nam", "TIT2"),
    "artist": ("artist", "\xa9ART", "TPE1"),
    "artists": ("artists", "TXXX:ARTISTS", "TXXX:Artists", "----:com.apple.iTunes:ARTISTS"),
    "genres": ("genre", "\xa9gen", "TCON"),
    "isrc": ("isrc", "TSRC", "----:com.apple.iTunes:ISRC"),
    "source": ("source", "purl", "comment", "woas", "TXXX:purl", "TXXX:comment", "\xa9cmt"),
    # spotDL notes here which song it was asked for
    "spotify": ("woas", "WOAS", "----:spotdl:WOAS"),
}


def values(tags, names):
    for name in names:
        try:
            found = tags.get(name)
        except (KeyError, ValueError):
            continue
        if found is None:
            continue
        found = getattr(found, "text", None) or getattr(found, "url", found)
        found = found if isinstance(found, (list, tuple)) else [found]
        found = [v.decode("utf-8", "replace") if isinstance(v, bytes) else str(v) for v in found]
        if any(v.strip() for v in found):
            yield [v.strip() for v in found if v.strip()]


def disk(error):
    """Whether the disk failed, and not the song. mutagen wraps such errors."""
    while error and not isinstance(error, OSError):
        error = error.__cause__ or error.__context__
    return error is not None


def read(line):
    path = json.loads(line)
    out = {"path": path}
    try:
        song = mutagen.File(path)
        if song is None:
            raise ValueError("not a song")
        tags = song.tags or {}
        first = lambda key: next(values(tags, NAMES[key]), [])
        out["seconds"] = song.info.length
        out["title"] = " ".join(first("title"))
        out["artists"] = first("artists") or first("artist")
        out["genres"] = first("genres")
        out["isrc"] = next(iter(first("isrc")), "")
        for key, link, names in ("upload", UPLOAD, "source"), ("spotify", SPOTIFY, "spotify"):
            ids = (link.search(v) for vs in values(tags, NAMES[names]) for v in vs)
            out[key] = next((m[1] for m in ids if m), "")
    except Exception as error:
        out["error"] = str(error) or type(error).__name__
        out["unread"] = disk(error)
    return json.dumps(out)


# On a network share nearly all the time goes into waiting for answers.
with ThreadPoolExecutor(12) as pool:
    for answer in pool.map(read, sys.stdin):
        print(answer, flush=True)
