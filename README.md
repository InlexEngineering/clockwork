# Clockwork

Clockwork is a small app for Inlex engineers that tracks time on Jira tasks. It runs on your own
Windows PC and opens in its own window. The time you track is logged on each task in Jira as a
worklog, so the team's reports come straight from Jira.

Clockwork has four tabs: **Today**, **Calendar**, **Tasks** and **Team**.

**Today**: the time you've tracked, newest first, like Toggl's list: today, then the last week, one
box per day with its total. Press ▶ on an entry to carry on with that task, and **Edit** on a day to
fix times, move or delete entries, or add time you forgot (see Edit a day, below). Under today's
entries, **Wrap up** lists your tasks worked on today with one-click **In Progress**, **On Hold**
and **Done**. Beside the list (above it in a small window) is **My week**: the tasks you picked for this
week, in order, then your other open tasks in any EP you planned as a whole, marked **Suggested from** that EP. Below it
are the tasks you're likely to start next: **Pick up where you left
off** (the last 5 you tracked), **Your tasks in progress** (up to 8), and the **General** tasks
(Meetings, Admin…). A task in My week isn't listed again below it. The lists are kept short on purpose, so a long task list never fills the page;
everything else is on Tasks.

**Tasks** opens on **My week** (below). **All my tasks**, beside it, shows your open Jira tasks grouped
by Engineering Project (EP); press ▶ to begin a timer on a task. The task moves to In Progress. Starting another task, or
**Stop**, ends the timer and logs the time on the task in Jira. You can also create a new task under
an epic and start it in one go.

Each EP group shows its **roadmap** column from the EP project (Now, Closing, Next, Later, Done),
and groups are ordered by it, Now first. Click a group's title to fold it away (remembered; Gone
quiet groups fold the same way).

Search and **Filter** sit beside the tabs, so the list keeps the room even in a small window. The
Filter menu has:

- **Assignee**: your own tasks (**Me**), one teammate's, **Unassigned** ones, or **Everyone**'s.
  All my tasks always opens on your own. Starting an unassigned task assigns it to you; starting a
  teammate's only tracks your time on it.
- **Status** and **EP roadmap**: click one to show only that one, click it again to show everything,
  or Ctrl+click to show a few at once. **All** and **None** set the whole row. Both choices are
  remembered in your browser.
- **Group by** EP, Jira space or Roadmap. Jira space lists each space with its EPs, and their tasks
  under those; an EP with tasks in two spaces is under both, with only that space's tasks. Roadmap has
  a heading per roadmap column. The headings fold, and the choice is remembered.

The two arrow icons beside Filter collapse and expand the list. Grouped by Jira space
or roadmap, they go a level at a time: collapse folds the EPs, then the spaces or columns, and expand
opens them in the other order. The icon beside a heading's own arrow collapses or expands just the EPs in it.

The filters in use show under the tabs; click one to clear it. **↻** re-reads Jira now. The roadmap
comes from the EP ideas' "Roadmap" field (read only) and is refreshed with the task list. Each EP has
a **Jira** link; hovering it shows the EP's description and its delivery epics, read from Jira when first needed.

**Click a task's title** (here, in My week, in Gone quiet or in Today's list) to see its details: status, assignee,
priority, description and the latest **comments**. **Edit** lets you change them, and **Add a comment** goes straight to
the comment box. **Mark as done** moves the task to Done in one click, and is there when Jira lets it move to Done. The statuses are the ones Jira lets
that task move to. General tasks keep theirs, and stay unassigned. **Save**, or Ctrl+Enter, writes it to Jira. The description is
plain text: start a line with `-` for a list or `- [ ]` for a checklist (`[x]` is ticked), and `**bold**`, `# heading`
and `[text](https://…)` work too. Images, tables, mentions and anything else the box can't show appear as a marker such as
`⟦1: image or file⟧`; leave the marker in and Jira keeps the original. If someone else changes the description
while you have it open, Clockwork says so and saves nothing over theirs.

**Subtasks** are a task's checklist. A task that has some shows how many are done, such as `1/2`, beside its title in
All my tasks, My week and Gone quiet, on Today and on the running timer; click it to see them. The task's details list them with how many are done, and each links to Jira.
Tick one to move it to Done in Jira, or untick it to move it back to To Do. To add one, type its title under the list and press Enter; it starts with nobody assigned. They aren't in any list or search, and can't be planned or timed: time goes on the task itself.
Time logged on a subtask in Jira counts towards its task, and that task's EP, in Team and Reports.

The **bar** on each EP's heading is how far its delivery has got: green is done, blue is in progress,
and the numbers are tasks done out of all of them. It counts everyone's tasks in the EP's delivery
epics, not just yours, and an EP whose epics have no tasks has no bar.

