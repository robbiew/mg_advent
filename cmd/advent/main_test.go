package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/robbiew/advent/internal/artpack"
	"github.com/robbiew/advent/internal/display"
	"github.com/robbiew/advent/internal/embedded"
	gd "github.com/robbiew/godoors"
	"golang.org/x/text/encoding/charmap"
)

func TestDoorProcess(t *testing.T) {
	if os.Getenv("MG_ADVENT_TEST_PROCESS") != "1" {
		t.Skip("subprocess helper")
	}
	main()
	os.Exit(0)
}

func runDoorProcess(t *testing.T, stdin string, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	commandArgs := append([]string{"-test.run=^TestDoorProcess$"}, args...)
	cmd := exec.CommandContext(ctx, os.Args[0], commandArgs...)
	cmd.Env = append(os.Environ(), "MG_ADVENT_TEST_PROCESS=1")
	cmd.Stdin = strings.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("door process: %v (%v), stderr: %s", err, ctx.Err(), stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected errors: %s", stderr.String())
	}
	return out
}

func dropFile(t *testing.T) string {
	t.Helper()
	return dropFileWithTime(t, 42)
}

// dropFileWithTime writes a door32.sys giving the caller minutesLeft minutes.
func dropFileWithTime(t *testing.T, minutesLeft int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "DOOR32.SYS")
	body := fmt.Sprintf("0\r\n0\r\n57600\r\nTest BBS\r\n1\r\nReal Name\r\nCaller\r\n255\r\n%d\r\n1\r\n3\r\n", minutesLeft)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDoorNoDetectAndDisconnect(t *testing.T) {
	for _, keys := range []string{"q", ""} {
		out := runDoorProcess(t, keys, "-path", dropFile(t), "-nodetect", "-noice", "-debug-disable-date")
		if bytes.Contains(out, []byte("\x1b[6n")) || bytes.Contains(out, []byte("\x1b[c")) {
			t.Fatal("-nodetect sent a probe")
		}
		if bytes.Contains(out, []byte("\x1b[?33;34;35")) {
			t.Fatal("-noice sent an iCE mode sequence")
		}
		if !bytes.Contains(out, []byte(display.ShowCursor)) {
			t.Fatal("cursor was not restored")
		}
	}
}

func TestDoorRestoresBBSTerminalBlinkModes(t *testing.T) {
	for _, mode := range []string{"interactive", "logon"} {
		t.Run(mode, func(t *testing.T) {
			args := []string{"-path", dropFile(t), "-nodetect", "-debug-date=2026-12-08"}
			keys := "\r"
			if mode == "logon" {
				args = append(args, "-logon")
				keys = ""
			}
			out := runDoorProcess(t, keys, args...)
			enter := []byte("\x1b[?33;34;35s\x1b[?33;34;35l")
			exit := []byte("\x1b[0m\x1b[?33;34;35u")
			blink := regexp.MustCompile(`\x1b\[(?:[0-9]+;)*5(?:;[0-9]+)*m`).FindIndex(out)
			start, end := bytes.Index(out, enter), bytes.Index(out, exit)
			if start < 0 || blink == nil || blink[0] < start+len(enter) || end < blink[1] {
				t.Fatal("expected CTerm mode save/reset, blinking artwork, and mode restore in order")
			}
		})
	}
}

func TestDoorProbeKeepsTypedQuit(t *testing.T) {
	out := runDoorProcess(t, "q\x1b[25;80R\x1b[?1;2c", "-path", dropFile(t), "-debug-disable-date")
	if !bytes.Contains(out, []byte("\x1b[6n")) {
		t.Fatal("expected size probe")
	}
	if !bytes.Contains(out, []byte(display.ShowCursor)) {
		t.Fatal("session did not finish")
	}
	withoutQuit := runDoorProcess(t, "\x1b[25;80R\x1b[?1;2c", "-path", dropFile(t), "-debug-disable-date")
	if bytes.Count(out, []byte(display.EraseScreen)) <= bytes.Count(withoutQuit, []byte(display.EraseScreen)) {
		t.Fatal("typed quit was lost during probe; goodbye screen was not shown")
	}

}

func TestDoorNavigationAndLogon(t *testing.T) {
	baseline := runDoorProcess(t, "q", "-local", "-nodetect", "-debug-disable-date")
	navigated := runDoorProcess(t, "\r\x1b[6~\x1b[5~\x1b[H\x1b[Fqq", "-local", "-nodetect", "-debug-disable-date")
	if bytes.Count(navigated, []byte(display.EraseScreen)) <= bytes.Count(baseline, []byte(display.EraseScreen)) {
		t.Fatal("navigation keys did not render new screens")
	}
	runDoorProcess(t, "q", "-path", dropFile(t), "-logon", "-nodetect", "-debug-disable-date")
}

