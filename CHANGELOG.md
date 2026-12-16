# Changelog

## v1

The first one.

Rollcall reads a backup of an Immich server and names the photos that would
not come back, without restoring it.

Immich keeps the SHA-1 of every upload in its database, and the nightly dump
of that database is in the backup. So the dump is the list of who should be
there, and every file either answers or it does not.

What it finds:

- photos the database has and the backup does not, whole folders included
- photos that are there and are empty, cut short or off by one bit
- a dump that is missing, damaged, or stops before its end
- dumps that stopped days ago while the photos kept coming
- photos Immich renamed after the dump, with where they are now
- a folder that got backed up as a link to somewhere else
- sidecars and profile pictures left out

It reads a folder, a tar, or a snapshot coming out of restic or Borg through a
pipe. Tried on backups made by Immich 1.132, 2.7, 3.4 and the release
candidate of 4.0, each broken one way at a time.
