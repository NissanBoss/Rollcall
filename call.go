package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// A photo uploaded between the nightly dump and the copy of the files is
// normal, and calling that a broken backup would cry wolf every night. Past a
// day it means the dumps have stopped. The date of the photo cannot settle it:
// Immich sets that to when the picture was taken.
const freshDump = 26 * time.Hour

type roll struct {
	root    string
	dump    *dump
	age     time.Duration
	total   int
	answers int
	finds   []find
}

func call(s *shelf, opt options) (*roll, error) {
	r := &roll{}
	if err := r.chooseDump(s, opt); err != nil {
		return nil, err
	}
	if s.cutOff != nil {
		r.add(Gap, "the backup could not be read to its end", s.cutOff.Error())
	}
	for _, d := range s.bad[r.root] {
		if r.dump == nil || d.when.After(r.dump.when) {
			r.add(Lost, "a database dump does not read, and it is the one a restore would use", d.path+": "+d.err.Error())
		}
	}
	if r.dump == nil {
		if len(s.bad[r.root]) == 0 {
			r.add(Lost, "there is no database dump",
				"the photos are here as plain files, with no albums, people, descriptions or owners",
				"if the dump is kept somewhere else, point at it with --db")
		}
		return r, nil
	}
	r.age = opt.now.Sub(r.dump.when)
	r.callNames(s, opt)
	return r, nil
}