func TestGoDoorsUserMetadata(t *testing.T) {
	info := gd.DropFile{Alias: "Caller", TimeLeft: 42, Emulation: 1, Node: 3}
	user := getUserInfo(false, &info)
	if user.Alias != "Caller" || user.TimeLeft != 42*time.Minute || user.NodeNum != 3 || user.Emulation != 1 {
		t.Fatalf("user: %+v", user)
	}
	if user := getUserInfo(true, &info); user.Alias != "SysOp" {
		t.Fatalf("local user: %+v", user)
	}
}

// artLine returns a middle line of an art file as the local-mode door renders
// it: the engine keeps CP437 and converts to UTF-8 on output.
func artLine(t *testing.T, path string) []byte {
	t.Helper()
	de := newDisplayEngine(80, 25, embedded.ArtFS)
	lines, err := de.LoadAnsiLines(path)
	if err != nil {
		t.Fatalf("load %s: %v", path, err)
	}
	sample := ""
	if len(lines) >= 6 {
		sample = lines[5]
	} else {
		// Art drawn for autowrap has a few very long lines; take a stretch
		// from the middle of the longest (CP437 is one byte per character).
		longest := ""
		for _, l := range lines {
			if len(l) > len(longest) {
				longest = l
			}
		}
		if len(longest) < 200 {
			t.Fatalf("%s: too little art to sample", path)
		}
		mid := len(longest) / 2
		sample = longest[mid : mid+80]
	}
	line, err := charmap.CodePage437.NewDecoder().Bytes([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	return line
}

func TestOffSeasonOpensArchive(t *testing.T) {
	welcome := artLine(t, "art/2025/WELCOME.ANS")
	notYet := artLine(t, "art/common/NOTYET.ANS")

	out := runDoorProcess(t, "q", "-local", "-nodetect", "-debug-date=2026-07-04")
	if bytes.Contains(out, notYet) {
		t.Fatal("off-season door showed NOTYET instead of the archive")
	}
	if !bytes.Contains(out, welcome) {
		t.Fatal("off-season door did not open the newest past season (2025)")
	}
}

func TestLogonOffSeasonIsSilent(t *testing.T) {
	out := runDoorProcess(t, "", "-path", dropFile(t), "-logon", "-debug-date=2026-07-04")
	if len(out) != 0 {
		t.Fatalf("off-season logon wrote %d bytes; want nothing (no probe, no art)", len(out))
	}
}

// TestLogonIgnoresTypeAhead checks that a key already waiting when the door
// starts (the LF after the caller's Enter at the BBS) doesn't dismiss today's
// door, and that a real key afterwards does.
func TestLogonIgnoresTypeAhead(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestDoorProcess$",
		"-path", dropFile(t), "-logon", "-nodetect", "-debug-date=2025-12-03")
	cmd.Env = append(os.Environ(), "MG_ADVENT_TEST_PROCESS=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	stdin.Write([]byte("\n"))
	select {
	case err := <-done:
		t.Fatalf("logon exited on type-ahead (err %v); today's door was not shown", err)
	case <-time.After(1500 * time.Millisecond):
	}
	stdin.Write([]byte("x"))
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("door process: %v", err)
		}
	case <-time.After(5 * time.Second):
		cmd.Process.Kill()
		t.Fatal("logon did not exit after a key press")
	}
	if !bytes.Contains(stdout.Bytes(), []byte(display.ShowCursor)) {
		t.Fatal("terminal was not restored")
	}
}

func TestPlausibleTermSize(t *testing.T) {
	for _, tc := range []struct {
		w, h int
		ok   bool
	}{
		{80, 25, true}, {132, 50, true}, {80, 24, true},
		{80, 12, false},   // half-height answer seen from mTelnet (issue #2)
		{40, 25, false},   // too narrow for the art
		{999, 999, false}, // terminal didn't clamp the probe cursor
	} {
		if got := plausibleTermSize(tc.w, tc.h); got != tc.ok {
			t.Errorf("plausibleTermSize(%d, %d) = %v, want %v", tc.w, tc.h, got, tc.ok)
		}
	}
}

