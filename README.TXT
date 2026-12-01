MiSTiGRiS ADVENT CALENDAR BBS DOOR
Programmed by J0hnny A1pha
https://github.com/robbiew/mg_advent
====================================

COMMAND LINE SWITCHES
---------------------
Use -path for BBS play or -local for a local session.

  -path <path>
      door32.sys, or the directory containing it

  -local
      Run locally with UTF-8 output

  -art-pack <directory>
      Load an external ADVENTyy-DIGEST.ANS and companion files. Replace
      the pack files and relaunch the door to pick up changes.

  -logon
      Logon mode: show today's door (30 seconds or until a key is
      pressed), then exit. Outside the December season it exits at once
      without output, so it can stay in your logon event all year.

  -nodetect
      Skip the caller terminal probe. The default is 80x25.

  -rows <count>
      Override the detected height. Normally the door measures it.

  -noice
      Leave terminal blink/iCE modes alone. By default, SyncTERM/CTerm
      modes are saved at entry, set for blinking art, and restored at exit.

  -slide <duration>
      Slideshow speed, e.g. 5s (default 8s)

  -log <file>
      Append a detailed log to this file. Without it, only errors are
      written, to stderr (which some BBSes show to the caller).

  -debug-date <YYYY-MM-DD>
      Pretend today is this date, for previewing a season

  -debug-disable-date
      Unlock every installed year and day

  -version
      Show version and author information


KEYS
----
  Welcome   Right arrow / Enter: open the calendar
            1-9: pick a year (1 = oldest). Press its number again to open.
            [ ] or PgUp/PgDn: previous / next year
            I: info file   M: member list   Q / Esc: quit
  Comeback  Enter / Left: return to the last open day
  Day       Left / Right: previous / next door   Up / Down: scroll tall art
            Home / End: first / last open door   PgUp / PgDn: five doors
            Type 1-25: jump to that door   Q / Esc: back to welcome
  Anywhere  A: art credits   ?: key help
  Slideshow S from a menu or day opens the intro. Any key begins or stops.


HOW THE CALENDAR OPENS
----------------------
Past years can be browsed in full at any time of year. The current year
opens one door per day from December 1st to 25th. Years whose season has
not started yet stay hidden. Press Right on the last open day to see
Come Back Tomorrow while there are days left to unlock. Use -debug-date
to preview a particular date or -debug-disable-date to unlock every day.

Sessions end after 5 minutes without a key or when the caller's BBS time
runs out (at most 2 hours).


EXAMPLES
--------
Run as a BBS door (no batch file needed):
  advent -path /path/to/node/dir
  advent -path /path/to/door32.sys

Run in logon mode:
  advent -logon -path /path/to/node/dir


WINDOWS SUPPORT
---------------
Current releases use GoDoors and require Windows 10 / Server 2016 or later.
Windows 7 and the former Go 1.20 build path are no longer supported.

IMPORTANT NOTE FOR LINUX USERS
------------------------------
If possible, build your executable from the Go source to avoid any version 
incompatibilities (like GLIB-C):

https://github.com/robbiew/mg_advent
