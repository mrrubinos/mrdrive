package engine

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Inventory is what a folder holds after its last successful sync.
type Inventory struct {
	Files int
	Bytes int64
	// Conflicts are the paths of the copies that bisync renamed when both
	// sides changed one file, relative to the folder.
	Conflicts []string
}

// ErrNoListing is returned by [Folder.Inventory] before the first sync.
var ErrNoListing = errors.New("no bisync listing yet")

var (
	listingLine  = regexp.MustCompile(`^([-d]) +(-?\d+) \S+ \S+ (\S+) (".*")$`)
	conflictName = regexp.MustCompile(`\.conflict\d+$`)
)

// Inventory reads the local listing that the last successful sync left.
func (f *Folder) Inventory() (Inventory, error) {
	matches, err := filepath.Glob(filepath.Join(f.workdir, "*.path1.lst"))
	if err != nil {
		return Inventory{}, fmt.Errorf("find listing: %w", err)
	}
	if len(matches) == 0 {
		return Inventory{}, ErrNoListing
	}
	return readInventory(matches[0])
}

func readInventory(path string) (Inventory, error) {
	var inv Inventory
	err := scanListing(path, func(name string, e entry) {
		if e.dir {
			return
		}
		inv.Files++
		inv.Bytes += max(e.size, 0)
		if conflictName.MatchString(name) {
			inv.Conflicts = append(inv.Conflicts, name)
		}
	})
	if err != nil {
		return Inventory{}, err
	}
	return inv, nil
}

// entry is a file or a directory in a bisync listing.
type entry struct {
	dir     bool
	size    int64
	modTime time.Time
}

// listingTime is the layout of the modification times in a bisync listing.
const listingTime = "2006-01-02T15:04:05.000000000-0700"

// readEntries returns the entries of the listing at path whose names are in
// want.
func readEntries(path string, want map[string]bool) (map[string]entry, error) {
	entries := make(map[string]entry, len(want))
	err := scanListing(path, func(name string, e entry) {
		if want[name] {
			entries[name] = e
		}
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

func scanListing(path string, visit func(name string, e entry)) (err error) {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("read listing: %w", err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close listing: %w", closeErr))
		}
	}()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for n := 1; scanner.Scan(); n++ {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, e, err := parseListingLine(line)
		if err != nil {
			return fmt.Errorf("read listing %s: line %d: %w", path, n, err)
		}
		visit(name, e)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read listing %s: %w", path, err)
	}
	return nil
}

func parseListingLine(line string) (string, entry, error) {
	m := listingLine.FindStringSubmatch(line)
	if m == nil {
		return "", entry{}, errors.New("unknown format")
	}
	size, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return "", entry{}, err
	}
	modTime, err := time.Parse(listingTime, m[3])
	if err != nil {
		return "", entry{}, err
	}
	name, err := strconv.Unquote(m[4])
	if err != nil {
		return "", entry{}, err
	}
	return name, entry{dir: m[1] == "d", size: size, modTime: modTime}, nil
}