func TestSessionLimitUsesBBSTimeLeft(t *testing.T) {
	if got := sessionLimit(display.User{TimeLeft: 42 * time.Minute}); got != 42*time.Minute {
		t.Fatalf("limit = %v, want the caller's 42 minutes", got)
	}
	if got := sessionLimit(display.User{TimeLeft: 600 * time.Minute}); got != maxSessionTime {
		t.Fatalf("limit = %v, want cap %v", got, maxSessionTime)
	}
	// An explicit zero from door32.sys means the caller is out of time.
	if got := sessionLimit(getUserInfo(false, &gd.DropFile{TimeLeft: 0})); got != 0 {
		t.Fatalf("zero minutes left: limit = %v, want 0", got)
	}
	if got := sessionLimit(display.User{TimeLeft: -5 * time.Minute}); got != 0 {
		t.Fatalf("negative time left: limit = %v, want 0", got)
	}
}

func TestDoorWithNoTimeLeftReturnsToBBS(t *testing.T) {
	out := runDoorProcess(t, "", "-path", dropFileWithTime(t, 0), "-nodetect", "-debug-disable-date")
	if !bytes.Contains(out, []byte("Your time is up")) {
		t.Fatal("caller with no time left was not told their time is up")
	}
	if bytes.Contains(out, []byte(display.HideCursor)) {
		t.Fatal("door started the session (drew art) for a caller with no time left")
	}
}

// welcome2026 identifies a menu line unique to the 2026 welcome art.
const welcome2026 = "[ENTER] 2026 Calendar"

