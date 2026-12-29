#!/bin/bash
# sites.sh <image>: reads one link of each site that needs no key. A site that
# refuses this address is only a warning, as many refuse data centres.
set -uo pipefail
bad=0
while read -r site link; do
  if out=$(docker run --rm ${NETWORK:+--network "$NETWORK"} "$1" read "$link" 2>&1) && grep -q '"title":"[^"]' <<<"$out"; then
    echo "$site: fine"
  elif grep -q 'refuses this internet address' <<<"$out"; then
    echo "::warning::$site refuses this address"
  else
    echo "::error::$site: ${out:0:300}"
    bad=1
  fi
done <<'LINKS'
YouTube https://www.youtube.com/watch?v=dQw4w9WgXcQ
SoundCloud https://soundcloud.com/forss/flickermood
Bandcamp https://youtube-dl.bandcamp.com/track/youtube-dl-test-song
LINKS
exit $bad
