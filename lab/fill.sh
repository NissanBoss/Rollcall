#!/usr/bin/env bash
# Runs a real Immich, gives it a small library over two "days", and keeps the
# folder it leaves behind each time in work/day1 and work/day2.
#
#   IMMICH=v3.4.2 bash lab/fill.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$here/../work" && cd "$here/../work"
work=$PWD

export IMMICH=${IMMICH:-v3.4.2} DATA=$work/live EXT=$work/ext
case $IMMICH in
  v1.*)
    export MEDIA=/usr/src/app/upload POSTGRES=docker.io/tensorchord/pgvecto-rs:pg14-v0.2.0
    export PGCOMMAND="postgres -c shared_preload_libraries=vectors.so -c search_path='\"\$\$user\", public, vectors' -c max_wal_size=2GB"
    ;;
  *)
    export MEDIA=/data POSTGRES=ghcr.io/immich-app/postgres:14-vectorchord0.4.3-pgvectors0.2.0
    export PGCOMMAND="postgres -c config_file=/etc/postgresql/postgresql.conf"
    ;;
esac
dc() { docker compose -p rollcall-lab -f "$here/compose.yml" "$@"; }
trap 'echo "failed at line $LINENO"; dc ps -a; dc logs --tail 80 server database' ERR

url=http://127.0.0.1:2283/api
json='content-type: application/json'
api() {
  local method=$1 route=$2
  shift 2
  curl -sS --fail-with-body -X "$method" "$url/$route" -H "authorization: Bearer $token" "$@"
}
configure() {
  api GET system-config | jq "$1" >config.json
  api PUT system-config -H "$json" -d @config.json >/dev/null
}
busy() {
  if [ -z "${queues:-}" ]; then
    if api GET queues >/dev/null 2>&1; then queues=queues; else queues=jobs; fi
  fi
  if [ "$queues" = queues ]; then
    api GET queues | jq '[.[].statistics | .active + .waiting + .delayed] | add'
  else
    api GET jobs | jq '[.[].jobCounts | .active + .waiting + .delayed] | add'
  fi
}
# Three quiet readings in a row: a queue goes empty for an instant between the
# job that lists the work and the ones that do it.
settle() {
  local quiet=0
  for _ in $(seq 180); do
    if [ "$(busy)" = 0 ]; then quiet=$((quiet + 1)); else quiet=0; fi
    [ "$quiet" -ge 3 ] && return 0
    sleep 1
  done
  echo "the queues never went quiet" >&2
  return 1
}
upload() {
  local file=$1 when=2026-01-01T10:00:00.000Z
  shift
  api POST assets -F "assetData=@$file" -F "fileCreatedAt=$when" -F "fileModifiedAt=$when" \
    -F "deviceAssetId=$(basename "$file")" -F deviceId=lab "$@" | jq -r .id
}

awake() {
  for _ in $(seq 90); do
    curl -sf -m 3 "$url/server/ping" >/dev/null && return 0
    sleep 2
  done
  echo "Immich never came up" >&2
  return 1
}
# Immich 1.132 sometimes loses its own nightly dump: gzip finishes before
# pg_dump has reported back, it calls that a failure, and the queue hangs. So
# this waits for the file and not for the queue, and asks again if need be.
dumps() { sudo find live/backups -name '*.sql.gz' | wc -l; }
dump() {
  local had
  had=$(dumps)
  for _ in 1 2 3 4; do
    api POST jobs -H "$json" -d '{"name":"backup-database"}'
    for _ in $(seq 30); do
      [ "$(dumps)" -gt "$had" ] && return 0
      sleep 1
    done
    dc restart server
    awake
  done
  echo "no dump after four tries" >&2
  return 1
}

mkdir -p photos "$DATA" "$EXT"
for i in $(seq -w 1 24); do
  convert -seed "1$i" -size 800x600 plasma:fractal -quality 88 "photos/foto ñ $i.jpg"
done
mv photos/*2[2-4].jpg "$EXT/"
ffmpeg -loglevel error -f lavfi -i testsrc=d=2:s=320x240:r=15 -pix_fmt yuv420p photos/clip.mp4
ffmpeg -loglevel error -f lavfi -i testsrc2=d=1:s=160x120:r=15 -pix_fmt yuv420p "$work/motion.mp4"

# What an older Pixel writes: the clip glued to the end of the JPEG, and how
# many bytes from the end it starts, said in the XMP.
convert -seed 99 -size 800x600 plasma:fractal "$work/still.jpg"
exiftool -q -overwrite_original -XMP-GCamera:MicroVideo=1 -XMP-GCamera:MicroVideoVersion=1 \
  -XMP-GCamera:MicroVideoOffset="$(stat -c %s "$work/motion.mp4")" "$work/still.jpg"
cat "$work/still.jpg" "$work/motion.mp4" >photos/MVIMG_1.jpg
cat >"$work/side.xmp" <<'EOF'
<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?><x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:description><rdf:Alt><rdf:li xml:lang="x-default">from a sidecar</rdf:li></rdf:Alt></dc:description></rdf:Description></rdf:RDF></x:xmpmeta><?xpacket end="w"?>
EOF

dc up -d --quiet-pull
awake
who='"email":"lab@example.test","password":"only-for-the-lab"'
curl -sSf "$url/auth/admin-sign-up" -H "$json" -d "{$who,\"name\":\"Lab\"}" >/dev/null
token=$(curl -sSf "$url/auth/login" -H "$json" -d "{$who}" | jq -r .accessToken)

configure '.machineLearning.enabled = false'
declare -a ids
for f in photos/*0[1-9].jpg photos/*1[0-2].jpg; do ids+=("$(upload "$f")"); done
upload "$(ls photos/*13.jpg)" -F "sidecarData=@$work/side.xmp" >/dev/null
upload photos/clip.mp4 >/dev/null
upload photos/MVIMG_1.jpg >/dev/null
api POST users/profile-image -F "file=@$(ls photos/*01.jpg)" >/dev/null
settle
dump
sudo cp -a live day1

# One photo in the bin and one deleted for good: neither is damage.
api DELETE assets -H "$json" -d "{\"ids\":[\"${ids[0]}\"]}"
api DELETE assets -H "$json" -d "{\"ids\":[\"${ids[1]}\"],\"force\":true}"
settle
# From here on originals go to library/ under readable names.
configure '.storageTemplate.enabled = true'
for f in photos/*1[4-9].jpg photos/*2[0-1].jpg; do upload "$f" >/dev/null; done
me=$(api GET users/me | jq -r .id)
lib=$(api POST libraries -H "$json" -d "{\"ownerId\":\"$me\",\"importPaths\":[\"/ext\"]}" | jq -r .id)
api POST "libraries/$lib/scan"
sleep 5
settle
dump

# And the dump from the script in Immich's documentation, -t and all.
docker exec -t rollcall-lab-database-1 pg_dump --clean --if-exists --dbname=immich --username=postgres >script.sql
sudo cp -a live day2
dc exec -T database psql -U postgres immich -Atc 'select count(*) from asset' 2>/dev/null ||
  dc exec -T database psql -U postgres immich -Atc 'select count(*) from assets'
dc down -v
sudo chown -R "$(id -u)" "$work"
find day2 -type f -not -path '*/thumbs/*' | sort
