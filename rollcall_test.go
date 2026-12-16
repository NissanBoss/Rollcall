package main

// These copies are built by hand, so they are only as right as my reading of
// what Immich writes. The lab in lab/ is the other half: it runs the same
// faults against dumps made by the real thing, four versions of it.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const owner = "0b9f1c52-93d7-4c0e-a6b5-8a2f6d1e7c44"

var tonight = time.Date(2026, 12, 16, 4, 0, 0, 0, time.Local)

// backup is a path to contents map, with the root of the copy at "immich".
type backup map[string]string

type row struct {
	path, body string
	external   bool
	offline    bool
	binned     bool
}

func uploaded(n int) row {
	return row{path: fmt.Sprintf("/data/upload/%s/aa/%02d/%02d.jpg", owner, n, n), body: fmt.Sprintf("picture %d", n)}
}

func flag1(b bool) string {
	if b {
		return "t"
	}
	return "f"
}

func sql(rows []row) string {
	var b strings.Builder
	b.WriteString("--\n-- PostgreSQL database dump\n--\n\n")
	b.WriteString("COPY public.geodata_places (id, name) FROM stdin;\n1\tCOPY public.asset (nonsense) FROM stdin;\n\\.\n\n")
	b.WriteString(`COPY public.asset (id, "ownerId", "originalPath", checksum, "originalFileName", "isExternal", "isOffline", "deletedAt", "checksumAlgorithm") FROM stdin;` + "\n")
	for i, r := range rows {
		algorithm, sum := "sha1", sha1.Sum([]byte(r.body))
		if r.external {
			algorithm, sum = "sha1-path", sha1.Sum([]byte("path:"+r.path))
		}
		gone := `\N`
		if r.binned {
			gone = "2026-12-15 10:00:00+00"
		}
		fmt.Fprintf(&b, "%d\t%s\t%s\t\\\\x%x\tIMG_%d.jpg\t%s\t%s\t%s\t%s\n", i, owner,
			strings.ReplaceAll(r.path, `\`, `\\`), sum, i, flag1(r.external), flag1(r.offline), gone, algorithm)
	}
	b.WriteString("\\.\n\n--\n-- PostgreSQL database dump complete\n--\n\n\\unrestrict abc\n")
	return b.String()
}

func gz(s string) string {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write([]byte(s))
	w.Close()
	return b.String()
}

const lastNight = "immich/backups/immich-db-backup-20261216T020000-v3.4.2-pg14.19.sql.gz"

func whole(rows ...row) backup {
	b := backup{lastNight: gz(sql(rows))}
	for _, r := range rows {
		if rel, ok := strings.CutPrefix(r.path, "/data/"); ok {
			b["immich/"+rel] = r.body
		}
	}
	return b
}

func (b backup) folder(t *testing.T) source {
	t.Helper()
	dir := t.TempDir()
	for p, body := range b {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src, err := open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func (b backup) tar(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	for p, body := range b {
		if err := w.WriteHeader(&tar.Header{Name: "/" + p, Mode: 0o644, Size: int64(len(body)), ModTime: tonight}); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	w.Close()
	return out.Bytes()
}

func run(t *testing.T, src source, opt options) (int, string) {
	t.Helper()
	if opt.now.IsZero() {
		opt.now = tonight
	}
	s := newShelf(opt)
	s.fill(src)
	r, err := call(s, opt)
	if err != nil {
		return exitBroken, err.Error()
	}
	var out bytes.Buffer
	r.render(&out, false)
	return r.exit(), out.String()
}

func TestEveryFault(t *testing.T) {
	one, two, three := uploaded(1), uploaded(2), uploaded(3)
	photo := func(r row) string { return "immich/" + strings.TrimPrefix(r.path, "/data/") }
	ext := row{path: "/ext/old.jpg", body: "x", external: true}
	motion := row{path: "/data/encoded-video/" + owner + "/aa/bb/cc-MP.mp4", body: "clip"}

	for _, c := range []struct {
		name  string
		rows  []row
		spoil func(backup)
		opt   options
		exit  int
		says  string
	}{
		{"whole", []row{one, two}, nil, options{}, exitAll, "Nobody is missing"},
		{"gone", []row{one, two}, func(b backup) { delete(b, photo(one)) }, options{}, exitLost, "1 photo is in the database and not in the backup"},
		{"empty", []row{one, two}, func(b backup) { b[photo(one)] = "" }, options{}, exitLost, "(empty)"},
		{"one letter", []row{one, two}, func(b backup) { b[photo(one)] = "picturf 1" }, options{}, exitLost, "1 file is not what was uploaded"},
		{"no dump", []row{one}, func(b backup) { delete(b, lastNight) }, options{}, exitLost, "there is no database dump"},
		{"dump cut", []row{one}, func(b backup) { b[lastNight] = b[lastNight][:len(b[lastNight])/2] }, options{}, exitLost, "does not read"},
		{"dump ends early", []row{one}, func(b backup) {
			s, _, _ := strings.Cut(sql([]row{one}), "--\n-- PostgreSQL database dump complete")
			b[lastNight] = gz(s)
		}, options{}, exitLost, "stops before its end"},
		{"dump empty", []row{one}, func(b backup) { b[lastNight] = "" }, options{}, exitLost, "it is empty"},
		{"late upload", []row{one, two}, func(b backup) { b[photo(three)] = "new" }, options{}, exitAll, "uploaded after the dump"},
		{"renamed after the dump", []row{one, two}, func(b backup) {
			b["immich/library/admin/2026/a.jpg"] = b[photo(two)]
			delete(b, photo(two))
		}, options{}, exitLost, "1 photo is here under another name"},
		{"dumps stopped", []row{one, two}, func(b backup) { b[photo(three)] = "new" }, options{now: tonight.AddDate(0, 0, 9)}, exitLost, "9 days old"},
		{"old copy, whole", []row{one, two}, nil, options{now: tonight.AddDate(0, 0, 9)}, exitAll, "fine for an old copy"},
		{"server set up again", nil, func(b backup) { b[photo(one)] = one.body }, options{}, exitLost, "the database is empty and the folders are not"},
		{"external unexplained", []row{one, ext}, nil, options{}, exitPartial, "outside the folder"},
		{"external elsewhere", []row{one, ext}, nil, options{elsewhere: list{"/ext"}}, exitAll, "took your word for it"},
		{"external mapped", []row{one, ext}, func(b backup) { b["disk2/old.jpg"] = "x" }, options{maps: pairs{{"/ext", "disk2"}}}, exitAll, "no hash to prove"},
		{"external mapped and gone", []row{one, ext}, nil, options{maps: pairs{{"/ext", "disk2"}}}, exitLost, "not in the backup"},
		{"offline already", []row{one, {path: photo(two), body: "x", offline: true}}, nil, options{}, exitAll, "already gone from the live server"},
		{"bin emptied", []row{one, {path: two.path, body: two.body, binned: true}}, func(b backup) { delete(b, photo(two)) }, options{}, exitAll, "in the bin"},
		{"motion clip", []row{one, motion}, func(b backup) { delete(b, photo(motion)) }, options{}, exitAll, "cuts them out of the photo again"},
		{"not Immich", nil, func(b backup) { delete(b, lastNight); b["notes.txt"] = "hi" }, options{}, exitBroken, "does not look like"},
		{"album called thumbs", []row{{path: "/data/library/admin/thumbs/a.jpg", body: "a"}}, nil, options{}, exitAll, "1 of 1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := whole(c.rows...)
			if c.spoil != nil {
				c.spoil(b)
			}
			for kind, src := range map[string]source{"folder": b.folder(t), "tar": &tarball{bytes.NewReader(b.tar(t))}} {
				code, out := run(t, src, c.opt)
				if code != c.exit || !strings.Contains(out, c.says) {
					t.Errorf("as a %s it exits %d and should exit %d saying %q:\n%s", kind, code, c.exit, c.says, out)
				}
			}
		})
	}
}

// The newest dump is the one anybody would restore, but the night before is
// still on the shelf and can say how the photos are.
func TestABrokenDumpFallsBackToTheOneBefore(t *testing.T) {
	b := whole(uploaded(1))
	b["immich/backups/immich-db-backup-20261215T020000-v3.4.2-pg14.19.sql.gz"] = b[lastNight]
	b[lastNight] = "\x1f\x8bnot really"
	code, out := run(t, b.folder(t), options{})
	if code != exitLost || !strings.Contains(out, "does not read") || !strings.Contains(out, "1 of 1") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// Straight out of Immich's own Borg script: another folder, no stamp in the
// name, CRLF because of docker exec -t, and the relative paths of 2023.
func TestTheDocumentedScriptOnAnOldServer(t *testing.T) {
	body := "an old picture"
	old := strings.NewReplacer(
		"public.asset ", "public.assets ", `, "checksumAlgorithm"`, "", "\tsha1\n", "\n", "\n", "\r\n",
	).Replace(sql([]row{{path: "upload/upload/" + owner + "/aa/bb/1.jpg", body: body}}))
	b := backup{
		"srv/immich/database-backup/immich-database.sql": old,
		"srv/immich/upload/" + owner + "/aa/bb/1.jpg":    body,
	}
	if code, out := run(t, &tarball{bytes.NewReader(b.tar(t))}, options{}); code != exitAll || !strings.Contains(out, "1 of 1") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestADumpKeptApart(t *testing.T) {
	b := whole(uploaded(1), uploaded(2))
	db := filepath.Join(t.TempDir(), "immich.sql.gz")
	if err := os.WriteFile(db, []byte(b[lastNight]), 0o644); err != nil {
		t.Fatal(err)
	}
	delete(b, lastNight)
	moved := backup{}
	for p, body := range b {
		moved[path.Join("mnt/photos", strings.TrimPrefix(p, "immich/"))] = body
	}
	code, out := run(t, moved.folder(t), options{db: db, now: time.Now()})
	if code != exitAll || !strings.Contains(out, "2 of 2") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestTwoCopiesHaveToBeToldApart(t *testing.T) {
	b := whole(uploaded(1))
	for p, body := range whole(uploaded(1), uploaded(2)) {
		b["older/"+p] = body
	}
	if code, out := run(t, b.folder(t), options{}); code != exitBroken || !strings.Contains(out, "--at") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if code, out := run(t, b.folder(t), options{at: "older/immich"}); code != exitAll || !strings.Contains(out, "2 of 2") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// Go calls a tar that stops between two files finished.
func TestATarThatStopsShortIsNotAPass(t *testing.T) {
	packed := whole(uploaded(1), uploaded(2), uploaded(3)).tar(t)
	for _, cut := range []int{len(packed) - 1024, len(packed) - 1024 - 700} {
		code, out := run(t, &tarball{bytes.NewReader(packed[:cut])}, options{})
		if code == exitAll {
			t.Errorf("cut at %d of %d it still passes:\n%s", cut, len(packed), out)
		}
	}
}

func TestALinkIsNotThePhotos(t *testing.T) {
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	dump := whole(row{path: "/data/library/admin/1.jpg", body: "a"})[lastNight]
	w.WriteHeader(&tar.Header{Name: lastNight, Mode: 0o644, Size: int64(len(dump))})
	w.Write([]byte(dump))
	w.WriteHeader(&tar.Header{Name: "immich/library", Typeflag: tar.TypeSymlink, Linkname: "/mnt/disk2/library"})
	w.Close()
	code, said := run(t, &tarball{&out}, options{})
	if code != exitLost || !strings.Contains(said, "is a link to /mnt/disk2/library") {
		t.Errorf("exit %d\n%s", code, said)
	}
}

func TestNamesCannotTalkToTheTerminal(t *testing.T) {
	if got := printable("a\x1b[2Jb\u202e"); strings.ContainsAny(got, "\x1b\u202e") {
		t.Errorf("%q", got)
	}
}

func FuzzDump(f *testing.F) {
	f.Add([]byte(sql([]row{uploaded(1)})))
	f.Add([]byte("COPY public.asset () FROM stdin;\n\n\\.\n"))
	f.Add([]byte("COPY public.asset ("))
	f.Fuzz(func(t *testing.T, in []byte) { readDump(bytes.NewReader(in)) })
}
