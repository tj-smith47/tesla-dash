#!/bin/sh
# Starts Photon from /data, downloading the index first when the volume is
# empty. INDEX_URL picks the region; the default covers the US, Canada and
# Mexico in about 16 GB compressed.
set -eu
url=${INDEX_URL:-https://download1.graphhopper.com/public/north-america/photon-db-north-america-1.0-latest.tar.bz2}
if [ ! -f /data/.complete ]; then
  # A marker file, not the directory, says the index is whole: an
  # interrupted download leaves a directory that would start but miss data.
  rm -rf /data/photon_data
  echo "downloading index from $url"
  wget -q -O - "$url" | pbzip2 -cd | tar x -C /data
  touch /data/.complete
fi
exec java -Xmx"${HEAP:-2g}" -jar /photon.jar serve -listen-ip 0.0.0.0