func stripTestANSI(out []byte) []byte {
	return regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`).ReplaceAll(out, nil)
}

// A new season's art ships before December: it must stay hidden until Dec 1
// and open as the live season on the day.
func TestNewSeasonOpensOnDecemberFirst(t *testing.T) {
	before := runDoorProcess(t, "q", "-local", "-nodetect", "-debug-date=2026-11-10")
	if bytes.Contains(stripTestANSI(before), []byte(welcome2026)) {
		t.Fatal("2026 art was visible in November")
	}
	during := runDoorProcess(t, "q", "-local", "-nodetect", "-debug-date=2026-12-03")
	if !bytes.Contains(stripTestANSI(during), []byte(welcome2026)) {
		t.Fatal("2026 did not open as the live season on Dec 3")
	}
}

// runDoorScript runs the door with keys sent over time: each step is a
// string to type or a time.Duration to wait. Stdin closes after the last step.
func runDoorScript(t *testing.T, args []string, steps ...any) []byte {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestDoorProcess$"}, args...)...)
	cmd.Env = append(os.Environ(), "MG_ADVENT_TEST_PROCESS=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	for _, step := range steps {
		switch s := step.(type) {
		case string:
			stdin.Write([]byte(s))
		case time.Duration:
			time.Sleep(s)
		}
	}
	stdin.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("door process: %v", err)
		}
	case <-time.After(10 * time.Second):
		cmd.Process.Kill()
		t.Fatal("door did not exit")
	}
	return stdout.Bytes()
}

func TestHelpScreen(t *testing.T) {
	out := runDoorProcess(t, "?xq", "-local", "-nodetect", "-debug-date=2026-07-04")
	if !bytes.Contains(out, []byte("Advent Calendar keys")) || !bytes.Contains(out, []byte("type a door number")) {
		t.Fatal("? did not show the key help")
	}
}

func TestOffSeasonCountdown(t *testing.T) {
	out := runDoorProcess(t, "q", "-local", "-nodetect", "-debug-date=2026-11-10")
	if !bytes.Contains(out, []byte("The 2026 calendar opens in 21 days")) {
		t.Fatal("welcome screen did not show the countdown")
	}
	if out := runDoorProcess(t, "q", "-local", "-nodetect", "-debug-date=2026-12-03"); bytes.Contains(out, []byte("calendar opens")) {
		t.Fatal("countdown shown during the season")
	}
}

func TestArtistCredits(t *testing.T) {
	// 2025 door 1 is "Lamplight" by LDA / Mistigris.
	out := runDoorProcess(t, "\raxqq", "-local", "-nodetect", "-debug-date=2026-07-04")
	for _, want := range []string{"About this art", "Lamplight", "LDA", "Mistigris"} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("credits panel is missing %q", want)
		}
	}
}

func TestEnterOpensTodaysDoor(t *testing.T) {
	today := artLine(t, "art/2025/03_DEC25.ANS")
	first := artLine(t, "art/2025/01_DEC25.ANS")
	out := runDoorProcess(t, "\rqq", "-local", "-nodetect", "-debug-date=2025-12-03")
	if !bytes.Contains(out, today) {
		t.Fatal("Enter on 3 December did not open door 3")
	}
	if !bytes.Equal(today, first) && bytes.Contains(out, first) {
		t.Fatal("Enter opened door 1 during the season")
	}
}

func TestJumpToDoorNumber(t *testing.T) {
	door12 := artLine(t, "art/2025/12_DEC25.ANS")
	out := runDoorScript(t, []string{"-local", "-nodetect", "-debug-date=2026-07-04"},
		"\r", 300*time.Millisecond, "12", 300*time.Millisecond, "qq")
	if !bytes.Contains(out, door12) {
		t.Fatal("typing 12 on a door did not open door 12")
	}
}

func TestSlideshowWaitsForKey(t *testing.T) {
	door1 := artLine(t, "art/2025/01_DEC25.ANS")
	out := runDoorProcess(t, "s", "-local", "-nodetect", "-debug-date=2026-07-04")
	if !bytes.Contains(out, []byte("A new day every 8s. Any key stops the slideshow.")) ||
		!bytes.Contains(out, []byte("Press any key to begin.")) {
		t.Fatal("slideshow intro is missing")
	}
	if bytes.Contains(out, door1) {
		t.Fatal("slideshow opened a door before the caller confirmed")
	}
}

func TestSlideshowAdvances(t *testing.T) {
	door1 := artLine(t, "art/2025/01_DEC25.ANS")
	door3 := artLine(t, "art/2025/03_DEC25.ANS")
	out := runDoorScript(t, []string{"-local", "-nodetect", "-debug-date=2026-07-04", "-slide=150ms"},
		300*time.Millisecond, "s", 400*time.Millisecond, " ", 900*time.Millisecond, "q", 200*time.Millisecond, "qq")
	intro := bytes.Index(out, []byte("Press any key to begin."))
	first := bytes.Index(out, door1)
	third := bytes.Index(out, door3)
	if intro < 0 || first <= intro || third <= first {
		t.Fatal("expected the intro, door 1 and door 3 in that order")
	}
	if bytes.Contains(out[first:], []byte("any key stops")) {
		t.Fatal("slideshow printed instructions over the art")
	}
}

func TestDigestPackThroughDoor(t *testing.T) {
	args := []string{"-local", "-nodetect", "-debug-date=2026-12-25"}
	out := runDoorProcess(t, "\r13\ra", args...)
	if !bytes.Contains(out, []byte("RANDERS")) {
		t.Fatal("December 13 credits did not come from MEMBERS.ANS")
	}
	const digest = "ADVENT26-DIGEST.ANS"
	data, err := embedded.ArtFS.ReadFile("art/2026/" + digest)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	replacement := bytes.Replace(data, []byte("ct&lda"), []byte("NEWART"), 1)
	if bytes.Equal(data, replacement) {
		t.Fatal("test marker missing from digest")
	}
	if err := os.WriteFile(filepath.Join(dir, digest), replacement, 0600); err != nil {
		t.Fatal(err)
	}
	out = runDoorProcess(t, "\r1\r", append(args, "-art-pack", dir)...)
	if !bytes.Contains(out, []byte("NEWART")) {
		t.Fatal("external digest did not reach the renderer")
	}
}

func TestDigestYearMenusOpenHistoricalCalendar(t *testing.T) {
	args := []string{"-local", "-nodetect", "-debug-date=2026-12-01"}
	archive := artLine(t, "art/2025/01_DEC25.ANS")
	for _, keys := range []string{"3\r", "\r\x1b[C3\r"} {
		out := runDoorProcess(t, keys, args...)
		if !bytes.Contains(stripTestANSI(out), []byte("[3] 2025")) ||
			!bytes.Contains(stripTestANSI(out), []byte(welcome2026)) ||
			!bytes.Contains(out, archive) {
			t.Fatalf("2026 menu did not advertise and open the 2025 archive for %q", keys)
		}
		if keys[0] == '\r' && (!bytes.Contains(stripTestANSI(out), []byte("TOMORROW!")) ||
			bytes.Count(stripTestANSI(out), []byte("[3] 2025")) < 2) {
			t.Fatal("comeback menu does not list the archives")
		}
	}
}

func TestSelectedYearKeyOpensTodaysArt(t *testing.T) {
	out := runDoorProcess(t, "4a", "-local", "-nodetect", "-debug-date=2026-12-13")
	if !bytes.Contains(stripTestANSI(out), []byte(welcome2026)) ||
		!bytes.Contains(out, []byte("2026/13_DEC26.ANS")) ||
		!bytes.Contains(out, []byte("RANDERS")) {
		t.Fatal("pressing 4 on the 2026 welcome screen did not open today's art")
	}
}

func TestDigestHeadingDoesNotAddDisplayRows(t *testing.T) {
	pack, err := artpack.New(embedded.ArtFS, "")
	if err != nil {
		t.Fatal(err)
	}
	de := display.NewDisplayEngine(display.DisplayConfig{Mode: display.ModeCP437Raw, Width: 80, Height: 24}, pack)
	for _, tc := range []struct{ day, rows int }{{17, 24}, {18, 25}, {24, 25}} {
		rows, err := de.LoadAnsiLines(fmt.Sprintf("art/2026/%02d_DEC26.ANS", tc.day))
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != tc.rows {
			t.Errorf("December %d displays %d rows, want %d", tc.day, len(rows), tc.rows)
		}
	}
}

func TestEscapeBackAndQuit(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "door.log")
	out := runDoorProcess(t, "m\x1b3\r1\x1b\x1bx",
		"-local", "-nodetect", "-debug-date=2026-12-01", "-log", logPath)
	for _, want := range []string{"[Q/Esc] Quit", "Directory of C:", "Go to door: 1_"} {
		if !bytes.Contains(stripTestANSI(out), []byte(want)) {
			t.Errorf("session did not show %q", want)
		}
	}
	if !bytes.Contains(out, artLine(t, "art/2025/01_DEC25.ANS")) {
		t.Error("session did not reach the 2025 archive")
	}

	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(stripTestANSI(out), []byte(welcome2026)) != 3 ||
		!bytes.Contains(log, []byte("user requested exit")) {
		t.Fatal("Esc did not return from Members and the archive and then quit")
	}
}

func TestRowsOverrideProtectsBottomRight(t *testing.T) {
	out := runDoorProcess(t, "3\r", "-path", dropFile(t), "-nodetect", "-rows", "24", "-debug-date=2026-12-01")
	lastRow := []byte("\x1b[24;1H")
	last := bytes.LastIndex(out, lastRow)
	if last < 0 || bytes.Contains(out, []byte("\x1b[25;1H")) {
		t.Fatal("the 80x24 override did not bound the art to row 24")
	}
	cells := regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`).ReplaceAll(out[last+len(lastRow):], nil)
	if len(cells) != 79 || bytes.ContainsAny(cells, "\r\n") {
		t.Fatalf("the last art row must occupy 79 cells without a line break, got %q", cells)
	}
}

