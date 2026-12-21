# Clockwork

Clockwork is a small app for Inlex engineers that connects Toggl time to Jira tasks.
It runs on your own Windows PC and opens in your browser.

**Today**: see your open Jira tasks grouped by Engineering Project (EP) and press
**Start** to begin a Toggl timer on that task. The timer goes on the EP's Toggl project with the
description `<KEY> <task title>`, and the task moves to In Progress. You can also create a new task
under an epic and start it in one go.

Each EP group shows its **roadmap** column from the EP project (Now, Closing, Next, Later, Done),
and groups are ordered by it, Now first. Roadmap chips under the status filter hide or show whole
columns; both choices are remembered in your browser. Click a group's title to fold it away
(also remembered; Stale groups fold the same way). The roadmap is read from the EP ideas' "Roadmap"
field (read only) and refreshed with the task list. Each filter row has **All** and **None**, and
**Group by Roadmap** puts the EPs under a foldable heading per roadmap column, with **Expand all**,
**Collapse all** and **Collapse EPs only** (and per-column expand/collapse). Each EP has a **Jira**
link; hovering it shows the EP's description and how far its delivery epics have got (done / in
progress / to do, counted from their child issues), read from Jira when first needed.

The **Auto / Light / Dark** switch in the top bar picks the theme (Auto follows Windows). The **?**
marks explain each part of a page.

**Review** (end of day, or any earlier day): a chart of the week's tracked hours per day (tagged with a
task or not; click a day to review it) and a breakdown of the chosen day, then your Toggl time grouped by EP. For each EP, pick the task
the time was for (or create one) and optionally move it to In Progress, On Hold or Done. Entries
already tagged with a key show as matched, and you can update their status too. A preview lists
every change before anything happens. Then one **Apply** makes the Jira changes first, and tags the
untagged Toggl entries `<KEY> <description>` (or `<KEY> <task title>` if they had no description),
using Toggl's bulk edit: one API call per distinct description. Running and unsynced entries are
left alone.

**Stale**: grouped by epic, your open tasks that are older than 14 days (or 7 or 30) and have had no Toggl time in
that time, longest-neglected first, each with an **On Hold** button. "Last tracked" comes from
Toggl Desktop's own history (about 8 weeks), counting any entry whose description starts with the
task's key, so it makes no API calls and works whether the timer was started from Clockwork or
from Toggl. Epics, EP issues and tasks already On Hold are never listed.

## Install and run

1. Make sure Toggl Track for Windows (Toggl Desktop) is installed and signed in.
2. Download `clockwork.exe` from the [latest release](https://github.com/InlexEngineering/clockwork/releases/latest) and double-click it. That's the whole install: Clockwork copies itself to
   `%LOCALAPPDATA%\Programs\Clockwork` and adds a **Clockwork** shortcut to the Start menu and the
   desktop. No admin rights are needed. After that, open it from the shortcut, and delete the file
   you downloaded.
3. The first time, Clockwork asks for your Jira email and an API token. It links you to the page
   where you create the token.

If Windows shows "Windows protected your PC", click **More info**, then **Run anyway**. This is
because the exe isn't code-signed.

Clockwork opens in its own window (Microsoft Edge's app mode, or Chrome's if Edge isn't there), not a
browser tab, so it gets its own taskbar button. Run `clockwork.exe -tab` to use a normal tab instead. The
page can also be installed as an app from the browser's menu.

To close Clockwork, click **Quit Clockwork** at the bottom of the page. Opening it again while it's
running just brings the page back up. To update, download the new exe and double-click it: it closes
the older copy, replaces the installed one, and takes over. The Start menu shortcut is refreshed
too, and the desktop one if you've kept it.

To uninstall, delete the `%LOCALAPPDATA%\Programs\Clockwork` folder and the two shortcuts. Your
settings are in `%USERPROFILE%\.inlex\jira\clockwork.json` and the log in `%USERPROFILE%\.inlex\clockwork`.
Set `CLOCKWORK_NO_INSTALL=1` to run an exe without installing it.

## How it works

- **Toggl reads come from Toggl Desktop's local database**, not the API, because the free plan's
  API limit is very low. Clockwork copies `%LOCALAPPDATA%\Toggl Track\<id>\database.sqlite` (and
  its `-wal` file) to a temp folder and reads the copy. It never writes to Toggl Desktop's files.
  Toggl doesn't document this database, so a Toggl update could break it. If that happens, the page
  says so, and the reader in `internal/toggldesktop` is the one place to fix.
- **Toggl writes use the API.** Start uses 1 call, or 2 if another timer has to be stopped first.
  Stop uses 1. The page footer shows how many calls Clockwork has made since it started. The Toggl
  token is taken from Toggl Desktop, so there's nothing to set up.
- **Jira** is read and written with Jira Cloud REST v3, using your email and an API token. Issues
  in project `EP` (Jira Product Discovery) are never changed.
- **Credentials** live in `%USERPROFILE%\.inlex\jira\clockwork.json` (and, only if Toggl Desktop
  isn't used, `.inlex\toggl\clockwork.json`). They are never sent to the browser.
- The server listens on `127.0.0.1:7420` only, and refuses requests from other websites.
- Log file: `%USERPROFILE%\.inlex\clockwork\clockwork.log`.

### Grouping

Tasks are grouped by the EP number at the start of their parent epic's title (`EP-82 Pump upgrade`,
`EP102-…`, `EP-68 - Docs`). The Toggl project for a group is the active Toggl project whose name
starts with the same EP number. Tasks under non-EP epics get a group per epic, and tasks with no
epic go in "Not under an epic".

## Development

Requires Go 1.26+.

```sh
go test ./...
go run . -no-browser            # serve on http://localhost:7420
GOOS=windows GOARCH=amd64 go build -ldflags "-H=windowsgui -X main.version=dev" -o clockwork.exe .
```

The exe's icon, version info and manifest come from `winres/` and are compiled into
`rsrc_windows_amd64.syso`, which Go links in automatically. After changing `winres/`, or when
bumping the version, regenerate it:

```sh
go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64
```

If Windows Defender flags a new release, report it as a false positive at
<https://www.microsoft.com/en-us/wdsi/filesubmission> (choose "Incorrectly detected as malware").

**Releases are automatic.** Every merge to `main` (except README-only changes) publishes the next
patch version, for example v0.1.1 to v0.1.2, with `clockwork.exe` attached and the version stamped
into the exe's file details. For a bigger jump, go to **Releases → Draft a new release** on GitHub,
type a new tag such as `v0.2.0`, and click **Publish release**. The exe is attached a few minutes
later, and automatic releases carry on from that version.

Environment overrides for testing: `CLOCKWORK_HOME` (instead of `~/.inlex`) and
`CLOCKWORK_TOGGL_DB` (path to a Toggl Desktop database).

## Plan

1. **Today screen**: tasks by EP, Start and Stop timers, new task and start. *(done)*
2. **Review screen**: a day's entries by EP, match untagged time to tasks, set statuses, preview,
   then one Apply. *(done)*
3. **Stale screen**: open tasks with no tracked time in 14+ days, with one-click On Hold. Plus the
   installer and release automation. *(done)*