**Running timer**: whatever tab you are on, a bar at the top shows the task, its EP, the time so far and
**Stop**. Click the time it started to change it.

**What are you working on?**: with no timer running, the same place holds a search box. Type to find
one of your tasks and press Enter to start it. Or pick an EP first, in the smaller box on its left (typing
`EP-17 uat` in the main box does it in one go), to search everyone's open tasks in it: the ones you tracked lately come first, then your In
Progress and Up Next, unassigned ones, your others, and teammates'. Starting an unassigned task
assigns it to you. Starting a teammate's only tracks your time on it. **+ New task** adds what you
typed to that EP and starts it. The EP box lists the EPs in **My week** first (planned as a whole, or with a task
you planned), then the ones you tracked lately, those with your open tasks, then the rest by roadmap column. **✕** in the EP box goes back to **All EPs**.

**Tray menu**: right-click the tray icon to see the running task and its EP, stop the timer, or switch to a
recent task.

**Quick entry**: with no timer running, click the tray icon for the same search box in a small floating
window. Pick a task and press Enter to start it. Esc, or a click anywhere else, closes it.

**Resume**: press ▶ beside an entry on Today, or right-click an entry on the calendar and choose
**Continue this entry**, to start a timer on the same task now. The right-click menu can also start a
timer from the end of the last entry, for when you forgot to start one.

**General time**: the General space in Jira (GEN) holds standing tasks (Meetings, Admin, Support, Leave)
that stay open and unassigned. Everyone sees them on Today, marked **Team**, and starting one never
changes its status. Gone quiet leaves them out. To add another, create a task in GEN and leave it
unassigned.

**Forgotten timers.** Clockwork notices when the PC was asleep or Clockwork was closed for 10
minutes or more while a timer was running, for example a timer left on overnight. The next time it
runs, its window comes up on Today and asks what to do:

- **Discard idle time** stops the timer at the time you left.
- **Discard idle time and continue** does the same, and carries on with the task from when you came back.
- **Start a new entry for idle time** stops the timer at the time you left, then asks for the task
  you've been on since. A timer starts on it from that time.
- **Keep idle time** leaves it all on the task.

Nothing is logged in Jira until you choose.

It can also ask when you walk away from a PC that stays awake: after 10 minutes with no keyboard or
mouse use, or with the screen locked. Press **Turn on** on Today (or in Settings) and allow it when the
browser asks. This works while a Clockwork window is open. Clockwork is told only that you're away or
back, not what you type or click.

**Edit a day** (the **Edit** link beside a day on Today): a chart of the week's hours per day (in Jira, or not
yet), a breakdown of the chosen day, and each task's entries. Fix a start or end time, move an entry
to another task, delete one, add time you forgot to track, and set task statuses (In Progress, On
Hold, Done). A preview lists every change before anything happens, and Apply keeps Jira's worklogs
in step.

**Calendar**: one day on a timeline, with each entry drawn as a block showing its task, epic and
time, coloured by epic. Use the arrows, **Today** or the date box to change day, and **+** and **−**
to zoom. The button under them fits just your working hours to the window, with no scrolling, and follows
the window's size; click it again to go back. Entries outside those hours are counted at the top or
bottom edge: click the count to see them. To add time you didn't track, drag across an empty space, or click its **+** to fill
the whole gap (between two entries, or from the last one to now), then pick the task; **Add** logs it in Jira. Drag a block's top or bottom edge to change when it started or ended, or its middle to move it:
Jira is updated when you let go, and **Undo** puts it back. Click a block to change its
task or times, or delete it, in a small popup. Tasks are listed by title: type any words of the title, or
the key, to search them. Click a time box to pick the hour and then the minute in steps of 5, use the up and
down arrow keys, or type an exact time (`9:32`, `0932` or `9:32 am`). When adding time, here or in a day's **Edit**, give
a start and a **Duration** (`1h 30m`, `1:30`, `1.5` hours or `90` minutes) and the end is worked out, or give the end and the duration is.
Click the box for common lengths, including a full day (7.6 hours). Set your **working hours** in Settings to have them stand out on the timeline.

**Tasks › Gone quiet**: grouped by epic, your In Progress tasks that are older than 14 days (or 7 or 30)
and have had no time logged in that time, longest-neglected first. All my tasks says how many there
are, with a **Tidy up** button. Tick tasks one by one, a whole epic, or all of them, then **Put on
hold**, **Done**, **Not mine** (unassigns them in Jira), or **Keep for 30 days** (hides them here
only, on this PC; nothing changes in Jira). Done and Not mine ask first. "Last tracked" comes from
your Jira worklogs (from Clockwork or logged in Jira directly) and Clockwork's own log. Epics, EP
issues, General tasks and tasks in any other status (To Do, On Hold…) are never listed. The old `/stale` address goes here.

