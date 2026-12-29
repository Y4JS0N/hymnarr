"""Write tags into one Opus file. The helper sends the job as JSON on standard input,
as lyrics can be longer than an argument may be."""
import base64
import json
import sys

from mutagen.flac import Picture
from mutagen.oggopus import OggOpus

job = json.load(sys.stdin.buffer)
track = job["track"]
song = OggOpus(job["file"])
names_only = job.get("names_only", False)
if not names_only:
    song.delete()  # YouTube's own tags (description, category) are noise

names = {
    "TITLE": track["title"],
    "ARTIST": ", ".join(track["artists"]),
    "ARTISTS": track["artists"],
    "ALBUMARTIST": track["album_artist"],
}
tags = names if names_only else {
    **names,
    "ALBUM": track["album"],
    "DATE": track["date"],
    "TRACKNUMBER": track["number"],
    "DISCNUMBER": track["disc"],
    "ISRC": track["isrc"],
    "MUSICBRAINZ_TRACKID": track.get("recording"),
    "GENRE": job["genres"],
    "LYRICS": job["lyrics"],
    # Opus volume tags are 1/256 dB steps from -23 LUFS
    "R128_TRACK_GAIN": round(job["gain"] * 256),
    "SOURCE": job["source"],
}
# Players split words at "$", so "asap" would never find "A$AP"
if "$" in tags["ARTIST"] + tags["ALBUMARTIST"]:
    tags["ARTISTSORT"] = tags["ARTIST"].replace("$", "S")
    tags["ALBUMARTISTSORT"] = tags["ALBUMARTIST"].replace("$", "S")
elif names_only:
    for key in ("ARTISTSORT", "ALBUMARTISTSORT"):
        song.pop(key, None)
for key, value in tags.items():
    if value or key == "R128_TRACK_GAIN":
        song[key] = [str(v) for v in value] if isinstance(value, list) else str(value)

if job.get("cover"):
    try:
        with open(job["cover"], "rb") as file:
            data = file.read()
    except OSError:
        data = b""  # ffmpeg can end well without having made a picture
    if data[:3] == b"\xff\xd8\xff" or data[:4] == b"\x89PNG":
        picture = Picture()
        picture.type, picture.data = 3, data
        picture.mime = "image/jpeg" if data[0] == 0xFF else "image/png"
        song["METADATA_BLOCK_PICTURE"] = base64.b64encode(picture.write()).decode()
song.save()
