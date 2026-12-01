// Package artpack exposes digest screens and companion files through a shared FS.
package artpack

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/robbiew/advent/internal/art"
	gd "github.com/robbiew/godoors"
)

var digestName = regexp.MustCompile(`^ADVENT([0-9]{2})-DIGEST\.ANS$`)

// Work on a Latin-1 projection: Go regexp requires UTF-8, the source is CP437.
var heading = regexp.MustCompile("\u00da\u00c4Dec ([0-9]{2}) - [^\r\n]*? \u00c4{3,}(?:\u00bf|\r?\n)")
var sgr = regexp.MustCompile(`\x1b\[[0-9;]*m`)

var member = regexp.MustCompile(`(?m)^ +([0-9]{2})_DEC([0-9]{2}) ANS +([^\r\n]+)`)

// FS is the startup snapshot of embedded and external art.
type FS struct {
	fs.FS
	credits map[string]art.Credits
}

// ArtCredits returns the credits recorded for a virtual daily screen.
func (f *FS) ArtCredits(name string) (art.Credits, bool) {
	c, ok := f.credits[name]
	return c, ok
}

// New keeps the embedded collection and optionally overlays one external pack.
// Every consumer (including Stat/ReadDir) sees the same virtual daily files.
func New(base fs.FS, external string) (*FS, error) {
	files := map[string][]byte{}
	err := fs.WalkDir(base, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(base, name)
		if err != nil {
			return err
		}
		files[name] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	if external != "" {
		entries, err := os.ReadDir(external)
		if err != nil {
			return nil, fmt.Errorf("art pack: %w", err)
		}
		var names []string
		for _, entry := range entries {
			if digestName.MatchString(entry.Name()) && entry.Type().IsRegular() {
				names = append(names, entry.Name())
			}
		}
		if len(names) != 1 {
			return nil, fmt.Errorf("art pack must contain exactly one ADVENTyy-DIGEST.ANS")
		}
		match := digestName.FindStringSubmatch(names[0])
		yy, _ := strconv.Atoi(match[1])
		year := 2000 + yy
		if year < 2023 {
			return nil, fmt.Errorf("art pack year %d predates the calendar", year)
		}
		dir := fmt.Sprintf("art/%d", year)
		// Keep all supplied release/credit/license files, not just the digest.
		for _, entry := range entries {
			if !entry.Type().IsRegular() {
				continue
			}
			data, err := os.ReadFile(filepath.Join(external, entry.Name()))
			if err != nil {
				return nil, err
			}
			files[path.Join(dir, entry.Name())] = data
		}
	}
	result := &FS{credits: map[string]art.Credits{}}
	names := make([]string, 0, len(files))
	for name := range files {
		if digestName.MatchString(path.Base(name)) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		dir := path.Dir(name)
		match := digestName.FindStringSubmatch(path.Base(name))
		yy, _ := strconv.Atoi(match[1])
		year := 2000 + yy
		if path.Base(dir) != strconv.Itoa(year) {
			return nil, fmt.Errorf("digest %s is in the wrong year directory", name)
		}
		days, err := Parse(files[name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		members := sgr.ReplaceAllString(gd.TrimStringFromSauce(string(files[path.Join(dir, "MEMBERS.ANS")])), "")
		authors := map[int]string{}
		for _, entry := range member.FindAllStringSubmatch(members, -1) {
			if entry[2] != match[1] {
				continue
			}
			day, _ := strconv.Atoi(entry[1])
			author, _, _ := strings.Cut(entry[3], "  ")
			authors[day] = strings.TrimSpace(author)
		}
		for i, data := range days {
			for _, name := range art.DayFileNames(year, i+1) {
				file := path.Join(dir, name)
				files[file] = data
				if author := authors[i+1]; author != "" {
					result.credits[file] = art.Credits{Artist: author, Group: "Mistigris"}
				}
			}
		}

		screens := map[string]string{
			"WELCOME.ANS":  fmt.Sprintf("Mistigris Advent Calendar %d\r\n\r\n25 days of ANSI art.\r\nUse the calendar controls below to explore.\r\nI: Info   M: Members   ?: Help   Q: Quit", year),
			"COMEBACK.ANS": "Thanks for visiting the Mistigris Advent Calendar!\r\nCome back for the next daily artwork.",
		}
		for file, text := range screens {
			key := path.Join(dir, file)
			if _, exists := files[key]; !exists {
				files[key] = []byte("\x1b[0m" + text + "\x1b[0m")
			}
		}
	}
	// ZIP's standard-library FS provides directory enumeration, Stat, and Open.
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	names = names[:0]
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		file, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return nil, err
		}
		if _, err = file.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	reader, err := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	if err != nil {
		return nil, err
	}
	result.FS = reader
	return result, nil
}

// Parse retains exact daily byte slices, excluding headings and SAUCE metadata.
func Parse(raw []byte) ([][]byte, error) {
	data := []byte(gd.TrimStringFromSauce(string(raw)))
	// One rune per source byte; map UTF-8 match offsets back to source offsets.
	var projected strings.Builder
	offsets := []int{0}
	for i, b := range data {
		value := string(rune(b))
		projected.WriteString(value)
		for j := 0; j < len(value); j++ {
			offsets = append(offsets, i+1)
		}
	}
	text := projected.String()
	matches := heading.FindAllStringSubmatchIndex(text, -1)
	if len(matches) != 25 {
		return nil, fmt.Errorf("expected 25 dated sections, got %d", len(matches))
	}
	days := make([][]byte, 25)
	for i, m := range matches {
		day, _ := strconv.Atoi(text[m[2]:m[3]])
		if day != i+1 {
			return nil, fmt.Errorf("expected day %d, got %d", i+1, day)
		}
		start, stop := offsets[m[1]], len(data)
		if i+1 < len(matches) {
			stop = offsets[matches[i+1][0]]
		}
		// The malformed heading's line ending belongs to the heading, not the art.
		art := data[start:stop]
		if len(bytes.TrimSpace(sgr.ReplaceAll(art, nil))) == 0 {
			return nil, fmt.Errorf("day %d is empty", day)
		}
		days[i] = art
	}
	return days, nil
}
