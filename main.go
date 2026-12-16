package main

// Rollcall reads a backup of an Immich server and says which photos would not
// come back.
//
// Immich keeps the SHA-1 of every file anybody uploads, and the nightly dump
// of its database has all of them in it. So a backup carries its own register:
// the dump is the list of who should be there, and the files either answer or
// they do not. Nothing has to be restored to call it.
//
// What a green backup job says is that bytes were copied. It does not say that
// the database and the photos are from the same week, that the folder on the
// other disk was included, or that the file called IMG_2041.jpg still has a
// picture in it.

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

var version = "unreleased"

const (
	exitAll     = 0
	exitLost    = 1 // something in this backup would not come back
	exitBroken  = 2 // there was nothing here to call a roll on
	exitPartial = 3 // what was checked is fine, and part of it was not checked
)

type pairs [][2]string

func (p *pairs) String() string { return "" }

func (p *pairs) Set(s string) error {
	from, to, ok := strings.Cut(s, "=")
	if !ok || from == "" || to == "" {
		return fmt.Errorf("want /path/in/the/container=path/in/the/backup")
	}
	*p = append(*p, [2]string{trimSlash(from), clean(to)})
	return nil
}

type list []string

func (l *list) String() string { return "" }

func (l *list) Set(s string) error {
	*l = append(*l, trimSlash(s))
	return nil
}

type options struct {
	at        string
	db        string
	maps      pairs
	elsewhere list
	now       time.Time
}

func main() {
	var opt options
	flag.StringVar(&opt.at, "at", "", "")
	flag.StringVar(&opt.db, "db", "", "")
	flag.Var(&opt.maps, "map", "")
	flag.Var(&opt.elsewhere, "elsewhere", "")
	all := flag.Bool("all", false, "")
	quiet := flag.Bool("quiet", false, "")
	showVersion := flag.Bool("version", false, "")
	flag.Usage = usage
	flag.Parse()

	if *showVersion {
		fmt.Println("Rollcall " + version)
		return
	}
	if flag.NArg() != 1 {
		usage()
		os.Exit(exitBroken)
	}
	opt.at = clean(opt.at)
	opt.now = time.Now()

	src, err := open(flag.Arg(0))
	if err != nil {
		fail(err)
	}
	seen := newShelf(opt)
	if !*quiet {
		seen.progress = os.Stderr
	}
	seen.fill(src)

	roll, err := call(seen, opt)
	if err != nil {
		fail(err)
	}
	if !*quiet || roll.exit() != exitAll {
		roll.render(os.Stdout, *all)
	}
	os.Exit(roll.exit())
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "rollcall:", printable(err.Error()))
	os.Exit(exitBroken)
}

func usage() {
	fmt.Fprintln(os.Stderr, `Rollcall - which photos would not come back from this Immich backup

  rollcall /backups/immich                        a folder
  rollcall immich.tar.gz                          a tar, plain or gzipped
  restic dump latest / | rollcall -               restic, with nothing restored
  borg export-tar repo::archive - | rollcall -    Borg, the same way

  --db FILE            the database dump, when it is kept apart from the photos
  --map /ext=srv/ext   where the backup keeps a path the container calls /ext
  --elsewhere /ext     /ext is backed up some other way, leave it out of this
  --at srv/immich      which copy to check, when there is more than one
  --quiet              print nothing when everybody answers, for cron
  --all                print every name rather than the first ten
  --version

Immich stores a SHA-1 of every upload, and its database dump has them all. This
reads the dump, reads the files, and calls the names one by one.

It exits 0 when everybody answers, 1 when something would not come back, 2 when
it could not find a backup to read, and 3 when part of it went unchecked.`)
}
