#!/usr/bin/env bash
# Breaks the copies fill.sh left, one fault each, and checks what Rollcall says
# about every one. The exit code and the words both have to be right: the first
# version of this lab only looked at the code, and most copies were failing
# over a second fault nobody had meant to put there.
set -uo pipefail
cd "$(dirname "$0")/../work"
work=$PWD
wrong=0

new() {
  rm -rf "$work/case" && mkdir "$work/case" && cp -a "$work/${1:-day2}" "$work/case/immich" && cp -a "$work/ext" "$work/case/ext"
  cd "$work/case/immich" || exit 1
}
original() { find upload library -name '*.jpg' | sort | sed -n "$1p"; }
newest() { ls backups/immich-db-backup-* | sort | tail -1; }

check() {
  local want=$1 say=$2 name=$3 said code
  shift 3
  said=$("$@" 2>&1)
  code=$?
  if [ "$code" = "$want" ] && grep -qF -- "$say" <<<"$said"; then
    echo "ok    $name"
  else
    echo "WRONG $name: exit $code, wanted $want and \"$say\""
    sed 's/^/      /' <<<"$said"
    wrong=1
  fi
}
rollcall() { "$work/rollcall" --map /ext=ext "$@"; }
here() { rollcall "$work/case"; }

new
check 0 "Nobody is missing" "whole" here
here
before=$(cd "$work/case" && find . -type f -exec sha1sum {} + | sort | sha1sum)

tar -C "$work" -cf "$work/case.tar" case
check 0 "Nobody is missing" "whole, as a tar" rollcall --map /ext=case/ext "$work/case.tar"
check 0 "Nobody is missing" "whole, gzipped on a pipe" bash -c "gzip -c '$work/case.tar' | '$work/rollcall' --map /ext=case/ext -"

export RESTIC_PASSWORD=lab BORG_UNKNOWN_UNENCRYPTED_REPO_ACCESS_IS_OK=yes
rm -rf "$work/restic" "$work/borg"
restic -q init -r "$work/restic" && restic -q -r "$work/restic" backup "$work/case"
borg init --encryption=none "$work/borg" && borg create "$work/borg::one" "$work/case"
inside=${work#/}/case/ext
check 0 "Nobody is missing" "whole, from restic" bash -c "restic -q -r '$work/restic' dump latest / | '$work/rollcall' --map '/ext=$inside' -"
check 0 "Nobody is missing" "whole, from Borg" bash -c "borg export-tar '$work/borg::one' - | '$work/rollcall' --map '/ext=$inside' -"
check 2 "nothing came through" "restic with the wrong password" bash -c "RESTIC_PASSWORD=no restic -q -r '$work/restic' dump latest / 2>/dev/null | '$work/rollcall' -"
after=$(cd "$work/case" && find . -type f -exec sha1sum {} + | sort | sha1sum)
check 0 "" "and it left the copy as it was" test "$before" = "$after"

new
rm "$(original 5)"
restic -q -r "$work/restic" backup "$work/case"
check 1 "1 photo is in the database and not in the backup" "one photo gone" here
check 1 "1 photo is in the database and not in the backup" "one photo gone, from restic" bash -c "restic -q -r '$work/restic' dump latest / | '$work/rollcall' --map '/ext=$inside' -"

# The layout of Immich's own Borg script: its dump, and no generated folders.
new
rm -rf backups thumbs encoded-video && mkdir database-backup && cp "$work/script.sql" database-backup/immich-database.sql
check 0 "motion clip is missing, and Immich cuts them out" "the documented script" here
rm -rf database-backup
check 0 " answered." "a dump kept apart" rollcall --db "$work/script.sql" "$work/case"

new
cp "$work/photos/clip.mp4" upload/late.mp4
check 0 "uploaded after the dump, most likely" "a phone uploading during the backup" here

new
rm -f "$(original 6)" && : >"$(original 6)"
check 1 "(empty)" "one photo empty" here

new
f=$(original 4)
truncate -s $(($(stat -c %s "$f") / 2)) "$f"
check 1 "1 file is not what was uploaded" "one photo cut in half" here

# Same size, same date, one bit: what a failing disk leaves behind.
new
python3 - "$(original 3)" <<'EOF'
import os, sys
st = os.stat(sys.argv[1])
with open(sys.argv[1], "r+b") as f:
    f.seek(st.st_size // 2)
    b = f.read(1)
    f.seek(-1, 1)
    f.write(bytes([b[0] ^ 0x10]))
os.utime(sys.argv[1], ns=(st.st_atime_ns, st.st_mtime_ns))
EOF
check 1 "1 file is not what was uploaded" "one bit flipped" here

# Immich 2.7 files the old photos under library/ too once the template is on,
# and 3.4 only the new ones, so the number has to come from the folder.
new
filed=$(find library -type f -not -name '.immich' -not -name '*.xmp' | wc -l)
rm -rf library
check 1 "$filed photos are in the database and not in the backup" "library/ left out" here

new
mv library "$work/case/disk2" && ln -s /mnt/disk2/library library
check 1 "library is a link to /mnt/disk2/library" "library/ saved as a link" here

new
rm -rf profile
check 1 "1 sidecar or profile picture is gone or empty" "profile/ left out" here

new
find . -name '*.xmp' -delete
check 1 "1 sidecar or profile picture is gone or empty" "the sidecar left out" here

new
rm -rf "$work/case/ext"
check 1 "3 photos are in the database and not in the backup" "the external library left out" here
check 3 "outside the folder Immich keeps its own in" "nobody said where the external library is" "$work/rollcall" "$work/case"
check 0 "3 photos were left out" "the external library is somebody else's job" "$work/rollcall" --elsewhere /ext "$work/case"

new
rm -f backups/immich-db-backup-*
check 1 "there is no database dump" "no dump" here

new
d=$(newest)
truncate -s $(($(stat -c %s "$d") * 6 / 10)) "$d"
check 1 "does not read" "the dump cut short" here

# pg_dump died between two statements and the gzip after it did not.
new
d=$(newest)
zcat "$d" | sed '/^-- PostgreSQL database dump complete/,$d' | gzip >"$work/short.gz"
cp "$work/short.gz" "$d"
check 1 "it stops before its end" "the dump ends early" here

new
rm "$(newest)"
d=$(newest)
mv "$d" "$(sed -E "s/backup-[0-9]{8}/backup-$(date -d '9 days ago' +%Y%m%d)/" <<<"$d")"
check 1 "files Immich has never heard of" "the dumps stopped nine days ago" here

new day1
cp "$work/day2/$(cd "$work/day2" && newest)" backups/
check 1 "8 photos are in the database and not in the backup" "the photos are older than the dump" here

exit $wrong