**Tasks › My week**: plan the week's tasks, most important first. Add them from what wasn't finished
last week, from your In Progress and Up Next tasks, or by searching everyone's open tasks (or typing a
new one). You can also add a **whole EP**: your open tasks in it are then suggested on Today, including
ones assigned to you later in the week, without being picked one by one. Drag a task by its grip, or use the arrow keys on it, to change the order. The arrows beside
the date go back to past weeks and on to next week. Planning changes nothing about a task in Jira, and
the week's tasks are listed on Today and come first in **What are you working on?**

**Team › Week plan**: everyone's week side by side, with each task's status, for the Monday meeting.
It lists you and whoever has a plan for this week or the one before. Everyone changes only their own.

**Team › Time logged**: a week of everyone's Jira worklogs. Hours per person per day, time per EP (all of an EP's
delivery epics together, otherwise the epic or Jira project), and the tasks with the most time.
Everyone sees the same report. Leave is left
out, because everyone can see this page.

**Team › Reports**: where the time went over a week, month, quarter, year or any run of months up to two years,
with **Export CSV**. It opens on **Projects**. **Departments** ranks who the team supported, from the "Support:"
tasks in General, with the hours per month. **Projects** shows hours per month and a bar per EP; pick a person, a
project or both to narrow it, or click a project to see its tasks and who worked on it. **Activity** shows when each
EP was worked on: a row of squares per EP, darker for more time, with the most recently worked on first. A square is a
day for a week or month, a week for a quarter, and a month for a year with Toggl time in it (a week without). Hover a
square for its hours, click an EP to open it in Projects, or pick a person. Leave isn't shown or
counted. A week is split into days and shows Jira time only, because Toggl time is kept by month. Untick **Include
Toggl time** to leave it out of the reports and the export on your computer.

To include time from before Clockwork, open **Add time from Toggl** at the bottom of Reports and choose a CSV of
Toggl's Detailed report covering a whole year for the whole team. Clockwork keeps hours per person, project and month as a
property on GEN-1 in Jira, so everyone sees the same totals. Leave, descriptions and emails aren't kept, and days a
person already has time in Jira are skipped. Adding a year again replaces it, and **Remove** takes it out.

The **Auto / Light / Dark** switch in the top bar picks the theme (Auto follows Windows). The **?**
marks explain each part of a page.

**Reminders** are Windows notifications, each with its own switch in Settings:

- **No timer running** for 30 minutes (you choose) in your working hours. Once each time it happens.
- **Timer running** for more than 4 hours (you choose). Once per timer.
- **End of the day**, 15 minutes before your working hours end, if more than 1 hour of them isn't logged (you
  choose; it leaves room for lunch) or an entry hasn't reached Jira.
- **New version of Clockwork**, once per version.

The first and third need your working hours to be set. Click a reminder to open Clockwork at what it's about.
Clockwork's tray icon shows them, or press **Let Edge show them** in Settings to have Edge do it while a Clockwork
window is open, minimised or not. **Show a test reminder** checks that they get through.

**Settings** (top right): the version and **Check for updates**, **Quit Clockwork**, the time
format (24-hour, or 12-hour with am and pm), the away check, reminders, your working hours, and the Jira connection.

## Install and run

