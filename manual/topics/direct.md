# Direct edits

A change made by you in a code folder, without a pipeline run, when the user chose that over a task. You ask whether to make a task or just do the edits before doing any work, and never pick on your own.

## Flow

1. `ensign direct ask <folder> "<what the user asked for>"`: folder is an existing directory; the work is one line. Nothing in ensign approves it.
2. Tell the user the folder and the work, ask them to type `go`, and end the turn. The request counts as shown once that turn has ended.
3. The next prompt must be exactly `go`. Any other reply drops the request, except `status` and `help`, which leave it waiting. A `go` before the turn ended, or with a run or sequence also waiting for go, opens nothing and drops it.
4. The guard is now open for that folder for that turn only: the `go` covers whatever the user asked in that folder, file edits (Edit, Write, NotebookEdit) and shell commands alike, VCS commands included (`p4 unshelve`, `p4 resolve`, `p4 change`, `p4 reopen`, `git checkout`, `git stash`), also in an open task's workspace when no run holds it. While the guard is open every shell command is re-checked like an edit (ensign commands excepted): once a run holds the folder or a landing or update is under way, it is refused. Do only what the user asked; run no builds or tests unless they asked; commits, pushes, submits and shelves to a shared server still need their explicit approval every time. Only a literal `go` approves, for that request only. Subagents never get the folder.
5. When done run `ensign direct close`. The turn ending, or any next prompt, closes it anyway; the next piece of work needs its own `ask` and `go`.

An `ask` while one is pending or open replaces it. `ensign direct close` also drops a pending request.

## Refusals

- A folder a live run holds, whether it works there or only reads it, or a landing or an update is under way in it or in a folder around it: refused at `ask`, at `go`, and on every edit and every shell command except `ensign` ones (a run in another session can start while the guard is open: stop, tell the user and `ensign direct close`). A folder around a held one (it contains a folder a run holds, or a landing or update is under way inside it) is refused at `ask`, at `go` and for every shell command, since a command has no single target; a file edit there stays open except at the held paths.
- A folder a queued run of any session will start in, whether it works there or only reads it, approved or not yet: refused at `ask` and `go`.
- A run or sequence waiting for go in this session, or pending connector writes: finish or discard them first.
- The state file is not editable by file tools.

What you leave in a workspace is what the next run sees, e.g. files opened in another Perforce changelist stay there and the run's existing handling of them applies unchanged. In a git task, direct edits leave the workspace dirty and a later run is refused while they stay uncommitted: tell the user to commit, stash or discard them first (`ensign help runs`). A Perforce workspace is not refused for files left open.
