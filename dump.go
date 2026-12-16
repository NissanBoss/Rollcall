package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
	"time"
)

type photo struct {
	path     string
	name     string
	sha1     []byte // nil when Immich hashed the path instead of the contents
	external bool
	offline  bool // already gone from the live server
	binned   bool
}

type register struct {
	photos []photo
	extras []string // sidecars and profile pictures, which get no hash
	// What the container called UPLOAD_LOCATION. More than one when a server
	// was upgraded past the move to /data without rewriting the old rows.
	roots map[string]bool
}

var (
	automatic = regexp.MustCompile(`^immich-db-backup-.*\.sql(\.gz)?$`)
	scripted  = regexp.MustCompile(`^immich-database\.sql(\.gz)?$`)
	stamp     = regexp.MustCompile(`^immich-db-backup-(\d{8}T\d{6})-(v[0-9][^-]*(?:-rc\.\d+)?)`)
)

// Immich writes its own dumps to backups/. The script in its documentation,
// the one most Borg setups were copied from, writes to database-backup/.
func isDump(p string) bool {
	dir, name := path.Split(p)
	switch path.Base(dir) {
	case "backups":
		return automatic.MatchString(name)
	case "database-backup":
		return scripted.MatchString(name)
	}
	return false
}

// The name is worth more than the modification time, which any copy made
// without -a resets to today.
func dumpTime(p string, mtime time.Time) time.Time {
	if m := stamp.FindStringSubmatch(path.Base(p)); m != nil {
		if t, err := time.ParseInLocation("20060102T150405", m[1], time.Local); err == nil {
			return t
		}
	}
	return mtime
}

func dumpVersion(p string) string {
	if m := stamp.FindStringSubmatch(path.Base(p)); m != nil {
		return m[2]
	}
	return ""
}

func readDump(in io.Reader) (*register, error) {
	buf := bufio.NewReaderSize(in, 1<<20)
	head, _ := buf.Peek(5)
	switch {
	case len(head) == 0:
		return nil, errors.New("it is empty")
	case bytes.HasPrefix(head, []byte{0x1f, 0x8b}):
		gz, err := gzip.NewReader(buf)
		if err != nil {
			return nil, err
		}
		buf = bufio.NewReaderSize(gz, 1<<20)
		head, _ = buf.Peek(5)
	}
	if string(head) == "PGDMP" {
		return nil, errors.New("it is in pg_dump's custom format, and only plain SQL can be read here")
	}
	return parse(buf)
}

// The folder Immich files something under, and the user it belongs to. The
// user is what makes it safe to tell the media root from a path that merely
// has a directory called upload in it.
var owned = regexp.MustCompile(`^(.*?)(?:upload|encoded-video|thumbs|profile)/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/`)

func parse(in *bufio.Reader) (*register, error) {
	reg := &register{roots: map[string]bool{}}
	found, complete := false, false

	var table string
	var cols map[string]int
	var line []byte
	copying := false
	for {
		var err error
		line, err = nextLine(in, line[:0])
		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("it is cut short or damaged (%v)", err)
		}
		if len(line) == 0 && err == io.EOF {
			break
		}
		// The documented script runs pg_dump under docker exec -t, and the
		// terminal that asks for turns every line ending into CRLF.
		line = bytes.TrimRight(line, "\r\n")

		switch {
		case copying && string(line) == `\.`:
			copying = false
		case copying:
			if table == "" {
				continue
			}
			if err := reg.add(table, cols, strings.Split(string(line), "\t")); err != nil {
				return nil, err
			}
		case bytes.HasPrefix(line, []byte("COPY ")):
			copying = true
			table, cols = copyHeader(string(line))
			if table == "asset" {
				found = true
			}
		case string(line) == "-- PostgreSQL database dump complete":
			complete = true
		}
	}

	// A plain dump cut between two statements loads without one error, so the
	// last line is the only thing that tells it from a whole one.
	if !complete {
		return nil, errors.New("it stops before its end")
	}
	if !found {
		return nil, errors.New("it has no table of photos, so it is not from Immich or the dump was partial")
	}
	return reg, nil
}

func nextLine(in *bufio.Reader, line []byte) ([]byte, error) {
	for {
		part, err := in.ReadSlice('\n')
		line = append(line, part...)
		if err != bufio.ErrBufferFull {
			return line, err
		}
	}
}

// The tables lost their plurals in v1.136 and both spellings are still in
// people's backups.
var wanted = map[string]string{
	"asset": "asset", "assets": "asset",
	"asset_file": "asset_file", "asset_files": "asset_file",
	"user": "user", "users": "user",
}

func copyHeader(line string) (string, map[string]int) {
	rest, ok := strings.CutPrefix(line, "COPY public.")
	open, end := strings.Index(rest, " ("), strings.LastIndex(rest, ") FROM stdin;")
	if !ok || open < 0 || end < open {
		return "", nil
	}
	table := wanted[strings.Trim(rest[:open], `"`)]
	if table == "" {
		return "", nil
	}
	cols := map[string]int{}
	for i, c := range strings.Split(rest[open+2:end], ", ") {
		cols[strings.Trim(c, `"`)] = i
	}
	return table, cols
}

func (reg *register) add(table string, cols map[string]int, row []string) error {
	get := func(col string) string {
		i, ok := cols[col]
		if !ok || i >= len(row) || row[i] == `\N` {
			return ""
		}
		return unescape(row[i])
	}
	root := func(p string) {
		if m := owned.FindStringSubmatch(p); m != nil {
			reg.roots[m[1]] = true
		}
	}

	switch table {
	case "asset":
		ph := photo{
			path:     get("originalPath"),
			name:     get("originalFileName"),
			external: get("isExternal") == "t",
			offline:  get("isOffline") == "t",
			binned:   get("deletedAt") != "",
		}
		if ph.path == "" {
			return errors.New("it lists a photo with no path, so this is a version of Immich I do not know")
		}
		// Before there was a column to say so, external libraries were the
		// ones that got the hash of their path.
		byPath := ph.external
		if _, says := cols["checksumAlgorithm"]; says {
			byPath = get("checksumAlgorithm") != "sha1"
		}
		if !byPath {
			sum, err := hex.DecodeString(strings.TrimPrefix(get("checksum"), `\x`))
			if err != nil || len(sum) != 20 {
				return fmt.Errorf("the hash of %s is not a SHA-1, so this is a version of Immich I do not know", ph.path)
			}
			ph.sha1 = sum
		}
		if !ph.external {
			root(ph.path)
		}
		reg.photos = append(reg.photos, ph)
		if p := get("sidecarPath"); p != "" {
			reg.extras = append(reg.extras, p)
		}
	case "asset_file":
		p := get("path")
		root(p)
		if get("type") == "sidecar" {
			reg.extras = append(reg.extras, p)
		}
	case "user":
		if p := get("profileImagePath"); p != "" {
			root(p)
			reg.extras = append(reg.extras, p)
		}
	}
	return nil
}

var copyEscapes = strings.NewReplacer(`\\`, `\`, `\t`, "\t", `\n`, "\n", `\r`, "\r", `\b`, "\b", `\f`, "\f", `\v`, "\v")

func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	return copyEscapes.Replace(s)
}
