package main

// Where the backup is read from: a folder, or a tar that goes past once.
//
// restic and Borg can both write a snapshot out as a tar, so reading one from
// stdin covers them without knowing their formats, without running them and
// without ever being told a password.

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type item struct {
	path  string
	size  int64
	when  time.Time
	link  string // where a symlink points
	same  string // the earlier entry a hard link repeats
	bytes func() (io.ReadCloser, error)
}

type source interface {
	each(func(item)) error
}

func open(name string) (source, error) {
	if name == "-" {
		return &tarball{in: os.Stdin}, nil
	}
	st, err := os.Stat(name)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		// A path that is itself a link has to be followed, or the walk sees
		// one link and no photos.
		if real, err := filepath.EvalSymlinks(name); err == nil {
			name = real
		}
		return folder(name), nil
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	return &tarball{in: f}, nil
}

type folder string

func (root folder) each(visit func(item)) error {
	var dumps []item
	var trouble []error
	filepath.WalkDir(string(root), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			trouble = append(trouble, err)
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(string(root), p)
		if err != nil {
			return nil
		}
		it := item{path: filepath.ToSlash(rel)}
		if d.Type()&fs.ModeSymlink != 0 {
			it.link, _ = os.Readlink(p)
			visit(it)
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			it.size, it.when = info.Size(), info.ModTime()
		}
		it.bytes = func() (io.ReadCloser, error) { return os.Open(p) }
		if isDump(it.path) {
			dumps = append(dumps, it)
			return nil
		}
		visit(it)
		return nil
	})

	// Newest first, so that the thirteen older dumps Immich keeps are not
	// parsed only to be thrown away. A tar does not give us the choice.
	sort.Slice(dumps, func(i, j int) bool { return dumps[i].path > dumps[j].path })
	for _, d := range dumps {
		visit(d)
	}
	return errors.Join(trouble...)
}

type tarball struct{ in io.Reader }

func (t *tarball) each(visit func(item)) error {
	in := bufio.NewReaderSize(t.in, 1<<20)
	head, err := in.Peek(6)
	if len(head) == 0 {
		if err != io.EOF {
			return err
		}
		return errors.New("nothing came through")
	}
	switch {
	case strings.HasPrefix(string(head), "\x1f\x8b"):
		gz, err := gzip.NewReader(in)
		if err != nil {
			return err
		}
		in = bufio.NewReaderSize(gz, 1<<20)
	case strings.HasPrefix(string(head), "\x28\xb5\x2f\xfd"):
		return errors.New("this is zstd, which Go cannot read on its own: zstd -dc FILE | rollcall -")
	case strings.HasPrefix(string(head), "\xfd7zXZ"):
		return errors.New("this is xz, which Go cannot read on its own: xz -dc FILE | rollcall -")
	}

	end := &tail{in: in}
	tr := tar.NewReader(end)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("the archive breaks off: %w", err)
		}
		it := item{path: clean(h.Name), size: h.Size, when: h.ModTime}
		switch h.Typeflag {
		case tar.TypeReg:
			it.bytes = func() (io.ReadCloser, error) { return io.NopCloser(tr), nil }
		case tar.TypeSymlink:
			it.link = h.Linkname
		case tar.TypeLink:
			it.same = clean(h.Linkname)
		default:
			continue
		}
		visit(it)
	}

	// Go reports a tar that stops after any whole file as finished. One that
	// was finished ends in zeros, and one whose writer was killed does not.
	if !end.blank() {
		return errors.New("the archive stops without its end marker, so whatever wrote it did not finish")
	}
	// Whoever is on the other side of the pipe may still have padding to
	// write, and closing early would make restic report an error.
	_, err = io.Copy(io.Discard, end)
	return err
}

// tail remembers the last block that went past.
type tail struct {
	in   io.Reader
	last [512]byte
}

func (t *tail) Read(p []byte) (int, error) {
	n, err := t.in.Read(p)
	if n >= len(t.last) {
		copy(t.last[:], p[n-len(t.last):n])
	} else if n > 0 {
		copy(t.last[:], t.last[n:])
		copy(t.last[len(t.last)-n:], p[:n])
	}
	return n, err
}

func (t *tail) blank() bool { return t.last == [512]byte{} }

func clean(p string) string {
	p = path.Clean("/" + filepath.ToSlash(p))
	return p[1:]
}

func trimSlash(p string) string {
	if t := strings.TrimRight(p, "/"); t != "" {
		return t
	}
	return p
}
