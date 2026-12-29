#!/bin/bash
# check.sh <image>: starts a built image as a new user would, without internet.
set -euo pipefail
image=$1 dir=$(mktemp -d) name=hymnarr-check-$$
trap 'docker rm -f "$name" >/dev/null 2>&1 || true; rm -rf "$dir"' EXIT
mkdir "$dir"/{desk,state,inbox,music}
run() { docker run --rm --network none --user "$(id -u):$(id -g)" -v "$dir/music:/music" --entrypoint "$1" "$image" "${@:2}"; }

run yt-dlp --version
run deno --version
run python -c 'import mutagen, curl_cffi, yt_dlp_ejs'
here=$(cd "$(dirname "$0")" && pwd)
docker run --rm --network none -v "$here:/helper:ro" -v "$here/../web:/web:ro" --entrypoint deno "$image" run --allow-read /helper/page_test.js /web
run ffmpeg -loglevel error -f lavfi -i sine=duration=1 -metadata title=Test -metadata artist=Test /music/test.opus

docker run -d --name "$name" --network none --user "$(id -u):$(id -g)" \
  -v "$dir/desk:/desk" -v "$dir/state:/state" -v "$dir/inbox:/inbox" -v "$dir/music:/music" \
  "$image" serve -file -playlists /music -up . >/dev/null
for _ in $(seq 30); do
  if grep -q '"title": *"Test"' "$dir/state/library.json" 2>/dev/null &&
    grep -q '"running": *false' "$dir/desk/status.json" && ! grep -q '"error"' "$dir/desk/status.json"; then
    echo "the helper started and read the library"
    exit 0
  fi
  sleep 1
done
docker logs "$name"
echo "the helper did not read the library" >&2
exit 1
