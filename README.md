# Rollcall

Which photos would not come back from your Immich backup.

It reads the backup, not the server, and restores nothing.
See it call the roll at [nissanboss.github.io/Rollcall](https://nissanboss.github.io/Rollcall/).

```
$ rollcall /backups/immich
Immich at the top of the backup
database of 16 December 2026 02:00, Immich v3.4.2

    [LOST] 2 photos are in the database and not in the backup
             IMG_2041.jpg  /data/library/admin/2024/2024-08-11/IMG_2041.jpg
             IMG_2042.jpg  /data/library/admin/2024/2024-08-11/IMG_2042.jpg

    [LOST] 1 file is not what was uploaded
             IMG_0007.jpg  /data/library/admin/2019/2019-05-02/IMG_0007.jpg

18204 of 18207 photos and videos answered.
```

## Why

**A green backup job says that bytes were copied. It does not say which.**

It stays green when `library/` is on another disk and what got copied is the
link to it. It stays green when the dump has been failing for nine days and the
photos kept coming, so that a restore brings back files Immich has never heard
of. It stays green when a photo went bad on the disk in March and has been
faithfully copied, bad, every night since. `restic check` and `borg check` pass
too, because what they promise is that you will get back exactly what you put
in.

The usual answer is to do a test restore. Almost nobody does one, because it
means a second server, and once it is up you are scrolling through a timeline
trying to notice a photo that is not there.

But the backup already has the answer in it. **Immich stores the SHA-1 of every
file anybody uploads, and the dump of its database has all of them.** The dump
is the list of who should be there. The only thing left is to call the names.

## How

```
rollcall /backups/immich                        a folder
rollcall immich.tar.gz                          a tar, plain or gzipped
restic dump latest / | rollcall -               restic
borg export-tar repo::archive - | rollcall -    Borg
```

It finds the newest database dump, reads the list of photos out of it, hashes
every original in the backup, and compares the two. No Docker, no Postgres, no
second server. restic and Borg do their own decrypting and write a tar into the
pipe, so it never sees a password and nothing lands on your disk.

What it says comes in three kinds:

- **LOST**: it would not come back. Missing, empty, cut short, changed by one
  bit, behind a link that was copied as a link, or there under a name the
  database does not know. Also a dump that is missing, broken or too old.
- **GAP**: it could not be checked, and that is not a pass.
- **NOTE**: worth knowing, nothing to fix. A photo uploaded between the dump
  and the copy is one of these, so it does not cry wolf every night.

```
--db FILE            the database dump, when it is kept apart from the photos
--map /ext=srv/ext   where the backup keeps a path the container calls /ext
--elsewhere /ext     /ext is backed up some other way, leave it out of this
--at srv/immich      which copy to check, when there is more than one
--quiet              print nothing when everybody answers, for cron
--all                print every name rather than the first ten
```

It exits 0 when everybody answers, 1 when something would not come back, 2 when
it found no backup to read, and 3 when part of it went unchecked. With
`--quiet`, a cron job that mails its output only mails you when it matters.

It has to read every original once, so it takes as long as your disk does.

### What it was tried on

Every push, and every Monday, GitHub Actions starts a real Immich, uploads a
small library, takes its own nightly dump, and then breaks copies of it one way
at a time: a flipped bit, a dump cut in half, a folder left out. It does that
with 1.132, 2.7, 3.4 and the release candidate of 4.0, and reads the good copy
as a folder, as a tar, out of restic and out of Borg. The scripts are in
[`lab/`](lab).

### What else there is

- **Immich's own [system integrity](https://docs.immich.app/administration/system-integrity)
  report**, from version 3, finds missing and changed files as well. It looks
  at the live server. To ask it about a backup you have to restore the backup
  first.
- **[immich-library-check](https://github.com/skatsubo/immich-library-check)**
  compares the running database with the disk by name. It does not look inside
  the files, or at backups.
- **[restore-drill](https://github.com/kd-011/restore-drill)** and
  [the other restore-drill](https://github.com/RamazanKara/restore-drill)
  restore any backup and run the checks you write. They cover far more than
  Immich, and do not know what a photo is.

Rollcall is the one that looks at the backup itself and knows what Immich
expects to find in it.

## What it does not cover

- **It is not a restore.** It proves the photos and the list of them are there
  and agree. It does not load the dump into Postgres, so it cannot promise that
  Immich will start.
- **External libraries can be counted and not proven.** For those Immich hashes
  the path and not the picture. It says whether the file is there and has
  something in it, and tells you that is all it knows.
- **It trusts the hash Immich took.** If a photo was already broken when it was
  uploaded, it matches.
- **An uncompressed `.sql` can be damaged in the middle without it noticing.** A
  `.sql.gz`, which is what Immich writes, carries a checksum and cannot.
- **Sidecars and profile pictures** have no hash either, so they are only looked
  for.
- **Thumbnails and transcoded videos** are not checked. Immich makes them again.
- **zstd and xz** have to be opened on the way in: `zstd -dc x.tar.zst | rollcall -`.
- **Only Immich, for now.** And the lab libraries are small: a few dozen
  photos, not a few hundred thousand. If it gets something wrong about yours,
  [say so](https://github.com/NissanBoss/Rollcall/issues) with the output, and
  take the file names out first.

## What it holds to

- **It does not write.** Not to the backup, not anywhere. A test reads the
  source and fails the build if it learns how.
- **It does not open a socket**, and the same test checks that.
- **A gap is not a pass.** What it could not read gets said out loud and has an
  exit code of its own.
- **It does not scold.** A missing thumbnail or a photo in the bin is not your
  backup failing, and it does not pretend it is.
- **No dependencies.** It gets pointed at the only other copy of your photos, so
  it should be short enough to read first.

## Getting it

Packages for Windows, Linux and Mac are on the
[releases page](https://github.com/NissanBoss/Rollcall/releases). Unpack one and
run it. Or, with Go 1.26 or newer:

```
git clone https://github.com/NissanBoss/Rollcall
cd Rollcall && go build
```

MIT.
