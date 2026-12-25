"""Write tags into one Opus file. Takes one JSON argument from the helper."""
import base64
import json
import sys

from mutagen.flac import Picture
from mutagen.oggopus import OggOpus

job = json.loads(sys.argv[1])
track = job["track"]
song = OggOpus(job["file"])
song.delete()  # YouTube's own tags (description, category) are noise

tags = {
    "TITLE": track["title"],
    "ARTIST": ", ".join(track["artists"]),
    "ARTISTS": track["artists"],
    "ALBUM": track["album"],
    "ALBUMARTIST": track["album_artist"],
    "DATE": track["date"],
    "TRACKNUMBER": track["number"],
    "DISCNUMBER": track["disc"],
    "ISRC": track["isrc"],
    "GENRE": job["genres"],
    "LYRICS": job["lyrics"],
    # Opus volume tags are 1/256 dB steps from -23 LUFS
    "R128_TRACK_GAIN": round(job["gain"] * 256),
    "SOURCE": job["source"],
}
# Players split words at "$", so "soho bani" would never find "$OHO BANI"
if "$" in tags["ARTIST"] + tags["ALBUMARTIST"]:
    tags["ARTISTSORT"] = tags["ARTIST"].replace("$", "S")
    tags["ALBUMARTISTSORT"] = tags["ALBUMARTIST"].replace("$", "S")
for key, value in tags.items():
    if value or key == "R128_TRACK_GAIN":
        song[key] = [str(v) for v in value] if isinstance(value, list) else str(value)

if job["cover"]:
    data = open(job["cover"], "rb").read()
    if data[:3] == b"\xff\xd8\xff" or data[:4] == b"\x89PNG":
        picture = Picture()
        picture.type, picture.data = 3, data
        picture.mime = "image/jpeg" if data[0] == 0xFF else "image/png"
        song["METADATA_BLOCK_PICTURE"] = base64.b64encode(picture.write()).decode()
song.save()