func TestBBSProbesCallerDimensions(t *testing.T) {
	for _, rows := range []int{24, 25} {
		t.Run(fmt.Sprint(rows), func(t *testing.T) {
			logPath := filepath.Join(t.TempDir(), "door.log")
			// The 2025 archive key arrives while the terminal replies are in flight.
			keys := fmt.Sprintf("3\x1b[%d;80R\x1b[=67;84;101;114;109;1;316c", rows)
			out := runDoorProcess(t, keys, "-path", dropFile(t), "-debug-date=2026-12-01", "-log", logPath)
			if !bytes.Contains(out, []byte("\x1b[6n")) || !bytes.Contains(out, []byte("NAVIGATE")) {
				t.Fatal("BBS probe did not query the caller and preserve the archive key")
			}
			data, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(data, []byte(fmt.Sprintf("width=80 height=%d", rows))) {
				t.Fatalf("door did not use the caller's dimensions: %s", data)
			}
		})
	}
}

func Test2026WelcomeArtFitsItsMenuOn24Rows(t *testing.T) {
	out := stripTestANSI(runDoorProcess(t, "a", "-local", "-nodetect", "-rows", "24", "-debug-date=2026-12-01"))
	for _, want := range []string{welcome2026, "[Q/Esc] Quit", "[?] Help", "[A] Credits", "[1] 2023", "[2] 2024", "[3] 2025", "[I] Info", "[M] Members", "[S] Slideshow", "The Green Herring"} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("welcome art did not show %q on a 24-row terminal", want)
		}
	}
}

func Test2026ComebackMenuReopensLastDayOnEnter(t *testing.T) {
	out := stripTestANSI(runDoorProcess(t, "\r\x1b[C\ra", "-local", "-nodetect", "-rows", "24", "-debug-date=2026-12-13"))
	for _, want := range []string{"COME BACK", "TOMORROW!", "[Q/Esc] Quit", "[?] Help", welcome2026, "[A] Credits", "[1] 2023", "[2] 2024", "[3] 2025", "[M] Members", "[S] Slideshow", "[I] Info", "2026/13_DEC26.ANS", "RANDERS"} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("comeback flow did not show %q on a 24-row terminal", want)
		}
	}
	if bytes.Count(out, []byte(welcome2026)) != 2 {
		t.Fatal("welcome and comeback should both display the 2026 menu")
	}
}
