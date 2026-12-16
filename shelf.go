package main

// Everything the backup turned out to have in it, after one pass.
//
// The pass cannot know yet which files matter: in a tar the database may come
// after the photos it describes. So every file that could be one is hashed as
// it goes by, and the questions are asked at the end.

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
)

type held struct {
	size int64
	sha1 []byte
	err  error
}

type dump struct {
	path string
	when time.Time
	reg  *register
	err  error
}

type shelf struct {
	files map[string]held
	links map[string]string
	// per copy of Immich found: the newest dump that reads, and every one
	// that does not
	good   map[string]*dump
	bad    map[string][]*dump
	cutOff error

	maps     pairs
	progress io.Writer
	bytes    int64
	spoke    time.Time
}

func newShelf(opt options) *shelf {
	return &shelf{
		files: map[string]held{},
		links: map[string]string{},
		good:  map[string]*dump{},
		bad:   map[string][]*dump{},
		maps:  opt.maps,
		spoke: time.Now(),
	}
}

func (s *shelf) fill(src source) {
	s.cutOff = src.each(func(it item) {
		switch {
		case it.link != "":
			s.links[it.path] = it.link
		case it.same != "":
			if h, ok := s.files[it.same]; ok {
				s.files[it.path] = h
			}
		default:
			s.take(it)
		}
		s.tick()
	})
	if s.progress != nil && s.bytes > 0 && isTerminal(s.progress) {
		fmt.Fprint(s.progress, "\r\x1b[K")
	}
}

func (s *shelf) take(it item) {
	isDB := isDump(it.path)
	if !isDB && !s.worthHashing(it.path) {
		s.files[it.path] = held{size: it.size}
		return
	}
	in, err := it.bytes()
	if err != nil {
		s.files[it.path] = held{size: it.size, err: err}
		return
	}
	defer in.Close()
	if isDB {
		s.takeDump(it, in)
		return
	}
	h := sha1.New()
	n, err := io.Copy(h, in)
	s.bytes += n
	s.files[it.path] = held{size: n, sha1: h.Sum(nil), err: err}
}

func (s *shelf) takeDump(it item, in io.Reader) {
	d := &dump{path: it.path, when: dumpTime(it.path, it.when)}
	root := clean(path.Dir(path.Dir(it.path)))
	if best := s.good[root]; best != nil && !d.when.After(best.when) {
		return
	}
	if d.reg, d.err = readDump(in); d.err != nil {
		s.bad[root] = append(s.bad[root], d)
		return
	}
	s.good[root] = d
}

// Thumbnails outnumber everything else two to one and Immich makes them again,
// so they are the one thing not worth the reading. The user id is part of the
// match because the storage template can file originals by album, and somebody
// has an album called thumbs.
var thumbnail = regexp.MustCompile(`(^|/)thumbs/[0-9a-f]{8}-[0-9a-f-]{27}/`)

func (s *shelf) worthHashing(p string) bool {
	for _, m := range s.maps {
		if under(p, m[1]) {
			return true
		}
	}
	if thumbnail.MatchString(p) {
		return false
	}
	for _, dir := range strings.Split(path.Dir(p), "/") {
		switch dir {
		case "upload", "library", "encoded-video", "profile":
			return true
		}
	}
	return false
}

// A library of any size takes hours off a spinning disk, and a program that
// says nothing for hours gets killed.
func (s *shelf) tick() {
	if s.progress == nil || time.Since(s.spoke) < 2*time.Second || !isTerminal(s.progress) {
		return
	}
	s.spoke = time.Now()
	fmt.Fprintf(s.progress, "\r\x1b[K%d files, %.1f GB read", len(s.files), float64(s.bytes)/1e9)
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// behindLink finds a directory on the way to p that was saved as a link. The
// backup has the link and not the photos, which is easy to miss because on the
// live server the path works.
func (s *shelf) behindLink(p string) string {
	for dir := p; dir != "." && dir != "/"; dir = path.Dir(dir) {
		if _, ok := s.links[dir]; ok {
			return dir
		}
	}
	return ""
}

func (h held) matches(sum []byte) bool { return bytes.Equal(h.sha1, sum) }

func under(p, dir string) bool {
	return dir == "" || p == dir || strings.HasPrefix(p, dir+"/")
}