func (r *roll) chooseDump(s *shelf, opt options) error {
	if opt.db != "" {
		f, err := os.Open(opt.db)
		if err != nil {
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		d := &dump{path: opt.db, when: dumpTime(opt.db, st.ModTime())}
		if d.reg, d.err = readDump(f); d.err != nil {
			s.bad = map[string][]*dump{opt.at: {d}}
			r.root = opt.at
			return nil
		}
		r.dump = d
		s.bad = nil
		if r.root = opt.at; r.root == "" {
			r.root = guessRoot(s, d.reg)
		}
		return nil
	}

	roots := map[string]bool{}
	for root := range s.good {
		roots[root] = true
	}
	for root := range s.bad {
		roots[root] = true
	}
	if opt.at != "" {
		r.root, r.dump = opt.at, s.good[opt.at]
		if !roots[opt.at] && !s.looksLikeImmich(opt.at) {
			return fmt.Errorf("there is no copy of Immich at %s", opt.at)
		}
		return nil
	}
	switch len(roots) {
	case 1:
		for root := range roots {
			r.root, r.dump = root, s.good[root]
		}
		return nil
	case 0:
		if s.looksLikeImmich("") {
			return nil
		}
		if s.cutOff != nil {
			return s.cutOff
		}
		return errors.New("this does not look like a backup of Immich: there is no database dump and no upload or library folder")
	}
	var names []string
	for root := range roots {
		names = append(names, root)
	}
	sort.Strings(names)
	return fmt.Errorf("there are %d copies of Immich in here, pick one with --at:\n  %s", len(names), strings.Join(names, "\n  "))
}

func (s *shelf) looksLikeImmich(root string) bool {
	for p := range s.files {
		if under(p, root) && s.worthHashing(p) {
			return true
		}
	}
	return false
}

// With the dump kept apart, nothing says where in the backup the photos start,
// so the photos are asked: their names are random, and the first few that turn
// up anywhere give it away.
func guessRoot(s *shelf, reg *register) string {
	byName := map[string][]string{}
	for p := range s.files {
		byName[path.Base(p)] = append(byName[path.Base(p)], p)
	}
	votes, best := map[string]int{}, ""
	for i, ph := range reg.photos {
		if i == 500 {
			break
		}
		rel, ok := reg.relative(ph.path)
		if !ok {
			continue
		}
		for _, p := range byName[path.Base(rel)] {
			if root, ok := strings.CutSuffix("/"+p, "/"+rel); ok {
				votes[clean(root)]++
			}
		}
	}
	for root, n := range votes {
		if n > votes[best] || n == votes[best] && root < best {
			best = root
		}
	}
	return best
}

// What the container has called UPLOAD_LOCATION by default, now and before
// v1.137. The dump usually shows it, but not when every photo is filed by the
// storage template and none of the paths has a user id in it.
var usualRoots = []string{"/data/", "/usr/src/app/upload/", "upload/"}

func (reg *register) relative(p string) (string, bool) {
	best := -1
	for root := range reg.roots {
		if strings.HasPrefix(p, root) && len(root) > best {
			best = len(root)
		}
	}
	for _, root := range usualRoots {
		if strings.HasPrefix(p, root) && len(root) > best && best <= 0 {
			best = len(root)
		}
	}
	if best < 0 {
		return "", false
	}
	rel := p[best:]
	switch first, _, _ := strings.Cut(rel, "/"); first {
	case "upload", "library", "encoded-video", "profile", "thumbs":
		return clean(rel), true
	}
	return "", false
}

type place int

const (
	here place = iota
	excused
	unknown
)

func (r *roll) locate(p string, external bool, opt options) (string, place) {
	for _, dir := range opt.elsewhere {
		if p == dir || strings.HasPrefix(p, dir+"/") {
			return "", excused
		}
	}
	longest, at := -1, ""
	for _, m := range opt.maps {
		if rest, ok := strings.CutPrefix(p, m[0]+"/"); ok && len(m[0]) >= longest {
			longest, at = len(m[0]), path.Join(m[1], rest)
		}
	}
	if longest >= 0 {
		return at, here
	}
	if !external {
		if rel, ok := r.dump.reg.relative(p); ok {
			return path.Join(r.root, rel), here
		}
	}
	return "", unknown
}

func (r *roll) callNames(s *shelf, opt options) {
	var missing, changed, unread, outside, behind, binned, rebuilt, unhashed []string
	excluded, offline := 0, 0
	links := map[string]bool{}
	answered := map[string]bool{}
	absent := map[string][]byte{}

	for _, ph := range r.dump.reg.photos {
		where, how := r.locate(ph.path, ph.external, opt)
		if how == excused {
			excluded++
			continue
		}
		if ph.offline {
			offline++
			continue
		}
		r.total++
		label := ph.name + "  " + ph.path
		if how == unknown {
			outside = append(outside, label)
			continue
		}
		answered[where] = true
		h, ok := s.files[where]
		switch {
		case !ok && s.behindLink(where) != "":
			links[s.behindLink(where)] = true
			behind = append(behind, label)
		case !ok && ph.binned:
			binned = append(binned, label)
		case !ok && strings.HasSuffix(ph.path, "-MP.mp4") && strings.Contains(ph.path, "encoded-video/"):
			// The moving half of a phone's motion photo. Immich cut it out of
			// the JPEG and writes it again if it is not there.
			rebuilt = append(rebuilt, label)
		case !ok:
			missing = append(missing, label)
			absent[label] = ph.sha1
		case h.err != nil:
			unread = append(unread, label+": "+h.err.Error())
		case ph.sha1 == nil && h.size == 0:
			changed = append(changed, label+"  (empty)")
		case ph.sha1 != nil && h.sha1 == nil:
			unread = append(unread, label+": it was passed over")
		case ph.sha1 == nil:
			unhashed = append(unhashed, label)
			r.answers++
		case !h.matches(ph.sha1):
			if h.size == 0 {
				label += "  (empty)"
			}
			changed = append(changed, label)
		default:
			r.answers++
		}
	}

	var extras []string
	for _, p := range r.dump.reg.extras {
		where, how := r.locate(p, false, opt)
		if how != here {
			// A sidecar sits next to its photo, so an external one has
			// already been counted there.
			continue
		}
		answered[where] = true
		if h, ok := s.files[where]; !ok || h.size == 0 {
			extras = append(extras, p)
		}
	}

	var strangers []string
	for p := range s.files {
		rel, ok := strings.CutPrefix("/"+p, strings.TrimSuffix("/"+r.root, "/")+"/")
		if !ok || answered[p] || strings.HasPrefix(path.Base(p), ".") {
			continue
		}
		if first, _, _ := strings.Cut(rel, "/"); first == "upload" || first == "library" {
			strangers = append(strangers, p)
		}
	}
	sort.Strings(strangers)
	missing, strangers, moved := s.reunite(missing, absent, strangers)

	if s.cutOff != nil && len(missing) > 0 {
		r.add(Gap, count(len(missing), "photo was", "photos were")+" not reached before it broke off", missing...)
		missing = nil
	}
	r.add(Lost, count(len(missing), "photo is", "photos are")+" in the database and not in the backup", missing...)
	r.add(Lost, count(len(moved), "photo is", "photos are")+" here under another name than the database has", brief(moved,
		"Immich renamed them after the dump: the pictures are safe, and a restore would still show them as missing")...)
	r.add(Lost, count(len(changed), "file is", "files are")+" not what was uploaded", changed...)
	if len(behind) > 0 {
		var said []string
		for dir := range links {
			said = append(said, dir+" is a link to "+s.links[dir]+", and what got backed up is the link")
		}
		sort.Strings(said)
		r.add(Lost, count(len(behind), "photo is", "photos are")+" on the other side of a link", said...)
	}
	r.add(Lost, count(len(extras), "sidecar or profile picture is", "sidecars or profile pictures are")+" gone or empty", extras...)
	r.judgeStrangers(strangers)
	r.add(Gap, count(len(unread), "file", "files")+" could not be read", unread...)
	if len(outside) > 0 {
		r.add(Gap, count(len(outside), "photo lives", "photos live")+" outside the folder Immich keeps its own in",
			append(outside, "if the backup has them, say where with --map, and if another one does, --elsewhere")...)
	}
	r.add(Note, count(len(unhashed), "photo", "photos")+" answered, with no hash to prove it is the same file", brief(unhashed,
		"external libraries: Immich hashes the path there and not the picture")...)
	r.add(Note, count(len(rebuilt), "motion clip is", "motion clips are")+" missing, and Immich cuts them out of the photo again", brief(rebuilt)...)
	r.add(Note, count(len(binned), "photo in the bin is", "photos in the bin are")+" missing", binned...)
	if excluded > 0 {
		r.add(Note, count(excluded, "photo was", "photos were")+" left out", "you said they are backed up elsewhere, and this took your word for it")
	}
	if offline > 0 {
		r.add(Note, count(offline, "photo was", "photos were")+" already gone from the live server", "Immich has them marked as offline, so the backup is not to blame")
	}
	if r.age > freshDump && len(strangers) == 0 {
		r.add(Note, "the newest dump is "+days(r.age)+" old", "fine for an old copy, and not for last night's")
	}
}

// Turning on the storage template renames the whole library in one go, and a
// dump from before it points at names that are gone. Found on Immich 2.7.5,
// where this called 13 photos lost that were all sitting in library/.
func (s *shelf) reunite(missing []string, absent map[string][]byte, strangers []string) (lost, unclaimed, moved []string) {
	bySum := map[string]string{}
	for _, p := range strangers {
		if h := s.files[p]; h.size > 0 && h.sha1 != nil {
			bySum[string(h.sha1)] = p
		}
	}
	claimed := map[string]bool{}
	for _, label := range missing {
		p, ok := bySum[string(absent[label])]
		if !ok {
			lost = append(lost, label)
			continue
		}
		claimed[p] = true
		moved = append(moved, label+"  is at "+p)
	}
	for _, p := range strangers {
		if !claimed[p] {
			unclaimed = append(unclaimed, p)
		}
	}
	return lost, unclaimed, moved
}

// More files than the database knows about is the one finding with an innocent
// version, and the count is all there is to tell them apart.
func (r *roll) judgeStrangers(strangers []string) {
	n := len(strangers)
	what := count(n, "file is", "files are") + " here and not in the database"
	switch {
	case n == 0:
	case len(r.dump.reg.photos) == 0:
		r.add(Lost, "the database is empty and the folders are not",
			append([]string{"an Immich that was set up again keeps dumping on schedule, with nothing in it"}, strangers...)...)
	case r.age > freshDump:
		r.add(Lost, what, append([]string{"the newest dump is " + days(r.age) + " old, so these would come back as files Immich has never heard of"}, strangers...)...)
	case n > 20 && n*20 > len(r.dump.reg.photos):
		r.add(Gap, what, append([]string{"either a lot was uploaded since the dump, or the dump is not of this library"}, strangers...)...)
	default:
		r.add(Note, what, append([]string{"uploaded after the dump, most likely, and the next one will have them"}, strangers...)...)
	}
}

func brief(names []string, why ...string) []string {
	if len(names) == 0 {
		return nil
	}
	return append(why, names...)
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func days(d time.Duration) string {
	if n := int(d.Hours() / 24); n > 1 {
		return fmt.Sprintf("%d days", n)
	}
	return fmt.Sprintf("%d hours", int(d.Hours()))
}