1. Download `clockwork.exe` from the [latest release](https://github.com/InlexEngineering/clockwork/releases/latest) and double-click it. That's the whole install: Clockwork copies itself to
   `%LOCALAPPDATA%\Programs\Clockwork` and adds a **Clockwork** shortcut to the Start menu and the
   desktop. No admin rights are needed. After that, open it from the shortcut, and delete the file you
   downloaded.
2. The first time, Clockwork asks for your Jira email and an API token. It links you to the page
   where you create the token.

If Windows shows "Windows protected your PC", click **More info**, then **Run anyway**. This is
because the exe isn't code-signed.

Clockwork opens in its own window (Microsoft Edge's app mode, or Chrome's if Edge isn't there), not a
browser tab, so it gets its own taskbar button with Clockwork's clock on it (Clockwork gives the
window its own taskbar identity, so it isn't grouped with the browser). Run `clockwork.exe -tab` to use a normal tab instead. The
page can also be installed as an app from the browser's menu.

The window can be made as small as 600 x 480. Drag it any smaller and it goes back to that size when you
stop dragging.

Closing the window leaves Clockwork running, with its clock icon in the notification area next to the
Windows clock. The icon has a green dot while a timer is running and a red **!** while none is, and hovering over it shows
the task and how long it has run. Click it for **quick entry**, or, while a timer is running, to bring the Clockwork window up (or open it
if it's closed). Double-click it to bring the window up either way. Right-click it to **Stop timer**, switch
to one of your last five tasks, or **Quit Clockwork**, which closes the window too (it's also in
**Settings**). Windows may tuck a new
icon under the **^** arrow at first: drag it onto the taskbar to keep it in view. Opening Clockwork again
while it's running just brings the same window back up. To update, use **Update now** when Clockwork offers
it, or download the new exe and double-click it: it closes the older copy, replaces the installed
one, and takes over. The shortcuts are refreshed too.

To uninstall, delete the `%LOCALAPPDATA%\Programs\Clockwork`
folder and the shortcuts. Your settings are in `%USERPROFILE%\.inlex\jira\clockwork.json`, and your
time log and the log file in `%USERPROFILE%\.inlex\clockwork`. Set `CLOCKWORK_NO_INSTALL=1` to run an
exe without installing it.

## How it works

- **Time** is kept in a small SQLite database, `%USERPROFILE%\.inlex\clockwork\clockwork.db`: the
  running timer and every entry, and which ones are in Jira. It holds your own time only.
- **More than one computer**: opening Today, Calendar, a day's Edit page or My week reads your worklogs
  back from Jira for the days shown, at most once a minute (**↻** on Tasks reads them again sooner), so
  time logged from another computer, or in Jira itself, shows on all of them. Changes and deletions made
  elsewhere come across too. Entries read from Jira are never logged again. A running timer isn't in Jira
  until it stops, so other computers don't show it: stop it before you switch.
- **Jira worklogs are the shared record.** A stopped entry is logged on its task as you, with the
  task's remaining estimate left alone and no notifications. Entries under a minute are dropped. If
  Jira can't be reached, the entry waits and is sent again every 5 minutes, or with **Send now** in
  the footer. Time is never logged on EP ideas.
- **Week plans** are kept in Jira too, as issue properties on `GEN-1` (`clockwork.week.<Monday>.<account>`),
  one per person per week. Whole EPs are a separate field in it (`eps`), which versions before it
  existed skip; changing a week in one of those versions drops that week's EPs. Jira doesn't show them on the issue. Saving one needs permission to edit
  issues in the `GEN` space.
- **Away detection**: Clockwork checks in every 30 seconds and saves the time. A gap of 10 minutes
  or more means the PC was asleep or Clockwork was closed. Walking away from a PC that stays awake is
  noticed by the page, with the browser's Idle Detection API (Edge and Chrome), which tells Clockwork
  `idle`, `locked` or `active`. The exe itself doesn't watch the keyboard or mouse, or start itself at
  sign-in: antivirus software can flag apps that do.
- **Reminders** are decided by the exe, every 30 seconds. Each open page keeps a stream open
  (`/reminders/stream`) and, if the browser may show notifications, shows them through its service worker
  (`sw.js`). If no page says it has shown one within 5 seconds, the tray icon shows it. Nothing goes through a
  push service.
- **Jira** is read and written with Jira Cloud REST v3, using your email and an API token. Issues
  in project `EP` (Jira Product Discovery) are never changed.
- **Credentials** live in `%USERPROFILE%\.inlex\jira\clockwork.json` and are never sent to the
  browser.
- The server listens on `127.0.0.1:7420` only, and refuses requests from other websites.
- Log file: `%USERPROFILE%\.inlex\clockwork\clockwork.log`. If Clockwork crashes, the reason is at the end
  of it, starting with `panic:` or `fatal error:`. A normal exit ends with `stopped`.

### Grouping

Tasks are grouped by the EP number at the start of their parent epic's title (`EP-82 Pump upgrade`,
`EP102-…`, `EP-68 - Docs`). Tasks under non-EP epics get a group per epic, and tasks with no epic go
in "Not under an epic".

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

Environment overrides for testing: `CLOCKWORK_HOME` (instead of `~/.inlex`).

## Plan

1. **Today screen**: tasks by EP, Start and Stop timers, new task and start. *(done)*
2. **Review screen**: preview, then one Apply. *(done)*
3. **Stale screen** with one-click On Hold, plus the installer and release automation. *(done)*
4. **Clockwork's own timer instead of Toggl**: worklogs in Jira, forgotten-timer prompt, Review
   edits entries, Team screen. *(done)*
5. **General time**: the General space (GEN) holds standing tasks for meetings, admin, support and
   leave. *(done)*
6. **Four tabs**: Today becomes a list of your time with the tasks you're likely to start beside
   it; the task board and Stale move to Tasks, with bulk tidy-up of quiet tasks. *(done)*
