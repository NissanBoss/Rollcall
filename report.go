package main

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode"
)

type pile int

const (
	Note pile = iota // nothing to do about it
	Gap              // not checked, so not a pass
	Lost             // would not come back
)

func (p pile) String() string { return [...]string{"NOTE", "GAP ", "LOST"}[p] }

type find struct {
	pile  pile
	what  string
	names []string
}

func (r *roll) add(p pile, what string, names ...string) {
	if len(names) == 0 {
		return
	}
	r.finds = append(r.finds, find{p, what, names})
}

func (r *roll) worst() pile {
	worst := Note
	for _, f := range r.finds {
		worst = max(worst, f.pile)
	}
	return worst
}

func (r *roll) exit() int {
	switch r.worst() {
	case Lost:
		return exitLost
	case Gap:
		return exitPartial
	}
	return exitAll
}

const shown = 10

func (r *roll) render(w io.Writer, all bool) {
	where := r.root
	if where == "" || where == "." {
		where = "the top of the backup"
	}
	fmt.Fprintf(w, "Immich at %s\n", printable(where))
	if r.dump != nil {
		from := r.dump.when.Format("2 January 2006 15:04")
		if v := dumpVersion(r.dump.path); v != "" {
			from += ", Immich " + v
		}
		fmt.Fprintf(w, "database of %s\n", from)
	}
	fmt.Fprintln(w)

	sort.SliceStable(r.finds, func(i, j int) bool { return r.finds[i].pile > r.finds[j].pile })
	for _, f := range r.finds {
		fmt.Fprintf(w, "    [%s] %s\n", f.pile, f.what)
		for i, name := range f.names {
			if i == shown && !all && len(f.names) > shown+1 {
				fmt.Fprintf(w, "             and %d more, --all prints them\n", len(f.names)-shown)
				break
			}
			fmt.Fprintf(w, "             %s\n", printable(name))
		}
		fmt.Fprintln(w)
	}

	if r.dump == nil {
		fmt.Fprintln(w, "There is no register to call, so no photo was checked.")
		return
	}
	fmt.Fprintf(w, "%d of %d photos and videos answered.\n", r.answers, r.total)
	switch {
	case r.total == 0 && r.worst() == Note:
		fmt.Fprintln(w, "The database has no photos in it, and neither does the backup.")
	case r.worst() == Note:
		fmt.Fprintln(w, "Nobody is missing.")
	case r.worst() == Gap:
		fmt.Fprintln(w, "Nothing checked is missing, and part of it was not checked.")
	}
}

// File names come from whoever uploaded them, and a terminal obeys whatever
// is printed to it.
func printable(s string) string {
	return strings.Map(func(c rune) rune {
		if c != '\n' && !unicode.IsPrint(c) {
			return '?'
		}
		return c
	}, s)
}
