# Starship design

Starship is an agent-orchestration control plane for Claude Code. It holds the
configuration used to work on *other* repositories: roles, pipelines, and the rules that
govern them. It contains no product code and no knowledge of any particular project.

This document records the design as agreed. Open questions are collected at the end.

---

## 1. Goals

1. **The control plane is project-independent.** Nothing about any project, employer,
   codebase, or task may enter this repo. It lives on a personal GitHub and must be safe
   to make public.
2. **Improvements flow back from anywhere.** Process improvements discovered at home or
   at work can be committed to the control plane from either machine, without carrying
   project knowledge with them.
3. **Everything is extensible below the control plane.** A bridge, a project, or a
   single task can change bindings, reshape pipelines, and attach behaviour to events,
   without editing the control plane.
4. **The process is enforced, not remembered.** Stage order, budgets, gates and approvals
   are enforced by deterministic code through harness hooks. Agents supply judgement;
   they do not do bookkeeping.

---

## 2. Layers

```
control plane   ~/starship            personal GitHub; public-safe
   │            roles, pipelines, extensions, hook driver, resolver,
   │            operating manual, generic skills
   ▼
bridge          bridges/work/         hosted wherever that context requires
   │            bridges/home/         (a work bridge never touches personal GitHub)
   │            projects, tasks, project skills, integration scripts,
   │            local extensions, gitignored per-machine machine.yaml (workspaces, locations, env)
   ▼
project         <bridge>/projects/<project>/
   │            bindings, pipeline extensions, rules
   ▼
task            <bridge>/projects/<project>/tasks/<task>/task.md
                locations, VCS state, per-task extensions, journal
```

Each later layer may extend or override the one before it, except locked invariants (§5.6).

### 2.1 How a bridge consumes the control plane

- **Sessions open in the bridge, not in the control plane.** The bridge's repo is the
  session's repo, so tasks, scratch, settings and commits stay inside its boundary.
- **A bridge is always a git repo.** Workspaces may use any VCS; the bridge, which holds
  starship's own state, does not vary. Nothing from starship is ever written into a
  workspace, so no project repo needs to ignore anything.
- **Each bridge runs a pinned release of the control plane.** It keeps its own clone at
  `.starship/control-plane/`, checked out at a release tag recorded in `bridge.yaml`
  (§11.3). Runs are reproducible, bridges can sit on different releases, and nothing
  reaches a bridge until it is released and the bridge is updated with `ensign update`.
- **A writable checkout of starship exists only where starship is developed.** A bridge
  works on it as an ordinary project (§3.2); changes land as pull requests the user asks for, are released
  as a tag, and are picked up by each bridge when it updates. A machine that only uses
  starship doesn't need one.
- **A bridge's pinned copy of starship is never edited.** A PreToolUse hook refuses
  edits there, and to a development bridge's `control-plane: path`, and points at the
  project route instead. A development bridge's path should not also be the workspace of
  its starship project.
- **Edits stay inside each agent's folders.** A PreToolUse hook checks every Edit, Write and NotebookEdit against the folders the caller may edit and denies the rest, naming the folders. A starship role's folders come from the `may.edit` kinds in its definition, and its other capabilities (tools, background shell, dispatches, remote changes, connectors) from the rest of its `may:` block, each denied unless declared (§7, PreToolUse (role capabilities)); the session and Claude Code's built-in agents are not held to one. The session may edit the bridge, the system temp folder, `~/.claude` and the folders in `bridge.yaml`'s `session-edit` list. A live coder or style reviewer may edit the run's code folders, its scratch folder, its evidence folder (`reports/evidence/`) and temp, a live documentation stage its `@docs` paths, scratch folder, evidence folder and temp. Any other agent, the lead included, may edit temp and, if it belongs to a run, that run's scratch and evidence folders; the rest of `reports/` is the driver's. Shell writes are not detected for any agent but the session while a direct edit is open (§7.3); the refusal says only the Edit, Write and NotebookEdit tools are checked, and the role texts say the limit covers shell writes too. For work outside a task the session asks the user whether to make a task or just do the edits, and never picks itself; a direct edit (§7.3) lets the session alone, once the user approves it with `go`, do whatever the user asked in one folder for one piece of work, shell commands included. Separately, a read-only agent's Bash is refused when it changes a remote (§7).

---

## 3. Keeping the control plane clean

### 3.1 Where leaks come from

Moving projects out of the repo is necessary but not sufficient. The ways project
knowledge reaches a control plane:

- concrete examples written into shared docs (paths, build commands, type names)
- lessons-learned anecdotes that describe a real system recognisably, even unnamed
- promoting platform facts discovered on a project into shared skills
- integration scripts and settings carrying project configuration
- the session agent editing the control plane while it has project context loaded

The last three are channels, not mistakes, and need structural answers.

### 3.2 The improvement path

Starship is improved the way any code is: as a task in a bridge project whose workspace
is a starship checkout.

```
bridge session
  │  "improve starship": a task in the starship project
  │  plan, go
  ▼
run (the coding pipeline; starship's project uses the github-pr extension)
  │  run.start      the checkout moves to the task's branch, task/<name>
  │  code           up to 5 coders in parallel, each on its own assignment
  │  gather         one coder compiles and fixes after a swarm (skipped after a single coder)
  │  review ⇄ code  reviewers include the `public` focus: nothing from a private context
  │  style-apply    style-only review findings are applied in place (skipped unless review ended `style-findings`)
  │  (commit)       the run's changes are committed on the task branch
  │  test           plain: push the branch and wait for CI on that commit
  │  run passed     the tested commit waits on the task branch
  ▼
the user asks for the pull request (or a push straight to master)
  ▼
pull request on GitHub
  │  the user reads the diff and merges
  ▼
release (a tag), then each bridge updates
```

- **Starship ships its project settings** in `.starship/project.yaml`, which
  `ensign project new` copies in when the project is created (§4.1). Any repository can
  do the same. Starship's settings use the `github-pr` extension, make `@build` not
  applicable, since no Go toolchain is installed locally, and make `@test` its CI.
- **`github-pr`** is a general extension for any repository on GitHub with CI, built
  into ensign so it runs the same on every platform; it needs git 2.30 or newer (for `push --force-if-includes`; a run start refuses an older git, also under `--stale-branch`, and passes a version it can't read) and a signed-in `gh`.
  Each step is its own: `@branch` at `run.start` moves the workspace to `task/<name>`,
  created from the default branch the first time, and a run won't start over
  uncommitted work on another branch (more generally, a run is refused at start while a code folder it works in has uncommitted changes, since the run's commit would sweep them in: the refusal names up to 5 paths and tells the session to ask the user to commit, stash or discard them. The check is made when `ensign run` creates the run, when `go` approves it and when a sequence starts it. It looks at git changes only and is skipped for a task with `vcs: { kind: p4 }`, even when its Perforce workspace sits inside a git repository with uncommitted changes (`dirtyFolder`); a run without a task, a task of another kind, or a task whose `vcs:` can't be read gets the git check. A retry is exempt, because its changes are the previous attempt's carried work, which rides along on the task branch and which `git add -A` puts in the run's commit. A sequence run step whose folder is dirty waits, with `waiting: …` in its listing, as it does for a busy folder, and starts once the folder is clean); an existing task branch that is behind the default
  branch is fast-forwarded to it if it has no commits of its own (uncommitted work that
  doesn't overlap the incoming commits is kept, and overlap refuses the run), and is
  refused if it has, unless the run starts with `--stale-branch`, which takes the branch as
  it is. A task branch on origin holding commits the workspace lacks refuses the run, with or without a local task branch, and nothing moves; a remote tip counts as held if the local branch contains it, if it is already in the default branch (when the task branch is new or about to be fast-forwarded), or if it is only in the local branch's reflog and a dry run of the push would pass (a branch rebased and not yet pushed; the dry run skips the `pre-push` hook, which runs on the real push), and when origin has no such branch a leftover tracking ref for it is removed. `--stale-branch` skips this check, with no contact with origin for it; the pushes below still refuse to overwrite. A rewritten branch (rebase or amend) whose reflog no longer holds origin's tip is refused, at start and at push, because the workspace can't show it ever held that tip; both refusals name the remedy `git push --force-with-lease=<branch>:<sha> origin <branch>`, to be used once you've checked nothing on origin is needed. Before the test stage, the run's changes are
  committed on the task branch; the tests are the project's own `@test`; and when the run
  passes, the tested commit is recorded and noted in the finish message. Nothing is pushed
  or opened by the run. Under a sequence, a passing run that the sequence's pending publish step for the task would publish (any run of its step, in any group, with no later run step of the task before the publish) closes with a note that the publish step takes the work from there, instead of the usual note that nothing has been opened; the note is written before the publish, so it covers either result, and the sequence's report to the session gives the outcome. Every other run keeps the usual note. A project whose tests
  are its CI binds `@test` to the plain built-in `ensign github-pr ci`, which pushes the
  branch and polls the commit's check runs until all have finished: a failing check is
  a `fail`, with the end of each failing Actions log, and goes back to the coder; no
  checks appearing, or a push that fails, is an `error`. The push, like the one in `pull-request`, refuses to overwrite commits that reached origin's task branch and were never in the local branch, including commits that arrive during the run. The push is plain, with no lease, when origin has no such branch or its tip is an ancestor of the local branch, since nothing is forced and git rejects a non-fast-forward; so a workspace with reflogs off or expired can still push a fast-forward, and a tracking ref left by a branch deleted on origin doesn't fail the push under `--stale-branch`. Any other push, or one where origin's tip can't be read, uses `--force-with-lease --force-if-includes`. Its CI must run on pushes to
  `task/**`. What end-of-run steps report is noted in the run's finish message and its
  progress-log line.
- **Updating a stale branch is the user's step too.** `ensign github-pr update <project>/<task>` rebases the task branch onto origin's default branch, or aborts and leaves the branch unchanged on a conflict; an updated branch has to pass again before it lands. It switches the code folder's branch, so it is refused while an approved run holds the folder or a landing or another update is under way there.
- **Landing is the user's step, after the run.** Asked for a pull request,
  `ensign github-pr pull-request <project>/<task>` pushes the task branch and opens it,
  or finds the one already open. Asked to skip it, `ensign github-pr merge
  <project>/<task>` moves the default branch to the tested commit, if that is a
  fast-forward, and removes the task branch, on origin only if the workspace holds the remote branch's tip (the delete is pinned to that tip); otherwise the branch stays on origin, the landing still succeeds, and the output names the branch in a note that says origin has commits the workspace lacks or the workspace's reflog for the branch is disabled or expired, so git can't show the tip was pushed from here; moving the workspace onto the default branch afterwards never autostashes, whatever `merge.autoStash` says, so a merge that would overwrite uncommitted work is refused, the work stays as it is, and the landing still stands; if the default branch moved meanwhile it
  refuses and nothing is pushed. Either one refuses unless the task branch still holds
  the commit that passed (or only later commits that touch `@docs` paths, which keep it tested and are what lands), with nothing uncommitted on it, and a new run of the
  task has to pass again first. The marker is recorded when a run succeeds with its test stage passed, or, with no `test` stage in its pipeline, when the run went through the whole pipeline (no `--start`, or a `--start` naming the stage a plain run enters first); on such a pipeline any other `--start` besides `docs` clears the marker and records none even when it succeeds, so the task is not publishable until a full `ensign run <task>`, even after an earlier passing run; a `--start docs` run never writes or clears it, on any pipeline (on a pipeline with no `test` stage an existing marker is kept, even if commits beyond `@docs` paths came after it, and with none the branch stays unrecorded: the run's note advises `ensign run <task>` and publishing refuses until a run records the branch), so on a pipeline with a test stage a tested task stays tested while a task with no marker still needs `--start test`. A successful merge removes it too. Any other started run also removes the marker at once, before `@sync` and run.start, so a run that dies early leaves none; and both refuse when a run of the task in that location ended without success after the last run that finished `success` (whatever its start stage, so a successful `--start docs` run counts; ask-user ends count as not successful), or the marker is missing. A run cancelled, dropped, discarded, skipped, withdrawn or replaced before it started is ignored. Finish times are compared at full precision when both runs have one and they differ; otherwise the failed run's last history time is compared with the pass's finish to the second, then run id decides, which covers a marker that survives a run that failed before starting.
- **What keeps project knowledge out is structural.** The bridge holds everything about
  its projects and starship never reads a bridge, so nothing crosses on its own. What
  remains is an agent with project context writing a detail into a role or doc. The
  `public` review focus looks for that in every starship run, and the pull request puts
  every diff in front of the user before it lands.
- **Examples in the control plane use a fictional project** (`supernova`). Lessons are
  written as the mechanism alone, or retold in the fictional project.
- **A task can skip the pull request** when the user asks. Nobody reads the diff before
  it is public, so the `public` review is the only check; it is for changes the user has
  chosen to land directly.
- **Use a checkout of its own** for the starship project: runs switch its branch, and
  refuse to start if it has uncommitted changes on another branch.

---

## 4. Customization points

Three kinds, kept separate:

| Kind | Answers | Example |
|---|---|---|
| **binding** | what does X mean here? | `@build` → `go build ./...` |
| **pipeline** | what runs, in what order? | code → gather → review (findings: back to code) → style-apply → test → docs |
| **event** | what else happens when Y occurs? | after `test`, post a summary |

Every layer may supply all three.

### 4.1 Bindings

A binding is a command, prose guidance, or an explicit `not-applicable` with a reason.
Carried over from the reference design:

- **Missing is a stop.** A pipeline referencing an undefined binding does not run.
  Silence means nobody decided; `not-applicable` means somebody did.
- **A binding that contradicts the workspace is also a stop** — a path that isn't there,
  a target that doesn't exist. Never substitute an equivalent.
- **Agents are given a binding as the exact command** (`cd <workspace> && ./build.sh`), and every prompt names the run's scratch folder for logs and its evidence folder, which outlives the run. Agent instructions avoid shell variables such as `echo $?`, which Claude Code's permission checks refuse unless allowed.
- Platform variants are declared per platform; a binding with variants but none for the
  detected platform is a stop.
- **A repository can ship its project settings** in `.starship/project.yaml`: bindings,
  pipeline ops, events, extensions, in the project.yaml format but without a workspace.
  `ensign project new` copies it into the bridge's project.yaml when the project is
  created; from then on the bridge's copy is the one used, and the user can change it. Its top-level `rules:` are not copied: they go into `projects/<p>/RULES.md` as one bullet per rule (an existing `RULES.md` is left as it is and the rules are printed), and when the file is written those rules, only, are recorded in `shipped-reviewed.yaml`. The drift report compares the shipped top-level rules with that record (not with project.yaml), listing rules added, removed or not yet reviewed and pointing at `RULES.md`; location rules are still compared with the bridge's location rules.
  A shipped `docs` binding that a run would refuse (a command or guidance, or a bad path) is reported in the drift report as `binding docs: a run would refuse this: <problem>`, which the reviewed record doesn't silence, and `ensign project reviewed` refuses it, writing nothing. Only the shipped file is checked; runs read the bridge's copy.
- **A project can keep its code in several repos.** `project.yaml` declares `locations:` (name → `depends-on: [...]`, `bindings: {...}`) and a `cross-location:` section of bindings. Location names are lower-case letters, digits and dashes like a project name, but may hold `--`, which a project name may not; dependencies must name declared locations, with no self-dependency and no cycle. A task names the locations it uses (`locations: [client, models]` in its frontmatter) and each run edits exactly one, chosen with `ensign run --location`, or the task's only location. The run's workspace is that location's folder on this machine, and its bindings layer bridge → project → location → task. A run tests its affected sides: the edited location and every location that depends on it, directly or transitively; `ensign run --sides <a,b>` narrows them to a subset that includes the edited location. The test stage builds and tests each side with that side's own bindings in its own folder, then runs the cross-location `test` once from the edited location's folder when there are several sides. Other sides build from their checkout as it stands. A change that needs another location's unlanded branch names it with `ensign run --dependency <location>=<branch>` (repeatable; the location must be a transitive dependency of the edited one and have the branch in its local checkout). Per-location `@apply-dependency` wires it into a side: ensign runs the command in the side's folder with `STARSHIP_DEPENDENCY`, `STARSHIP_DEPENDENCY_BRANCH`, `STARSHIP_DEPENDENCY_PATH` and `STARSHIP_APPLIED_FILES` (a file the binding fills with the paths it touched), records each path with its restore target (HEAD, the blob it held if it was already modified, or absent) and its content right after the apply in the workspace's git dir (`starship-dependency-applied`), and restores them after the side's build and test; a file edited since the apply is left and named, an ignored file present before the apply is left in place with a notice (whatever its name, including one starting with `:`), and `ensign dependency restore --side <location> --done <file>` settles it. `not-applicable` on it tests the side as it is; `ensign run` refuses when a side needs wiring and has no binding. The cross-location test runs with the edited location's wiring applied. A run that tests dependents applies the edited location's own branch on each dependent. Agent stages use `ensign dependency apply|restore`. The commit steps of github-pr and git-catalog refuse while recorded wiring differs from its restore target. Ensign never pushes the dependency branch. A project that declares no locations works as before.
- **`plain: true`** says a command needs no judgement to run: it passes or it fails by
  its exit code. On `@test` it means ensign runs the test stage itself, with no tester agent. At that stage `next` gives the lead an `ensign run-stage` command to run as a background shell command, and the lead ends its turn to wait. The command runs `@build` (if bound) and `@test`, records the result as that stage's report and transition, keeps the full output in the run's `reports/`, and prints the outcome, the end of any failing output, and the next step. The hook refuses a spawn of the tester (a tester stage with `parallel:` is the exception: its testers are spawned as usual), and `next` runs nothing. No agent reads the log. Exit 125 (a script saying
  it could not run), 126 or 127, a timeout, or a command that can't start is `error`; any other non-zero exit is `fail`.
  A suite that needs a judgement about whether it really ran keeps the tester, as does one whose services must be started by hand: a `@services-up` or `@services-down` with guidance but no command makes the stage not plain. Each command (`@build`, then `@test`) is limited to 60 minutes unless its binding sets `timeout:` (a duration such as `90m`, also allowed inside a platform key); a command over its limit is `error`. While `run-stage` runs a plain stage it holds a lock file in the run folder; a plain stage still running with that lock free means its `run-stage` died. `next` says so, and `ensign run-stage` (or the lead's SubagentStop) records the stage as `error`. It is never restarted.

  **Notices.** A command run by a plain test stage (`@services-up`, `@build`, `@test`, `@services-down`) gets the environment variable `STARSHIP_NOTICES`, naming a file it can append lines to; each line is a short notice for the user, such as a `supernova` `@services-up` that checks a prebuilt dependency exists and says a newer version is available. A notice never changes the stage's outcome, whether it passed, failed or errored. Commands that are `ensign ...` built-ins run in-process and don't get the variable; event handlers and tester-agent stages don't get it either. The value set by ensign wins over the same name in machine.yaml `env` and over an inherited `STARSHIP_NOTICES`. There is one file per side per dispatch, `reports/<dispatch>.notices-<i>` in the run folder, plus one for the cross-location test. Ensign doesn't create the file beforehand, so a command appends with `>>` and the file need not exist; the value is a native path, so a command should quote it. After `@services-down` ensign reads the files, so its notices are included. A missing or empty file adds nothing; a file that can't be read (not merely missing) becomes one line saying so. Every line is carried as written, with no cap on count or length; only the final line terminator and a trailing `\r` per line are removed, and blank lines are kept. In a run with several sides each notice is labelled `side <location>: `, or `cross-location: ` for the cross-location test; a single-side run has no label. The notices go into `reports/<dispatch>.md` in their own section, after the step list and before the output tail. When a plain stage's `run-stage` died, the notices already written are read when the death is recorded, go into the report, and are printed by the recording `ensign run-stage`; when the lead's SubagentStop records it, the stop is blocked once with the notices and the next instruction. `ensign next`'s finished line for a plain stage says when its report has notices. The lead carries every notice, as written, into its report; they aren't findings and need no ruling. When the lead's stop fails a run, or `ensign run stop` stops it, with a plain dispatch whose `run-stage` died and which is unrecorded, no report is written for that dispatch, but its notices, including lines written by the `@services-down` commands run for it, are collected whether or not a down step ran. `ensign run stop` prints them in its output for the session. The lead is shown them before it ends by two routes, so it carries them into its report: the stop that records the dead stage is blocked once with them and the next instruction, which spends no stop and so also holds on what would have been the last stop, and the last handback is denied with them; with no notices the handback goes through as before. The lead's last stop is not blocked with notices: when the stop budget runs out with nothing running, the run fails with `lead-stopped` and the stop ends. A block that is free because a stage finished after the lead's last `ensign` call (§7) is not charged to that budget. A plain stage `ensign run stop` marked done has no outcome, and `ensign next` prints no finished line for it unless it has a report. If its `run-stage` was gone at the stop there is no report and `run stop` printed its notices; if `run-stage` was still running it writes `reports/<dispatch>.md` when it ends, and `ensign next` then prints a line saying the stage was stopped with the run and the run did not use its result, naming the report and saying when it has notices. A plain stage that finished with an outcome keeps its finished line on a stopped run too.

  Services bindings (`@services-up`, `@services-down`) are per side, run in that side's workspace, and have no cross-location form. In a plain stage ensign runs each side's `@services-up` in side order before any `@build`, then the commands, then each side's `@services-down` in reverse side order after the dependency wiring is restored, whatever the outcome (pass, fail, error, timeout, a failing up). A failing `@services-up`, for any exit code, makes the stage `error` (the tests did not run), and the downs of the sides reached still run. A failing `@services-down` makes the stage `error` even when the tests passed or failed; the summary keeps the earlier result. A SIGINT, SIGTERM or SIGHUP (Ctrl-C, Ctrl-Break or termination on Windows) received while services are up waits for the downs, then ensign records `error` and exits as the signal would. When a plain stage's `run-stage` has died, recording it as `error` (by `ensign run-stage` or the lead's SubagentStop) also runs every side's `@services-down`, so nothing is left for the next run; the same happens for a plain dispatch still running when the lead's stop fails the run or `ensign run stop` stops it. A live `run-stage` is never taken over. There are no readiness or reset bindings: when `@services-up` must reset data before the start, or the start returns before the services are ready, the project writes that, in the order it needs, into the command. A tester stage is told both bindings and runs them itself, except for the pre-build below.

  **Pre-build.** A long build never sits in an agent's turn. A test stage gets a pre-build, which ensign runs before the tester starts, when four things hold: its role is tester, it is not plain, every side's `@build` is a command or not applicable with at least one a command, and no side's services are guidance (`prebuildStage`). A parallel tester stage gets one only when no side has runnable services, because its testers can't share one `@services-down`. That exclusion is intended: a parallel stage whose project has a runnable `@services-up` or `@services-down` keeps the flow without a pre-build, so `next` dispatches the testers directly, with no `run-stage` command, and each tester runs `@build` and the services itself, with no "Already done by ensign" section in its prompt. Anything else (a guidance or unbound `@build`, or manual services) is unchanged: the tester does everything. Until the build has passed for this visit of the stage, `ensign next` gives the `ensign run-stage` command, the lead runs it as a background shell command and ends its turn to wait, `next` says to wait while it runs, and the dispatch guard refuses a tester spawn. `run-stage` then runs each side's `@services-up` if it is runnable, then each side's `@build` with the dependency wiring applied and restored. It runs no `@test` and no cross-location test. The timeout, notices, the `reports/<dispatch>.log` log, the `.md` report and signal handling are the same as for a plain stage. A failing build ends the stage as `fail` with no tester (the goto code spends the test budget). A command that can't start, exits 125, 126 or 127, or times out, or a failing `@services-up`, ends it as `error`. `@services-down` runs on these paths, and a non-pass pre-build of a parallel stage resolves the stage directly. On a pass the dispatch ends with outcome `built`, the result and log are recorded in the scope (`ScopeState.Built`), and runnable services are left up for the tester. The result belongs to one visit of the stage: entering the stage clears it, so after a test `fail`, code and test, the build runs again; `@reconcile` and `stage.before` run once per visit, in the pre-build. The tester's prompt then has an "Already done by ensign" section saying the build passed, giving its log path and telling it not to run `@build`; when ensign started services it says they are up, not to run `@services-up`, and to run `@services-down` on every path, and the sides section lists no build or services-up line. Once the tester's stage completes the downs are the tester's. If the run ends before that, ensign runs `@services-down` itself (`stopBuiltServices`): on `ensign run stop`, the lead being stopped, a handler failing, ask-user, `ensign run retire`, and a stop that lands while a passing pre-build is still running. A `run-stage` that dies during the pre-build is recovered as `error`, like a dead plain stage.

Conventional names, reused before new ones are invented:

| Binding | Purpose |
|---|---|
| `@sync` | bring the workspace up to date with its remote (git: pull/rebase the task branch; Perforce: sync or unshelve) |
| `@checkout` | open one file for edit in the task's changelist before a run agent edits it (Perforce: `p4 edit -c`); receives `STARSHIP_FILE` |
| `@add` | open a new file the agent wrote for add in the task's changelist (Perforce: `p4 add -c`); receives `STARSHIP_FILE` |
| `@delete` | open a tracked file missing on disk for delete in the task's changelist, for `ensign p4 open` (Perforce: `p4 delete -c`); receives `STARSHIP_FILE` |
| `@reconcile` | opt-in: open the files shell commands changed in the task's changelist before a test stage; each line it prints is a file it opened. Without it nothing is reconciled |
| `@record` | record a Perforce task's changelist at the end of a successful run in place of `p4 submit` or `p4 shelve`; receives `STARSHIP_RECORD`, `STARSHIP_CHANGELIST` and `STARSHIP_CLIENT` |
| `@state` | a Perforce workspace's state, shown by `task open` and recorded at run start in place of ensign's own `p4` inspection; output shown as is |
| `@compile` | fast compile-only check; falls back to `@build` |
| `@build` | build |
| `@test` | run the test suite |
| `@services-up` | start the services the test stage needs, returning only once they are ready; runs in the side's workspace before `@build` and `@test`, in the test stage only |
| `@services-down` | stop them; runs after the test stage whatever its outcome |
| `@lint` | linters and formatters |
| `@diff` | the current change set |
| `@style` | style rules beyond the linter, written by people |
| `@done` | this project's definition of finished |
| `@docs` | the workspace-relative files or folders the documentation stage may change; paths or not-applicable only, and with none declared the stage is skipped |
| `@apply-dependency` | per location: wire an unlanded branch of a dependency into a side before it is built and tested (see `--dependency` above); receives `STARSHIP_DEPENDENCY`, `STARSHIP_DEPENDENCY_BRANCH`, `STARSHIP_DEPENDENCY_PATH` and `STARSHIP_APPLIED_FILES` |
| `@release` | release the project; receives the version in `VERSION` and runs in the project's workspace, with no time limit |

**Perforce state.** A task is a Perforce task when its resolved VCS kind is `p4`: the task's own non-empty `vcs.kind`, else the kind the project declares once in `project.yaml` as `vcs: { kind: p4 }`, else none, which is git (`withProjectKind`, `taskVcsOf`, `cmd/ensign/p4edit.go`). The project's `vcs:` block accepts only `kind`; `client`, `branch` and `changelist` are refused there. Every reader of the kind sees the resolved one, including the `record:` default. So a task in such a project, a newly created one included, needs no `vcs:` block of its own, and a project that declares no kind behaves as before. Its workspace is inspected by `task open` and at run start (`p4State`, `cmd/ensign/p4state.go`). The client is the task's `vcs.client` when it names one, with no lookup. Otherwise it is found from the workspace itself (`p4WithClient`): ensign runs `p4 -ztag -d <workspace> info`, so `P4CONFIG`, `P4CLIENT` or `p4 set` decide it, and accepts the reported client only if it is named, the server knows it (`clients -e`) and its root contains the workspace (`p4RootHolds`). The looked-up client is never written to the task file and machine.yaml has no client setting, so each checkout gets its own client. The frontmatter key `vcs.changelist` is optional: a pending changelist number that the inspection reads and a run start records (see below). Unless the project binds `@state` (and it is not `not-applicable`), ensign runs `p4 -c <client>` with `login -s`, `-ztag clients -e <client>`, `-ztag changes -s pending -c <client>` and `-ztag opened -C <client>`, in the workspace, with the project's machine environment (`Set` vars and `Path`); `p4` is looked up on that `PATH`, not the process's. The line names the client; the task's changelist with its opened-file count, or says it is not among the client's pending changelists; and the client's other pending changelists (`default` included when it has opened files) with their opened-file counts, or says there are none. Files opened in other changelists are normal in Perforce and never refuse a run, and the git dirty-tree refusal does not apply to a Perforce workspace. A `@state` binding replaces the inspection and its output is shown as is; it is resolved from the bridge, project, location and task layers (`loadTaskLayers`), the same at `task open` and run start, and a failing one is the problem `@state failed: <error>: <last lines>`. A problem is a single line: `p4: not found on PATH`, a workspace that names no client, a client unknown to the server or whose root does not hold the workspace (each naming what to fix), a failing `p4 info` (p4's own error), `p4: not logged in, run p4 login (<error>)`, `p4: client <c> is unknown to the server`, or any other failed `p4` command named with its first error line. After a problem `task open` still succeeds with the problem as its `vcs` line. At run start, on the lead's first spawn after `@sync` and before the `run.start` handlers, `runP4State` inspects a Perforce task the same way and records the line as `vcs_state` in the run state; on a problem the run fails with `the Perforce workspace is not ready: <line>` and does not start. A run without a task, or with a task of another kind, is not inspected. Every Perforce step has a `p4` default that a project can replace with its own binding command.

**Perforce changelist.** A Perforce task's run keeps all its work in the task's own changelist, so agents need not handle Perforce themselves: the PreToolUse Bash guard for Perforce tasks refuses the `p4` commands that change the depot or server for a run agent whose role doesn't allow them (§7). After the inspection, `runP4State` calls `p4TaskChangelist`: when `vcs.changelist` is empty or not among the client's pending changelists, ensign creates a pending changelist with `p4 change -i`, described with the task's id, and records it in task.md as `vcs: changelist: <n>` (`setTaskChangelist`, which edits only that key, in a block or a one-line mapping, and adds a `vcs:` block holding only `changelist:` when the task has none); a still-pending recorded changelist is reused. A replacement is reported in the run-start state with the old number.

Before a run agent's Edit, Write or NotebookEdit inside the workspace (not its scratch or evidence folder) and after the edit guard allows it, `p4BeforeEdit` checks the file with `p4 fstat`. A file open in the task's changelist needs nothing. A file open in another changelist, `default` included, refuses the edit naming that changelist, and starship never moves a file between changelists. A tracked file that is not open is opened with `p4 edit -c <changelist>`, or with `@checkout`. After the write, a PostToolUse hook for Edit, Write and NotebookEdit (`p4AfterEdit`, which takes no run lock; a non-Perforce task returns at once) adds a file that is not in the depot with `p4 add -c <changelist>`, or with `@add`. The PostToolUse matcher is `Agent|Task|Bash|Edit|Write|NotebookEdit`, and `upgradeHookSettings` upgrades existing bridges to it.

Before a stage whose role is tester starts (the first dispatch of an agent stage, or a plain `ensign run-stage`), `p4ReconcileBefore` runs the project's `@reconcile` binding, when it has one. Whether or not there is a binding, it then runs `p4 opened -C <client>` (`p4MoveDefaultFiles`) as a changelist safety net: each file in the default changelist is reopened into the task's changelist with `p4 reopen -c <n>`, the depot path passed as p4 reports it, and a file in another numbered changelist is left alone. Otherwise no file reaches the task's changelist unless something opened it (the edit hooks, `ensign p4 open`, or a `p4` command the agent ran). The binding's stdout lines are the files it opened; they and the two lists (moved from the default changelist, left in another changelist) are appended to `<run>/reports/reconcile.md` and summarised in the dispatch's reconciled field (`Dispatch.Reconciled`), shown by `ensign next` and the plain stage report; a failure refuses that stage start.

`ensign p4 open <path>...` (`cmdP4`, `cmd/ensign/p4open.go`) is for a run agent after a shell command changed, added or deleted tracked files. It finds the run like `ensign dependency apply` (`--bridge`, `--run`, else the session), and when the current folder is not in a bridge, as agents in a workspace outside it are not, the bridge holding the running binary in `<bridge>/.starship/bin` (`executableBridge`), refuses outside a Perforce task's run or with no changelist recorded, and takes no run lock after opening the run. Each path (relative ones against the current folder) must be in the workspace and not in the run's scratch or evidence folder (`p4Tracked`, the check `p4EditTarget` uses), then `p4 fstat` decides: open in the task's changelist, left alone; open in another changelist, refused naming it and never moved; in the depot and on disk, `p4 edit -c <changelist>` (or `@checkout`); in the depot and missing on disk, `p4 delete -c <changelist>` (or `@delete`); not in the depot and on disk, `p4 add -c <changelist>` (or `@add`); neither, refused as no such file. One line is printed per path, all paths are processed, and the exit is non-zero when any was refused or failed.

`@checkout`, `@add`, `@delete` and `@reconcile` run in the workspace with the usual handler environment plus `STARSHIP_CHANGELIST` and `STARSHIP_CLIENT`, and for `@checkout`, `@add` and `@delete` `STARSHIP_FILE`, the file's absolute path; a not-applicable binding does nothing (`p4Bound`).

**Recording the run's work (`record:`).** How a run records its tested work is a setting, `record: commit | shelve | none`, read from `project.yaml` and from task frontmatter; the task's value wins. It is a project and task setting only: `bridge.yaml` refuses it (naming the file and pointing at `project.yaml`) and an extension's `extension.yaml` does not accept the key. Any other value is an error naming the file (`resolveRecord`, `cmd/ensign/config.go`). Unset, it is `commit` for git and `shelve` for Perforce; a task whose resolved `vcs.kind` (its own, else the project's) is anything but `p4` is treated as git. `record: shelve` on a git task is refused when the setting is read, naming the file and saying git has no shelve. The resolved value is frozen in the run snapshot (`Snapshot.Record`), so editing the setting mid-run changes nothing for that run.

For git, `commit` is the commit the github-pr and git-catalog steps already make. With `none` the work is left uncommitted in the workspace: github-pr's `commit` and `commit-docs` steps and git-catalog's `commit-pass` and `squash` make no commits, `ready` writes no tested marker and notes that the user lands the work by hand, and `ensign github-pr ci` as the test stage refuses, naming `record: none`, since CI would test only what is already on the task branch.

For Perforce nothing is recorded before tests. At the end of a successful run (`finishRun`, after the `run.finish:success` handlers, so after the docs stage), `p4Record` records the task's changelist under the condition the tested marker is written on: the test passed and the run went through the whole pipeline (otherwise it notes that the changelist was not recorded). `commit` runs `p4 submit -c <changelist>` and `shelve` runs `p4 shelve -f -c <changelist>`; a project `@record` binding replaces either, run with `STARSHIP_RECORD` (the mode), `STARSHIP_CHANGELIST` and `STARSHIP_CLIENT`. `none` does nothing and leaves the changelist open. A changelist with no open files records nothing, with a note. A failure to record fails the run. Because a Perforce task's work is recorded this way, the git-catalog and github-pr steps (`record-base`, `commit-pass`, `squash`, `commit`, `commit-docs`, `ready`, `branch`, `ci`) do nothing for it (`internalHandler`), so a Perforce run starts: `record-base` neither requires a git repository nor refuses uncommitted changes. Only the handlers are skipped, not git-catalog's `report-fields: [files]` on the code stage, so a Perforce coder's report still needs a `files:` line.

Publishing a task whose record is `none` is refused on every publish path (`runPublish` and `tested()`), with a message that nothing was recorded and the user lands the work by hand. Starship ships no code-review-system specifics: landing stays the project's own publish command.

Reviewers see the run's change whatever the VCS (`reviewChangeLine`, added to the stage prompt). For git the prompt carries a `git diff <base>` line (marked as uncommitted under `record: none`) plus the untracked paths, which that diff does not show. For Perforce the dispatch writes `reports/change-<dispatch>.diff` and names it: the files open in the task's changelist (edits as a unified diff, adds as a whole-file addition, deletes listed), or, when none are open, the changelist's shelf (`p4 describe -S -du`) (`writeP4Change`); a change no one opened is not previewed.

### 4.2 Events

The initial set:

```
task.close   run.start
stage.before:<id>   stage.after:<id>
run.finish:success   run.finish:error   run.finish:ask-user
```

Handler kinds:

| Kind | Effect | On handler failure |
|---|---|---|
| `require` | runs a command; on a `before` event it can block | the run ends as `error` (or the action is refused) |
| `observe` | runs a command for its side effect | logged; the run continues |
| `augment` | adds text to the next dispatched prompt | — |

**All events are fired by deterministic code** (§7), never by an agent. An event an
agent forgets to fire is a silent skip, whatever the handler kind. An event on a stage a pipeline doesn't have is inactive for it, so an extension or layer can serve several pipelines.

`task.close` is fired by `ensign task close <p>/<t>`, outside any run, for tasks with and without code. `require` handlers run first, in order; one that fails ends the close with nothing written, so it can be retried. A handler that doesn't set exactly one of `require`, `observe` and `augment` ends the close the same way, before any handler runs. Then, holding the task's publish lock, the task is marked closed (`status: closed` in its frontmatter, which makes a second close a no-op) and its `.publish` record and every `.tested` of the task, at all locations, are removed; a close is refused, leaving the task open, while a publish of the task holds the lock, and a failed removal only warns (`ensign gc` and the session-start cleanup retry it, see the run cleanup below). The records stay, with a warning, when another task of the same encoded name isn't closed, its status can't be read, or the task listing fails (`peerKeepsRecords`); gc removes them once all are closed, and a closed peer doesn't stop removal. A failed listing of the `.tested` records prints `warning: task.close could not list ...` and the `.publish` record is still removed. Then `observe` handlers run; a failing one only warns, as does a failure to journal the close. Handlers run in the bridge root with `STARSHIP_BRIDGE`, `STARSHIP_PROJECT` and `STARSHIP_TASK`, and without `STARSHIP_RUN`, `STARSHIP_RUN_DIR` or `STARSHIP_WORKSPACE`. `@binding` commands, `ensign …` handlers and generated `@name` augments need a run and are refused. The output of handlers and the text of `augment` files are printed after `Closed <p>/<t>.` for the session to act on in the same turn: this is how an extension asks the session (and through it the user) a question.

### 4.3 Extensions

Related bindings, handlers, augments, pipeline ops, whole pipelines and roles ship
together as an extension:

```
extensions/<name>/
  extension.yaml
  <scripts>
  briefs/
  pipelines/       new pipelines the extension adds
  roles/           role definitions the extension adds
```

An extension's pipeline ops apply right after the layer that enables it, before that layer's
own ops, so a project can still adjust what an extension inserted. Its bindings are
defaults in the same way: they apply when the layer enables it, and that layer or any
later one can replace them.

The control plane ships generic extensions (no project names). A bridge may ship its own
in the same format. A project or task enables extensions with `use: [<name>, ...]`. An
extension declares the bindings it requires, so it cannot be enabled where it doesn't fit.

An extension with `quiet: true` in its `extension.yaml` leaves no trace in a bridge whose own `bridge.yaml` `use:` does not name it, as `impact` (§9a) does: its `help:` entries and its pipelines' help are left out of the `help` word, `ensign help requests` and the session-start pointer. No quiet extension warns at session start except `impact` (§9a), which warns when a project or open task names it where `bridge.yaml` does not.

A pipeline's or extension's `help:` entry may carry `run:`, the command that carries the request out. `help` never shows it; `ensign help requests` lists every one, generated at call time, and the SessionStart hook points at it after the manual, so the session doesn't have to guess how to "squash this task's commits".

### 4.4 Skills

**A skill is knowledge of a technology.** The test for whether a fact belongs in one:
*would it be true on a different project using the same technology?* If yes, it is skill
material. Facts about one codebase — its types, conventions, servers — belong in the
project's rules or the task journal.

**Definitions** live at three layers:

| Layer | Holds | Example |
|---|---|---|
| bridge `skills/` | technology knowledge that must stay in that context | an internal framework; engine facts learned on the job |
| project `skills/` | rare: a technology only this project uses | a project-private DSL |

A skill of the same name at a lower layer **extends** the one above it (the bridge's
`go.md` adds to the control plane's). Replacing it outright needs `replace: true`.

**Selection** happens at the project and task layers:

```yaml
# skills/go.md frontmatter
description: Go language and standard library
default-roles: [coder, reviewer, style-reviewer]
delivery: inject

# project config
skills: [go, proto]

# task.md: this job also touches the build scripts
skills:
  add: [cmake]
  remove: [proto]
  roles: { cmake: [coder] }
```

**Project design files.** A project's design lives in `<bridge>/projects/<p>/design/`, apart from `project.md`, which holds only instructions to the session. Design files are the `*.md` files anywhere under that folder, named by their slash-separated path relative to it (`designFiles`, `cmd/ensign/design.go`). A file's summary is its first non-blank line with any leading BOM, `\r` and leading `#` markers stripped; an empty file has an empty summary. Ensign lists the files and never prints their contents. `ensign task open` prints a `design` block just before the project notes, only when the project has design files: one line per file (name and summary), marked with `*` for the files named by the task or by its next pending subtask. A run's work item gets a `## Design` section after the subtask section and before `## Project rules`, listing each file's absolute path and summary and marking the files named by the task or the chosen subtask `(review)`; it is omitted when there are no design files. A task's frontmatter and a subtask's frontmatter both take `design:`, a list of design-file names; a name that is not a design file of the project is an error. The task's names are checked by `task open` and `loadTarget`, every subtask's by `pickSubtask`, and `task open` also checks the next pending subtask. A project with no `design/` folder behaves as before. Git does not track an empty folder, so an empty `design/` made by `project new` does not survive a clone until it holds a file. The post-compaction read line (see the SessionStart hook) names the design folder but not its files, and the incoming-intake re-read list does not include design files. `project.md` has a size limit, `projectNotesBudget` (`cmd/ensign/main.go`): 8,000 bytes, measured as the file's size on disk, a hygiene limit unrelated to any reprint. When `project.md` is over it, `ensign task open` prints a `notes` line just before the notes block, naming the file, its size and the limit, saying that `project.md` holds the session's standing instructions and that the project's design belongs in `projects/<p>/design/` (`projectNotesWarning`, `cmd/ensign/bridge.go`). The notes are still printed whole and nothing is refused. SessionStart does the same for every source: one `starship: ` situational line per project under `<bridge>/projects/` whose `project.md` is over the budget, at the lowest priority (`linePriorityNotesBudget`), held and counted like other lines when they do not fit.

**Subtasks.** A task can be split into subtasks: `<task>/subtasks/<NN>-<name>.md`, one file each, ordered by the number its name starts with and then by name. A subtask has a `## Goal` and/or `## Scope` (a subtask with neither is refused) and optional frontmatter, `location: <name>`, which is required when the task uses several locations and must be one of them. Each is run on its own, one after another, on the task's one branch: `ensign run <project>/<task>` takes the first pending subtask, `--subtask <name>` a named pending one. The run's work item is the task's goal and scope, the subtask's goal and scope under a `## Subtask <name>` heading, and an `## Already on the branch` list of the earlier done subtasks; later ones are not mentioned. Progress is read from the task's journal, which the bridge commits, so it reaches every machine: a run line `subtask <name>: success` marks the subtask done, and `ensign task subtask done|drop <project>/<task> <name>` writes a journal line that marks it by hand. `task open` and the listings show `subtasks <done or dropped>/<total>` and the next pending one; the run summary and the history line name the subtask. Publishing stays task-level, and a sequence's publish step after a group lands every location the group's runs worked in (see Sequences). A task with no `subtasks/` folder works as before; consecutive subtasks in independent locations (unrelated, with code folders that neither match nor nest) run side by side, in a group of runs, one per subtask; the sequence runs the groups one after another.

**Delivery** is per skill:

- **`inject`** (default): the driver adds the skill as an augment at `stage.before` for
  each stage whose role is in the skill's role list. Guaranteed; costs the skill's full
  length on every such dispatch. For skills a role must not work without.
- **`on-demand`**: the listing in the agent's prompt gives the skill's description and the path of a file in the run's folder holding its full text (every layer, plus learned entries), and the agent Reads the file when it judges the skill relevant. Cheaper for large reference skills. ensign writes the files once, when the run is created.

Probed on 2.1.312 (§7.1), for the Claude Code skill mechanism: subagents with a relevant skill loaded it in 10 of 10 runs and followed it each time, as did the session agent in 6 of 6. Delivery doesn't use that mechanism, because an agent with a `tools:` list has no Skill tool. Those conditions
were favourable — two skills, descriptions that matched the task closely, rules the model
could not have guessed. The risk grows with many skills, vague descriptions, and
technology the model believes it already knows, which is why `inject` stays the default.

**Learning.** When a run has skills, every stage agent is told it may add a line per
fact it had to establish about a technology itself to its report:

```
fact: shell | set -e does not apply inside a function called in a condition | tested with bash 5
```

The driver saves each one as its own file, `skills/pending/<skill>/<run>-<dispatch>-<n>.yaml`
in the bridge, without slowing the run. `ensign run --pipeline skill-curate` (scope
`bridge`, no lead) dispatches one `curator` per skill with pending facts; each folds its
facts into `skills/<skill>.learned.yaml` under the rules of §4.5, and the facts it was
given are cleared either way. A skill's learned entries are appended to its text
wherever it is delivered. A fact for a skill that doesn't exist is held in `skills/proposed/<name>/` until the user makes the skill or discards the facts: agents are told which skill names exist, `status` lists the held facts, `ensign skill new <name> --description <text>` creates the skill and makes its facts pending, and `ensign skill discard <name>` drops them. `skill new` refuses a Windows reserved name (`con`, `nul`, `com1` and the like), and a fact line naming one is skipped as an invalid name is; `skill discard` still accepts one, so facts already held under it can be cleared. `status` offers "make a <name> skill" or "discard the <name> facts" only for a held folder whose name is usable; for one that isn't (it fails the name rule, or Windows reserves it) it shows the fact count and tells you to remove the folder by hand, with no offer. A folder in `skills/pending` with facts whose name isn't a usable skill name is skipped with a warning when a skill-curate run lists its items, and stays on disk; a curation report for such a name is refused before anything is written.

**Learned facts land in the bridge's copy of the skill, never the control plane's.**
Promoting one into a public skill is a starship task like any other change (§3.2), stated
as a fact about the technology alone.

### 4.5 The curator

One `curator` role maintains every curated document: style guides (§9), skills'
learned entries (§4.4) and declared documents (below). A stage marks itself with `curates: style`, `curates: skill` or `curates: document`,
and its agents are the only writers of those documents. Any other `curates` value fails validation. Each document type supplies a
brief (`briefs/curate-style.md`, `briefs/curate-skill.md`, `briefs/curate-document.md`); the pass and the checks are
the same for all of them. The curator's context is deliberately small — the document,
the proposals, and anything that outranks them — so its attention goes to consistency.

A document is YAML: entries with an id (`S12` for style, `K12` for skills), a status
(`candidate` or `active`), the text, a hit count and evidence. The curator first
consolidates what is there, then folds in the proposals, and returns the whole document
plus a ledger in fenced blocks:

````
```starship-document
entries:
  - id: S3
    status: active
    text: "Return early on error; no else after a returning if."
    hits: 3
    evidence: ["src/session.go:88 — rewrote if/else into a guard clause"]
```

```starship-ledger
S3: reworded
S7: "merged-into S3"
S9: "dropped — contradicts @style"
S14: new
```
````

When the curator stops, the driver checks the rewrite before writing it, and blocks the
stop with the reasons if it fails:

- every existing id appears in the ledger as `kept`, `reworded`, `promoted`,
  `merged-into <id>` or `dropped <reason>` — nothing disappears silently;
- `kept` means unchanged, for style, skill and document curation alike: `text` and `status` identical, `hits` may rise, `evidence` may grow (every old element still present; order is not compared). Anything else under `kept` is refused, and the curator uses `reworded`, or `promoted` for a status change; a candidate becoming active under `kept` is refused;
- a merge keeps the lower id;
- a new entry has evidence and starts as `candidate`, unless an authoritative source
  (`source:<id>`) backs it;
- a candidate is promoted only on its second sighting (hits ≥ 2) or an authoritative
  source; an active entry never goes back to candidate;
- the document fits in 150 lines.

**Declared documents.** `bridge.yaml` may declare `documents:`, a map from a name (`^[a-z0-9][a-z0-9-]*$`) to `path` and, optionally, `rubric`, all relative to the bridge. A `path` ends in `.md` and lies under `notes/` or `projects/<project>/documents/`, the two places the journal commits and nothing else writes; neither path has a backslash, an empty segment, a segment starting with a dot or a `..`. A name is declared once, no two names share a path (compared without regard to case), and a rubric is another `.md` file than the document. `documents:` is parsed on its own, apart from `BridgeFile`, so a malformed key breaks nothing but the commands that use it; errors begin `bridge.yaml: documents: <name>: `. For a new period, a document needs no template: edit its `path`, or declare another name.

A declared document is Markdown so `notes/` can carry it: a `# <name>` line, a note that the curator maintains it, and exactly one `starship-document` block holding the YAML above, with ids `D1`, `D2`, … and no authoritative sources. A missing file is an empty document, so a first curation works. A file with no block, two blocks or invalid YAML is an error and is never overwritten; a rewrite replaces only the block and keeps the rest of the file and its line endings. A block ends at the first line that is exactly three backticks, and YAML indents entry text, so text may hold such a line. The write goes through a temp file and a rename. The notes index at session start lists file names only, never contents.

Proposals arrive from any place and time: `ensign document propose <name> <text> [--evidence <text>]` writes one YAML file, `documents/pending/<name>/<time>-<random>.yaml`, holding the text, the date and the evidence if given (a proposal without evidence is cited as `proposal:<date>`), written through a temp file under `.starship/tmp/` so a killed write leaves nothing to commit, and which the journal commits (§10.2) so it follows the user between machines. The name must be declared. `ensign run --pipeline document-curate` (one `curate` stage, `curates: document`, parallel over the declared documents with a pending file) gives the curator the document, the rubric if there is one (which says what belongs and outranks the proposals), its entries and the proposals. Before any dispatch the run fails, naming the document and the problem and never its content, if a selected document does not load or its rubric is missing. A pending folder for an undeclared name is skipped with a warning. The pipeline has no lead, so either outcome, `updated` or `unchanged`, finishes the run as success, with the reason "curate reported <outcome>". When the curator stops, the files it was given are removed whether or not it changed anything, so a proposal the curator leaves out is dropped, not deferred; one that arrived since survives.

`ensign run --pipeline document-curate --document <name>` narrows the run to one document: its `pending-documents` stage gets that document alone, so there is at most one curator. Other documents' pending proposals stay pending. The flag is refused for an undeclared name and for a pipeline with no stage over `pending-documents`; a document with no pending proposals fails with an error naming it. Only the selected document is checked for problems, so a problem in another document doesn't refuse the run. The selection is saved as `State.Document` and a retry keeps it.

Before creating a run, `ensign run` checks that for every stage with `curates:` an agent carrying that role's name exists in `.claude/agents` (any file name). If it is missing and no run is live, it runs `link`; if a run is live or `link` fails, the run is refused, naming the role and file. A role's own file that exists but is broken is refused as such, with no link attempt. `--dry-run` only reports the missing file and changes nothing. Per the Claude Code documentation (read 2026-11-06), an agent file added to an existing `.claude/agents/` is picked up mid-session, but a first file in a new `agents` directory needs a restart, which the run says. `.claude/agents` is also generated by `ensign link`, `setup`, `update` and `init`, and at session start when stale and no run is live.

A declared document may be private, so its content stays out of anything that is committed or printed: the `curated` log line carries the path and entry count, not the ledger; the dispatch stores no summary and logs only the outcome; no `fact:` is asked of the stage or recorded from it; a refusal sent back to the curator names ids, and quotes no YAML value; the brief tells the curator to give counts and ids only in its summary. `ensign document propose` prints the document's name, never the text. The run's `reports/<dispatch>.md` is left as written; it is in the run folder, which is not tracked.

### 4.6 Integrations

Integrations with outside systems — issue trackers, wikis, code review systems — live at
the **bridge** level, as extensions in the bridge: the scripts, their bindings (such as
`@review-fetch`, `@review-post`), and their configuration. A project overrides any of it
for its own needs, and a task overrides it again, through the usual layering. None of it
lives in the control plane; which systems a context uses, and how, is part of that
context.

---

## 5. Pipelines

### 5.1 Format

A pipeline is a small state machine. Each stage names a role and the outcomes it may
report; each outcome names a transition. There is no expression language.

Transitions:

| Transition | Meaning |
|---|---|
| `next` | the following stage |
| `{ goto: <stage> }` | jump to a stage |
| `{ finish: success }` | end the run successfully |
| `{ error: <code> }` | end the run as `error` with this reason code |
| `{ ask-user: "<question>" }` | end the run as `ask-user` |

Budgets:

`loop` is the old name of `coder-loop` and is still read as it in pipelines, overrides, extensions, `--budget` and saved runs.

- `spend: <budget>` on a **stage** spends once each time the stage is entered.
- `spend: <budget>` on an **edge** spends once each time that transition is taken.
- `reset: <budget>` on an edge restores that budget to its full value.
- A budget is the maximum number of spends. The spend that would exceed it triggers
  `on-exhausted` instead.

Nesting: a stage with its own `stages` is a lead that dispatches them. A pipeline has one lead; a lead inside a lead is rejected at validation (nested leads are backlog, §15.2). The driver tracks the lead through dispatch tags.

A top-level lead (a top-level stage with nested stages) must be `dispatched-by: session` and must be the pipeline's first stage; `validate` refuses a pipeline otherwise.

A pipeline file also carries a one-line `summary` and a `help:` list of entries (`say`, `does`, `run`) that `help` and `status` show; a stage may name a `brief` file and, in the curation and style-generation pipelines, what its agents write with `curates` (`style`, `skill` or `document`).

### 5.2 The default coding pipeline

```yaml
pipeline: coding
version: 1
requires-bindings: [build, test]
budgets: { coder-loop: 3, test: 3 }
free-roles: [explorer]        # may be spawned at any point; does not advance the pipeline

stages:
  - id: run
    role: orchestrator
    dispatched-by: session
    stages:
      - id: code
        role: coder
        spend: coder-loop
        parallel: { over: assignments, join: all, max: 5 }
        outcomes:                     # precedence order: the join takes the first one any branch reported
          blocked:  { error: blocked }
          broken:   { goto: code }
          compiled: next
      - id: gather
        role: coder
        outcomes:
          compiled: next
          broken:   { goto: gather, spend: coder-loop }
          blocked:  { error: blocked }
        skip: { unless-swarm: code, outcome: compiled }
      - id: review
        role: reviewer
        parallel: { over: dimensions, join: all }
        dimensions: [correctness, style]
        dimension-outcomes:           # the outcomes each branch may report; * is every other dimension
          style: [style-findings, clean]
          "*":   [findings, clean]
        outcomes:                     # precedence order: the join takes the first one any branch reported
          findings:       { goto: code }
          style-findings: next
          clean:          { goto: test }
      - id: style-apply
        role: style-reviewer
        outcomes:
          done: next
      - id: test
        role: tester
        outcomes:
          pass:  next
          fail:  { goto: code, spend: test, reset: coder-loop }
          error: { error: test-error }
      - id: docs
        role: documentation
        report-fields: [files, checked]
        outcomes:
          updated:   { finish: success }
          unchanged: { finish: success }
          blocked:   { error: blocked }
        skip: { unless-binding: docs, outcome: unchanged }

on-exhausted:                         # run-wide, beside budgets
  coder-loop: { error: "budget:coder-loop" }
  test: { error: "budget:test" }
```

What this encodes:

- **`coder-loop` bounds one cycle.** Every pass through `code` spends it, whether the pass was
  a compile retry or a response to review findings. Three passes without reaching a
  clean, compiling state ends the run.
- **`code` is a swarm of up to `max` coders.** The lead picks how many coders k to use (1 to `max`, 5 by default) and writes one brief per coder, splitting the work so that no two assignments share a file. File ownership is the lead's planning only; starship does not enforce it (the edit guard treats a `gather` coder like a `code` coder). Review findings and test failures go back to `code`, and the lead may pick a new k each round.
- **`gather` finishes a swarm.** One coder gathers the swarm's edits and gets them compiling, so starship runs no build of its own. Each `broken` gather spends one `coder-loop`, the same cost as `broken` from `code`, and exceeding the limit ends the run with the `coder-loop` on-exhausted error. `gather` is skipped, silently and with no note, when the last `code` round used one coder. A run started with `--start gather` has no `code` round recorded, so it runs `gather`.
- **`test` bounds cycles.** A test failure starts a new cycle with a fresh `coder-loop`. A budget is exhausted by the spend that exceeds it, so `test: 3` tolerates three test failures and ends the run on the fourth. Worst case: 4 cycles × 3 passes = 12 coder passes.
- **The `test` stage may be run by ensign itself.** When the `@test` binding is plain, ensign runs the stage as `ensign run-stage` instead of dispatching the tester (§4.1). When only the tester's `@build` is runnable, ensign runs the build first and the tester then runs the suite (§4.1, pre-build).
- **The coder reports whether it compiled** (`compiled` / `broken`), so every compile
  attempt is a pass the driver can count. A swarm coder (k > 1) does not compile: it reports `compiled` when its edits are done, or `blocked`, and the `gather` coder compiles.
- **A full run reaches `success` only through `pass`.** A suite that didn't run is an `error`,
  never a success. The one other way in is `--start docs` (below), which skips the test stage and ends through the documentation outcomes. The `@done` binding is a `require` check on the way to `success`; if it
  fails, the run ends as `error: done-check`.

### 5.2.1 Starting elsewhere, and syncing first

A run may start at any stage, and may sync the workspace first:

```
ensign run <task> --sync --start test
```

- `--sync` runs `@sync` as a `require` handler at the lead's first dispatch, after the `.tested` marker is cleared and before `run.start`, so a `git-catalog` base is recorded after the pull. A failing `@sync` ends the run as `error: handler` with `@sync failed: …`. `--sync` is refused when creating the run unless the `@sync` binding is defined (`--sync needs the @sync binding`).
- `--start <stage>` begins at that stage; budgets start full. It is refused for a stage that would be skipped, such as `docs` when no `@docs` is declared or `documentation: off` is set.

This covers "commits came in from another machine — pull them and make sure they compile
and pass": the coding pipeline started at `test`. `pass` ends the run as `success`;
`fail`, including a failed compile, goes back to `code` and the normal loop fixes it.
`ensign run <task> --start docs` runs the documentation stage by itself and tests nothing: a github-pr task already tested stays tested, and one that isn't needs `--start test` before it is published (on a pipeline with no `test` stage, which has no `--start test`, a task with no marker needs a full `ensign run <task>` instead, since the docs run never records one).

### 5.3 Extending a pipeline

Later layers edit a pipeline with explicit operations on stage IDs. A list is never
silently replaced.

Each layer has one config file, and they all share the same shape: `bridge.yaml` for the
bridge, `projects/<p>/project.yaml` for a project, and the frontmatter of `task.md` for a
task. The one exception is `rules:`, which the task layer does not take, and which is read only in extension and location layers (see below). Pipeline operations go under `pipelines.<name>.ops`, next to the layer's bindings. `bridge.yaml` alone also takes `session-edit`, a list of extra folders the session agent may edit (relative entries are taken from the bridge folder; code folders never go there):

```yaml
# projects/supernova/project.yaml (a task.md frontmatter block looks the same)
platforms: [linux, macos, windows]   # project.yaml only; required for code
pipeline: none                       # project.yaml only; its tasks have no code by default
pipelines:
  coding:
    ops:
      - append: { stage: review, dimensions: [concurrency, security] }
      - insert: { before: test, stage: { id: migrations, role: tester,
                  brief: briefs/migrations.md,
                  outcomes: { fail: { goto: code }, pass: next } } }
      - remove: style-apply
      - set:    { budgets.test: 1 }
      - set:    { on-exhausted.test: { ask-user: "test budget spent — another cycle?" } }

use: [git-catalog]

bindings:
  build: { command: "./build.sh --fast" }
  test:  { not-applicable: "proto-only repo, no suite" }

documentation: off                   # bridge, project or task (a `documentation:` key under a location is refused with an error; a location can carry a `docs` binding); the documentation stage is on unless a layer says off, and a later layer wins

events:
  stage.after:test: [{ observe: scripts/post-summary.sh }]
```

`rules` is a list of strings, read only in extension layers and under `locations.<name>`. A top-level `rules:` in `bridge.yaml` or `project.yaml` is no longer read (`loadTarget` adds rules only for extension and location layers); `retiredRulesWarnings` (`cmd/ensign/config.go`) makes `task open` and the run summary warn, never fail, while one is non-empty, naming `RULES.md` or `projects/<p>/RULES.md` as where to move it. The union of the list rules in layer order, duplicates dropped, reaches every agent of the run through the `## Rules for every agent` section (below) and is shown in the run summary with each rule's source. A task's frontmatter `rules:` is ignored, and task-specific rules go in the task's Scope.

**Rules files.** Two optional files carry the bridge's and project's rules for every agent: `<bridge>/RULES.md` and `<bridge>/projects/<p>/RULES.md`, the project's applied after the bridge's. They have no size cap, since they are meant for truly global rules. `readRules` (`cmd/ensign/rules_gate.go`) trims the file, so a missing, unreadable or whitespace-only file is absent, and with neither file nothing changes. `rulesSection` builds a `## Rules for every agent` section, the bridge's contents then the project's, then the run's list rules each as `- <rule> (from <source>)`; it is empty when all are absent. Runless dispatches get the files only. The work item no longer carries a `## Project rules` section. Every Agent or Task dispatch carries it: the session's PreToolUse rewrite (`rulesUpdate`, using `liveRules`, where the project is the session's recorded task's and with no task only the bridge's file is used), and inside a run `leadPrompt`, `stagePrompt` and the free-role and non-stage dispatches of `hookPreToolUse`. A run freezes both contents and the merged list rules at start in `Snapshot.BridgeRules`, `Snapshot.ProjectRules` and `Snapshot.Rules` (`createRun`, `pipeline.json`) and every dispatch of the run uses the snapshot; `retryRun` passes the failed run's along, so a retry keeps them. The session is also gated on reading the files, described under SessionStart below.

A task's frontmatter also names its `pipeline` (default `coding`) and its `workspace`. `pipeline: none` marks a task without code: goal, status, decisions and history, but no workspace, locations, VCS checks or runs. A project's `pipeline: none` (the only value that key takes; anything else is refused) makes that the default for its tasks, and a task's own `pipeline:` wins. `platforms:` stays a code rule: a code task still fails validation at run time without them.
New pipelines are files in a `pipelines/` directory — the control plane's, or an extension's.

The operations are `insert` (a stage, placed `before:` or `after:` a named stage), `remove` (a stage), `replace` (`{stage, with}`: the named stage is swapped for the one under `with`), `set` and `append`. `append` adds to a list field and applies only to a stage's `dimensions` and the pipeline's `free-roles`; `set` on a list field replaces it explicitly. `set` on a stage takes `role`, `brief`, `spend`, `dimensions`, `report-fields`, `parallel` and `outcomes` (or `outcomes.<name>` for one outcome); on the pipeline it takes `budgets.<name>`, `on-exhausted.<name>` and `free-roles`.

`bridge.yaml` alone also takes `keep-runs`, how many finished runs (status `success` or `error`) the bridge keeps in all; the default is 500, and 0 keeps none. Runs are stored per bridge, so there is no project or task setting. Runs that are pending, running or waiting for the user are never deleted; an ask-user run that can't resume because its `pipeline.json` can't be read is ended with `ensign run clear`, and once cleared it is a finished failed run that the cleanup removes beyond the limit (below). SessionStart deletes the oldest finished runs beyond the limit, at most 50 delete attempts per start (a delete that fails still uses up the cap, and the cap is shared with the pipeline-only folders below), drops session links whose folders are gone, and reports on the start line how many runs it cleaned up, how many it could not delete, how many old runs it could not open and how many scratch folders it could not empty (see below); `ensign gc [<keep>]` does the same on request, with no cap, and prints `removed N runs, emptied N scratch folders, dropped N session links`, appending `, could not delete N runs`, `, could not open N old runs`, `, could not empty N scratch folders` and `, could not sweep N session files` only when those counts are above zero. `ensign gc` prints its full line and then exits 1, with `ensign: cleanup did not finish: see the warnings and counts above` on stderr, when any delete, run folder that could not be opened, scratch emptying, runs listing, held-session listing, sessions-folder listing, or session-file removal, rename or restore failed. The session-start hook only reports these and its exit is unaffected. When the runs folder exists but can't be read, `ensign gc` warns on stderr and appends `, could not list the runs` to its line, and the session-start line says `could not list the runs`; no run is considered for deletion and a missing folder reports nothing. The cleanup keeps a corrupt run, one whose `state.json` can't be read. A finished run with a bad `pipeline.json` (missing, unparseable, or failing budget canonicalization) is deleted like any other finished run beyond `keep-runs`, a state-only folder included, and each removal counts as an attempt; these don't count as `could not open`, so `ensign gc` doesn't exit 1 and the start line doesn't report them. The cleanup keeps a cleared run (`ensign run clear`), silently, while a `.tested` marker exists for a task and location it counts against with no later pass: a run with a readable `pipeline.json` matches by task and location, one with an unreadable `pipeline.json` by its id, for every location of the task; the hold ends when a later pass exists or the marker goes. If the runs scan or the tasks-folder listing fails, cleared runs are kept and reported as `could not open`. A plain file at `.starship/tasks` or higher up its path counts as a failed listing on every platform; only a truly missing tasks folder means no markers. A failed run that wasn't cleared has no such hold. The cleanup also deletes a run folder that has a `pipeline.json` and no `state.json` once the `pipeline.json` is older than 5 minutes, unless an open sequence holds the run or the run's lock is held (`state.json` is checked again under that lock). These folders are left by a delete that failed or crashed, or a run creation that failed; they don't count toward `keep-runs`, they are handled before the finished runs, and a session link is dropped only once its folder is gone, so a folder that survived or was skipped keeps its link. A link is dead only when its named run folder is really missing; a plain file on that path keeps the link. The cleanup also removes the `<session-id>.task`, `.pin`, `.env`, `.sequence`, `.sequence.corrupt`, `.writes`, the input and text files saved for its writes (`.writes.<token>.json`, `.writes.<token>.<n>.txt`) and `.direct`, `.topic-*` files of sessions untouched for 30 days (the newest file of the session, link included, sets its age), unless the session has a run that has not finished or an open sequence, or its sequence lock is held. A session whose linked run's `state.json` sits under a plain file (at `runs` or `runs/<id>`) counts as busy; only a state file that is really missing lets the check move on. It also removes the session's `.lock`, `.sequence.lock`, `.sequence.tmp`, `.writes.lock`, `.writes.tmp` and `.tmp` files once the session is that idle (the leftovers' own mtimes count, as do the session's other files and link) and not busy, unless the lock that goes with the file is held: only the locks for the files present are tried, `.sequence.lock` for a `.sequence.lock` or `.sequence.tmp`, `.writes.lock` for a `.writes.lock` or `.writes.tmp`, and `.lock` for a `.lock` or `.tmp`. Sweeping session files and handling `.gc` files run only for the cleanup that gets `.sweep.lock`; dead links are dropped regardless. `<pid>.pid` and `*.connectors` files older than 30 days are removed, each on its own age. Every cleanup, `ensign gc` and the session-start one alike, also sweeps the publish records of closed or vanished tasks (`sweepClosedRecords`): a closed task's `<project>--<task>.publish`, `.tested` and `@<location>.tested` files under `.starship/tasks`. This retries a close-time removal that only warned, and covers tasks closed before close-time cleanup existed and a marker a run recreated after the close. It also sweeps the `.publish`, `.tested` and `.base` records, with their `@<location>` forms, of encodings with no task on disk, but only after the task has been missing for `sessionFileAge`: the first pass that sees such records writes an empty `<enc>.vanished` marker and sweeps nothing, and the records and the marker go once the marker is older than `sessionFileAge`, with no live run of the encoding and `.publish.lock` free. The marker goes when the task is back or no records remain, and stays while a record's removal fails, so the next gc retries. Absence is timed, not record age, because a task can be absent briefly (a bridge checkout of another commit), and a stale `.publish` would add locations to a re-created task's publish and a stale `.base` is never overwritten. A closed task's `.base` is not swept: nothing stops a squash of a closed task, and a missing `.base` means no catalog base recorded. The sweep isn't counted against the session-start cap. A task name can't be recovered from an encoded file name, so each record is matched forward from the tasks on disk. A task's records are kept when any task encoding to the same file name isn't closed, or can't be read (a warning and a counted failure); when a run of the task is live, pending included; and when its publish lock is busy (silent, the next cleanup retries). A failed tasks listing or live-runs listing sweeps nothing and counts a failure. The sweep never removes lock files: `.publish.lock`, `.close.lock` and `.journal.lock` stay, because `.journal.lock` is re-created for every task on disk, the sweep's gate re-creates `.publish.lock`, unlinking a flock file can give two holders, and they are empty. `ensign gc` appends `, removed N publish records of closed or vanished tasks` and `, could not sweep N publish records of closed or vanished tasks` to its line when those counts are above zero, and a failed sweep makes it exit 1; the start line adds the same two parts as ` · removed N publish records of closed or vanished tasks` and ` · could not sweep N publish records of closed or vanished tasks`.

A run empties its `scratch/` folder when it finishes (success or error); `reports/evidence/` is kept with the run until it is deleted. The cleanup empties the scratch folders of the finished runs it keeps; runs an open sequence step still needs are left alone. If the cleanup can't list the held sessions it warns on stderr that no run was deleted and no scratch folder emptied, deletes no run and empties no scratch folder, and reports `could not list the held sessions`, but the dead-link pass and the session-file sweep still run. When the sessions folder can't be read the cleanup warns on stderr and reports `could not list the session files`; a missing folder, or a plain file on its path, reports nothing from that check (a plain file on the path still makes the held-session listing fail). An unreadable sessions folder usually also reports `could not list the held sessions`. A session file that can't be locked, read, removed, renamed to `.gc` or restored in the sweep warns on stderr and counts toward `could not sweep N session files`, once per failed operation; a file already gone counts nothing, and the file is tried again at the next sweep. If a session file can't be restored after the session is judged live, or the check of its original name fails, its `<name>.gc` is kept rather than deleted, because it is the only copy of a file in a session judged live. A later sweep that holds `.sweep.lock` judges a session-file `.gc` older than the `.gc` age limit by its session: in a live session it restores the file unless a newer file holds the name, in which case the `.gc` is removed, and in a stale session it removes the `.gc`. A failed retry keeps the `.gc` and is reported again each sweep, until the session goes stale. The retry holds `<id>.sequence.lock` when the session has `<id>.sequence` or `<id>.sequence.gc`; if that lock is held, the session's `.gc` files stay untouched that sweep. A dead-link `<id>.gc`, and any `.gc` that isn't a session file, is still removed by age alone. A session link whose restore fails differs: when the rename back fails, its tmp is removed. A real error taking `.sweep.lock` warns `could not lock <path>` and counts as a failure, and the sweep then skips the session-file sweep and `.gc` handling but does the rest; a missing sessions folder, or a plain file on its path, stays quiet. A real error taking a session's lock in the sweep warns the same way and counts, and that session is skipped until a later sweep; a held lock stays quiet. When judging whether a session is stale, a failed read other than a missing file warns `could not read <path>`, counts, and treats the session as not stale, so no `.gc` is removed on a failed read. A failure of a file's information while grouping session files or leftovers, other than the file being gone, warns `could not read <path>` and counts once, and the group is skipped either way. In the sweep of `.gc`, `.pid` and `.connectors` files, an entry whose file information can't be read warns `could not read <path>` and counts toward the same session-file count, unless the file is already gone. The first removal of a lock file after the other files is not reported, because Windows refuses it while the file is held; only the second try, after unlocking, is. If restoring a rebound session link fails, the cleanup warns `could not restore session link <path>` and counts it once. If checking the original name fails with anything but not-found, the tmp `<id>.gc` is kept, since it may be the only copy of a live binding, and the cleanup warns the same way and counts once; a later sweep does not retry or restore a kept bare-id `<id>.gc` (the session-file retry does not recognise a bare id), and removes it by age once it is older than the `.gc` age limit. On Windows, scratch emptying and the session-file pass retry transient sharing and access errors until a deadline of 2s that is shared across the whole pass, so a persistent failure adds about 2s per pass and not per item, and after the deadline each item gets one try; a retry that succeeds reports nothing. A run that finishes empties its scratch folder with its own 2s deadline. The cap counts delete attempts, so a run or folder skipped for a held lock, or one whose state can't be read, uses none; reads aren't capped. A run folder due for deletion whose lock can't be taken because of an error, or whose `state.json` can't be read, warns `could not open run folder <path>`, counts toward `could not open N old runs` and makes `ensign gc` fail, still without using an attempt. A pipeline-only folder (a `pipeline.json` and no `state.json`) whose `state.json` can't be checked for any reason other than the file being missing is kept and reports `could not open run folder` the same way. A folder already gone reports nothing, a lock held by another process reports nothing, and a folder caught mid-delete by another gc can count once and clears at the next gc. On Windows, run deletes in one cleanup share a retry budget of 2s that only failed deletes spend, so successful deletes and reads cost it nothing, and a delete that retries and then succeeds isn't charged; once it is spent, each delete gets one try. This budget is separate from the scratch pass's deadline and the session pass's deadline. Each read of a persistently unreadable `state.json` or `pipeline.json` can take up to 2s with no attempt counted. A failed delete removes all it can, because `os.RemoveAll` keeps going. A folder that keeps `pipeline.json` uses the cap at every start, with or without `state.json`, and 50 or more of them hold back newer candidates at session start; `ensign gc` has no cap and reaches them. The start line reports each outcome on its own, in this order, each only when its count is above zero: `cleaned up N old runs` (with a note that more will be cleaned at the next start if the cap was reached; the note appears only with this part), `could not delete N old runs` (N being the failed attempts), `could not open N old runs`, `could not empty N scratch folders`, `could not list the runs`, `could not list the held sessions`, `could not list the session files`, and `could not sweep N session files`. A scratch failure that persists is reported again at every start while the fault lasts; nothing records or dedupes it. A folder counts as failed when it is not confirmed gone after the delete. If no delete was attempted and nothing failed, the start line says nothing about cleanup. A scratch folder counts as failed when it can't be read for any reason other than not existing, or when an item in it can't be removed; a missing or empty folder is not a failure, and a run that can't be opened or isn't finished is skipped without one. The count is per folder and covers only kept finished runs. A folder with neither `pipeline.json` nor `state.json` is left alone on purpose and uses no attempt. It comes from a run creation that failed early, a crash mid-delete, or a failed delete. After a failed delete it holds only what couldn't be deleted; the other two can leave deletable content, which stays until someone removes it by hand. Reclaiming these folders would bring undeletable ones back into the cap at every start. A folder with a finished `state.json` and no `pipeline.json` takes a `keep-runs` slot and, beyond the keep count, is deleted like any finished run and counts as an attempt; one a failed delete left behind counts as failed each time. On Windows, a session link naming a folder with `pipeline.json` and no `state.json` costs up to 2s each time the session's runs are checked, until the link is dropped; that is the retry that protects a `state.json` mid-save.

A folder or file listing that fails is reported rather than read as empty: a role dispatch is refused when `.claude/agents` can't be listed, `skill new` refuses before writing, starting a run fails when the skills can't be listed, and a stage fails to start when its pending inputs can't be listed. A path that is a plain file, or that has a plain file higher up it, counts as a failed listing on every platform, while a folder that is missing under real folders still reads as empty with no error. The run listing is reported too, except that a missing runs folder, or a plain file at or above its path, reads as no runs because none can exist there. A run folder that can't be ruled out as live fails the listing the same way, with an error naming the run, `ensign run clear <id>` and the folder to repair by hand: one whose `state.json` can't be read or is corrupt, or whose state is not finished and whose `pipeline.json` can't be read. Skipped silently are a finished run with a bad `pipeline.json`, a folder with no `state.json` (the cleanup owns it) and an entry in the runs folder that is not a folder. A session linked to a finished run with a bad `pipeline.json` sees no run, so its hooks don't fail; a live run with a bad pipeline, an unreadable state and a lock failure on a readable run still give an error. So while such a failing run exists, every guard below refuses. `ensign run clear <run>` clears these runs and two more that the listing doesn't fail on (see below): an ask-user run with a bad `pipeline.json`, and a live run whose `pipeline.json` parses but fails budget canonicalization; `run retire` and `run stop` open the run and fail, and point at `run clear` only for a run it accepts (those runs, since both go through the same check), and the cleanup keeps it. For the other unopenable folders they give the open error and no `run clear` offer: a finished run (success or error) with a bad `pipeline.json` (missing, unparseable, or failing budget canonicalization) is said to have finished and block nothing bridge-wide, with a sentence that the cleanup removes it past `keep-runs`, and one that a new passing run of its task lifts its hold on a publish, left out for a success run or a run retired without fault, which hold nothing; an ask-user run with a bad `pipeline.json` is said to be waiting on a question and unable to resume, and `run clear` is offered; a folder with no `state.json` is said to have none and to block nothing, with no promise of removal; a run that fails to open though `run clear` would call it readable (a lock failure) gets the open error alone; a path in the runs folder that is not a folder gives `no run <id>`, as `run clear` does. A run can also be deleted by hand (for example a `supernova` run's folder under `.starship/runs`). When `.starship/runs` exists but can't be listed, the guards that depend on the listing refuse with the error (`link`, `update`, the catalog squash, the rebase and landing checks, starting a run, connector writes; an unreadable or corrupt sequence file also fails the check for a run or sequence waiting for `go`, so `ensign writes add` errors and a `go` with connector writes pending fails the hook and approves nothing), a stale session link reports not ready at session start, the stage-role check records it as unread and still denies a role found in the pipeline files, and the cleanup's session sweep deletes nothing. Two callers report it too: a listing failure while deciding whether a publish was skipped fails the publish step, which can be retried, rather than cancelling it, and one while finding a task's run location is an error from the commands that land work, not a fallback to the sole location or a request for `--location`; an explicit location doesn't list. Not every listing is reported: the cleanup's own scans of the runs and session-link folders drop a read error and read it as empty. A glob character such as `[` in a bridge, control-plane or workspace path means itself and hides no file.

**Clearing a corrupt run or sequence file.** `ensign run clear <run>` accepts a run whose `state.json` is unreadable; a run that is not finished with a `pipeline.json` that is unreadable, missing, or fails budget canonicalization; and an ask-user run with a `pipeline.json` that is unreadable, missing or fails budget canonicalization, since it can't resume without it. So it does not clear exactly the runs the bridge-wide listing fails on: the listing fails only on an unreadable `state.json` or a live run whose `pipeline.json` can't be parsed or is missing, and a `pipeline.json` that fails budget canonicalization or an ask-user run with a bad pipeline doesn't fail it. Clear ends the run as a failure (status `error`) and keeps the folder; it deletes nothing and leaves code folders, branches and worktrees alone, and it does not stop anything the run started, because its files can't be read. A bad `state.json` is kept as `state.json.corrupt`. It needs no session, so it works from a plain shell. It refuses and changes nothing if the run's `lock` or a `dispatch-*.lock` is held; for a run whose files can be read (pointing at `run retire` or `run stop` for a live run), including an ask-user run, which is waiting on a question with nothing to clear (`run retire` and `run stop` say so and point at `ensign resume --answer <text> --run <id>`; `ensign resume` on an ask-user run whose `pipeline.json` can't be read points at `ensign run clear`, with or without `--run`); and for a success or error run with a bad `pipeline.json`, whose refusal says it has finished and blocks nothing bridge-wide, that the cleanup removes it past `keep-runs`, and, only for a run that isn't success and wasn't retired without fault, that a new passing run lifts its hold on a publish. For a folder with no `state.json` it refuses too: with a `pipeline.json`, a cleanup removes the folder once that file is 5 minutes old (`createRun` holds the run's `lock` while it writes `pipeline.json` and `state.json` and the cleanup skips a folder whose lock is held, so the age is only the backstop for a creation that crashed between them); with neither file, no cleanup removes it and it can be deleted by hand. It removes the run from every session link before it writes the state. A cleared live run gets a `FinishedAt` of now. A cleared ask-user run keeps the `FinishedAt` from when it asked, resets its resume point and each scope's position, and so a pass since it asked still lifts its hold. Once cleared, an ask-user run is a finished failed run, so the cleanup removes it beyond `keep-runs` unless a `.tested` marker counts it. A cleared run counts as a failed run of its task, so the task has to pass again before it can be published. Because a finished, non-success run with an unreadable `pipeline.json` can't say which task it belonged to, the publish check judges it from the run id: it counts against any task it could belong to, for every location of that task, and the match can be too wide but not too narrow. A later pass lifts it.

An unreadable sequence file never reads as empty. A plain `ensign run` is refused and `checkAddable` refuses, the status listing and SessionStart's retry of stranded runs report the file as unreadable, and the note a finished run leaves about a publish step is a third note, saying that whether a publish is ahead is unknown (the tested marker stands). `ensign sequence clear [<session>]` sets an unreadable sequence file aside as `<file>.corrupt`, under the sequence lock, and refuses when the file is absent, readable or locked; `<session>` defaults to `STARSHIP_SESSION`. The steps that had not run are dropped, and runs the sequence had queued are not ended: a session's own queued run that no readable sequence holds can be ended with `run retire`, while one a readable sequence holds is still refused. The cleanup sweeps the `.corrupt` file with the session's other files. A sequence read tells a save in progress from an absent file by `<file>.tmp`: not-found with a `.tmp` younger than twice the retry window is retried for the window, then fails as an error that is not not-found, so `hasOpenWork` and `sessionBusy` count the session as busy and the cleanup deletes nothing; an older `.tmp` counts as a crash leftover.

`bridge.yaml` alone also takes `connectors:`, per-role rules for connector (MCP) tools: a map of role name to a list of exact tool names, each `mcp__<server>__<tool>`, or one of Claude Code's built-in `ListMcpResourcesTool` and `ReadMcpResourceTool`.

```yaml
connectors:
  reader:
    - mcp__supernova_mail__read_message
```

A bridge that declares nothing behaves as if the key did not exist. Declaring at least one role (a role with an empty list included, which grants nothing) turns enforcement on (§7). A wildcard, a bare `mcp__<server>`, which would grant a whole server, and any entry for `coder` are errors. `link` also refuses a non-empty list for a role that is installed (shipped, bridge or replacing, matched by frontmatter `name`) whose `may:` block lacks `connectors: true`, since a bridge can narrow a role's definition and never widen it; an empty list, and a key naming a role with no installed definition, are not refused. The control-plane `reader` role (`roles/reader.md`, which reads external content as data and returns facts marked with source and date) is installed only when `connectors:` has a `reader` key; a key with an empty list counts. Whenever a role has a declared list, `link` appends those tools, sorted and without repeating one already there, to the `tools:` line in the frontmatter of `.claude/agents/<role>.md`, for roles from every source. The list is found by the role's frontmatter `name` (the `agent_type` the hook sees), or by file name when there is none. The line is edited as text, so it must be a plain comma list on one line with no quotes, brackets, block list or comment; otherwise `link` fails naming the role. A role with no frontmatter `tools:` line (a body line that starts that way doesn't count) is left as it is and the hook still enforces, except for `reader`: when `reader` is declared, a bridge or extension role whose frontmatter `name` is `reader` (file name if none) is refused at link unless it has a usable `tools:` line that grants none of `Bash`, `PowerShell`, `Agent`, `Task` (each in any case and with or without `(...)`) or `*`, since a reader with a shell, or one that can start a role that has one, would get round the edit guard's limit (§7). Tokens are split on commas and on spaces outside parentheses, as Claude Code does. The two built-in resource tools are covered so that they cannot be a way round the rules. The declaration applies from the next session start, when SessionStart writes the matching `.claude/settings.json` (§11.3). What the reader keeps is prose shaped by `roles/reader.md`; nothing in Go parses it, and the last look at a linked item (§5.3, `links:`) is the reader's own kept entry in that item's facts file: Go stores no per-link state and compares nothing. Under `<bridge>/reader/` there are three levels: facts (one file per subject under `reader/facts/`: `reader/facts/<system>/<id>.md` for a linked item, with characters unsafe in a file name written as `-`, and `reader/facts/topics/<topic>.md` for anything else; each file holds the subject's current facts first, edited not appended, each with source, as-of date and date read, understandable without the source, then a `## Superseded` section with that subject's superseded facts, each dated and naming its replacement; the reader reads only the files of the subjects in front of it, by path or search, never the whole folder; the old `reader/history.md` is retired), short exact quotes kept under their fact where wording matters, and pinned snapshots in `sources/`, made only when the brief says the user said to keep the source. When sources disagree the reader keeps and reports both. Snapshots are text only (an attachment is recorded as a fact), at most 65536 bytes each, with no total cap on `sources/`; the edit guard (§7) enforces the form. The reader's files are committed through the journal (§10.2). A download is not a pin: only when the brief says the user wants a file from an external system does the reader download it through its connector tool and report the path the tool saved it to (a large text result is JSON content blocks, reported as JSON-wrapped, and base64 of a file is reported as such), or, for plain text that came back whole in its context, write it unchanged to `<bridge>/.starship/downloads/<session id>/`; base64 or other binary only in context, cut text with no saved path, a link only or a file not saved is said plainly. The session copies the file to where the user asked (unwrapping JSON and base64 text) and removes the copy from the downloads folder; a run gets the file only when the user says so in the work item, and its lead copies it to scratch or evidence, never the workspace. The folder is under `.starship/` so it stays out of git and the journal, and not under `sessions/`, where `<session id>` is already a file that cleanups scan; ensign never cleans it up.

**Facts migration.** A bridge that declares the reader and still has `reader/facts.md` has its facts in the old layout; the facts are unmigrated exactly when that file exists, and nothing else records the state (`readerFactsMigrated`, `readerFactsPending` in `cmd/ensign/reader_facts.go`). Before it checks, ensign removes a `reader/facts.md` or `reader/history.md` that holds only whitespace, since the reader cannot delete files. A bridge with no `reader/facts.md` counts as migrated, and none of this applies when the reader is not declared. While the facts are unmigrated: session start prints a `starship:` line saying how to run the migration (`readerFactsLine`); any Agent or Task dispatch of the reader, by the session or by a subagent, is refused unless its prompt contains "facts migration", in any case (`readerFactsRefusal`); `ensign brief` exits with an error instead of printing gather briefs; and `ensign task open` still lists the links but replaces the linked-item look-up instruction with a notice that the look-up waits for the migration. All four use one instruction text, `readerFactsMigrationHow`. The reader does the migration when the session dispatches it (`## Facts migration` in `roles/reader.md`): it moves the superseded facts out of `reader/history.md` first, then the facts out of `reader/facts.md`; for each fact it checks whether the subject file already holds it, writes it only if not, then removes it from the old file; text that is about no subject goes to a topic file; and it leaves an emptied old file empty for ensign to remove. An interrupted migration leaves the old file present, and a rerun continues with nothing lost or duplicated.

`bridge.yaml` also takes `connector_writes:`, a list of exact `mcp__<server>__<tool>` names the session may call after the user approves the exact call with `go` (§7). The key being present turns it on, an empty list included; absent, nothing changes anywhere, `go` included. The built-in resource tools and wildcards are errors, and so is a tool that a role also lists under `connectors:`. It needs neither `connectors:` nor a `reader`. Write tools never go on a role's `tools:` line.

`bridge.yaml` also takes `review-opener:`, the command put before the review document's path in what the session shows the user for approval (for example `nvim`, giving a copy-pasteable `nvim /abs/path` line). Unset or empty, the line is the bare path; a value with a control character is refused.

`bridge.yaml` is decoded strictly: an unknown top-level or nested key is refused, naming the file and key, so a misspelt declaration can't quietly do nothing. `sources:` and `documents:`, which are read elsewhere, stay accepted, and `workspace` stays as a legacy key. A refused `bridge.yaml` makes SessionStart report starship as not ready. `connectors:` and `connector_writes:` are bridge settings: in `project.yaml`, a task's frontmatter or an extension's `extension.yaml` they are refused with `<file>: <key>: is a bridge setting; declare it in bridge.yaml`, a null or empty value and a key reached through a merge included, at the same places that refuse `platforms:`. An unknown key in those three files is refused too, with `<file>: <key>: unknown key (line N)`, a nested key named by its dotted place (`events.run.start[0].requre`). A warning would not be enough. The keys are checked at the top level and inside `journal`, each handler of `events`, `pipelines.<name>`, a project's `locations.<name>` and `cross-location`, a task's `vcs` and an extension's `help` items; the contents of `bindings`, `rules`, `skills`, `links`, ops and similar sections are not. `project.yaml` also allows top-level `x-*` keys, whose contents are not checked, to hold YAML anchors; a task or extension has no such keys. A key brought in by a `<<` merge is checked where it lands. A file that has `connectors:`, `connector_writes:` or (in a task or extension) `platforms:` gets that key's own message instead. An extension with an unknown key is a broken extension: it does not stop a command that doesn't use it, help names it, and it is refused when a layer enables it. The code repo's `.starship/project.yaml` and `shipped-reviewed.yaml`, and the front matter of roles, skills, connectors and subtasks, are not checked this way.

`links:` is a separate key, on a task (in its frontmatter) and on a project (in `project.yaml`), not on `bridge.yaml`: a list of `kind` (`ticket`, `wiki`, `mail` or `slack`) and `ref` (a non-empty one-line identifier or URL that Go treats as opaque), with no other key. It is parsed on its own, not as part of the layer, so a malformed `links:` breaks nothing but its own listing. A task's links are its project's plus its own, a repeated kind and ref shown once; a missing `project.yaml` means no project links. `ensign task open` lists them on every path, a task without code included. When `bridge.yaml` declares the reader, it adds a line telling the session to dispatch the `reader` agent with the links before starting work and to report what changed; without the reader, or without links, it says nothing more. Invalid links, or a `bridge.yaml` that can't be read for the reader check, print a `STOP:` line naming the problem, and `task open` still succeeds and prints the task.

**Declared sources.** `bridge.yaml` may declare `sources:`, a map from a source name (`^[a-z0-9][a-z0-9-]*$`) to a `kind` (`mail`, `slack`, `calendar`, `ticket`, `wiki` or `command`) and, except for `command`, a `watch` list of one or more unique, trimmed, one-line items (a channel, a person, a folder, a project, a page, a page tree, a query). For `slack` an item is `#channel` (no whitespace) or `@person` (a DM, spaces allowed), or the reserved `@dms` (any case, in `watch` and `--also`), which means every DM and group DM the user is a member of and never a channel; any casing is normalized to `@dms`, so in `watch` a second casing is refused as a repeat and in `--also` it is collapsed with watch and other extras, and a person whose handle is literally `dms` can't be watched by name; never a pattern (`*`, `?`) or `@here`, `@channel`, `@everyone`, checked for `--also` items too. When `@dms` is watched, the brief's Slack note adds that it covers every DM and group DM, never public or private channels, and that if the DM conversations can't be listed the item is unreadable and never widened to a search. The reader keeps one cursor line `- <source> @dms: <position> (<date>)` for all DMs together, with a first look of 14 days; when `@dms` and an `@person` item are both watched, that DM is read once, from the earlier position, reported under the `@person` item, and both cursors advance. A Slack source also covers the threads the user is in or mentioned in, and the brief says so, so a pass never reads the whole workspace. A `wiki` item is a page URL (that page and its comments), `tree: <page URL>` (the page and every page under it), or the reserved `@mine` (pages the user created or owns, and new comments on them) or `@mentions` (pages and comments that mention the user). A `ticket` item is a project key, `query: <query>` (a saved query in the tracker's language, run as given), or the reserved `@assigned` (open tickets assigned to the user), `@reported` (tickets the user reported) or `@mentions` (tickets and comments that mention the user). Any other non-`@` item is a page reference or project key as given, so a wiki item `query: x` is a page reference; any other `@` item is refused with an error naming the allowed forms, and a bare `tree:` or `query:` is refused. The reserved items and the `tree:`/`query:` prefix match in any case and are stored canonically (reserved items in lowercase, a prefix as the lowercase prefix, one space, then the rest as given) by `canonicalItem`, in `watch` and in `--also`: in `watch` a second casing is refused as a repeat, and in `--also` it is collapsed with watch and other extras. Each wiki or ticket item keeps one cursor line whose position is a last-modified time, with a first look of 14 days. A pass reads only what an item names; if the connector can't run the search an item needs, the item is unreadable (and keeps its cursor), never widened to the space or tracker. A `calendar` item is a calendar's name, and the pass reads who met and across which orgs, as intake entries under the cursor rule. A calendar source may also set `lookahead: <days>`, a whole number from 0 to 31 (7 when absent, 0 turns it off), refused on any other kind with an error naming the source. A `mail` or `slack` source may also set `digest:`, a non-empty list of its own watch items read as a digest (one entry per subject group, see Briefing); each item must be in `watch` (the error names the source) and may appear once, and `digest` on any other kind is refused with `digest is only for mail and slack sources`. Otherwise a source has only `kind` and `watch`, or for `command` the keys below. The brief gives each calendar source a window line: past meetings since the cursor, plus upcoming meetings from the time of the pass through `lookahead` days ahead (or "lookahead is off"). Upcoming meetings have no cursor, each pass reads the whole window again, and they are intake entries (see Briefing). The reader never responds to, accepts or declines an invite and never reads meeting bodies or attachments. Go reads no calendar; the reader does. A `command` source is for a system with no connector (a code review server, `gh`): it has `command:` (a list of strings, the program and its arguments, non-empty with a non-empty program), an optional `timeout` (whole seconds, 1 to 600, 60 when absent) and an optional `env:` map of names (`^[A-Za-z_][A-Za-z0-9_]*$`) to string values, and no `watch` or `lookahead`; `command`, `timeout` and `env` are refused on any other kind, each error naming the source, and `--also` is refused for a command source. `ensign brief` runs every command source, in name order, before it prints the brief: the program is run directly, never through a shell, from the bridge folder, with the user's environment plus the source's `env:` (which overrides a same-named variable, in any case on Windows), and the process tree is killed on timeout. On success stdout becomes `reader/command/<source>.out` and the previous `.out` becomes `.prev`, written through a hidden temp file and a rename; output over 1 MB is cut and ends with the line `[ensign: output cut at 1 MB]`. A failure (non-zero exit, timeout, program not found) leaves `.out` and `.prev` as they were, and the brief lists the source as unreadable with the reason and the last 5 non-empty stderr lines; the other sources still run. The brief lists each command source with its `.out` and `.prev` paths and says the output is a snapshot with no cursor; the reader reads the file with its Read tool and gets no shell and no new tool. Ensign runs the command as given and cannot check that it is read-only; nothing inspects it beyond the checks above, so the bridge owner is trusted to declare only read-only commands. `bridge.yaml` is committed, so `env:` holds server names and usernames (for example `GH_HOST: git.supernova.example`), never tokens or passwords. `sources:` is parsed on its own, apart from `BridgeFile`, so a malformed `sources:` breaks nothing but `ensign brief`; errors begin `bridge.yaml: sources: ` and name the source. The session writes the key when the user asks and tells the user what it changed; no agent writes it. `ensign brief` (below) is the only command that reads the declared sources. A connector call from the session is denied, so a pass goes through the reader. The reader's rules (`roles/reader.md`) own the cursor files, `reader/cursors/<source>.md` (a line per watched item with a resumable position and the date read). Each source has its own file and a reader reads and writes only its own source's files (and its intake), because parallel readers rewriting one shared file erased each other's lines. The source name `unparsed` is reserved and refused (`bridge.yaml: sources: the name unparsed is reserved`, in `cmd/ensign/sources.go`), because `reader/cursors/unparsed.md` holds lines the reader could not read. Go reads these files only to migrate the old shared files (below); they are Markdown, so the journal commits them (§10.2) and the cursors follow the user between machines.

**Briefing.** `ensign brief [--also <source>=<item>]...` gathers the day's intake through the readers and hands it to the secretary, which composes the briefing. It refuses when the reader is not declared and when `bridge.yaml` declares no sources. `--also` lists items (for a declared source, not already watched, repeats collapsed) as extras for this pass with no cursor, an extra going only into its own source's brief (`parseAlso` and `checkAlso` in `cmd/ensign/sources.go`). Before anything else it checks `notes/secretary/goals.md` (one `starship-goals` block) and `notes/secretary/items.md` (one `starship-items` block); a block that doesn't parse makes it refuse with the file and line and run nothing, and a missing file is fine. It then checks that every `tasks:` entry of an item names an existing task (`missingItemTasks` in `cmd/ensign/secretary.go`) and, after the command sources have run, prints a `Problem:` line naming the item for each that doesn't; this is not a refusal, and the briefing still runs. Before any reader is dispatched it migrates the old shared files, `reader/cursors.md` and `reader/mail-read.md`, if present (`migrateReaderState` in `cmd/ensign/reader_migrate.go`): each line is split by its source field, undeclared sources included, and appended to `reader/cursors/<source>.md` or `reader/mail-read/<source>.md` (the mail file is then converted to month files, below); for the same item (a cursor: source and item; a mail record: source and message id) the line with the newer read date is kept, a tie keeps both, and exact duplicates collapse; the old file is removed only after every write has succeeded. Lines that cannot be read are kept in `reader/cursors/unparsed.md`, and every brief prints a `Problem:` line with how many there are until the file is removed. Straight after that it converts the old per-source mail files into month files (`migrateMailRead` in `cmd/ensign/mail_read_migrate.go`, below). Each reader brief names that source's cursor file and its mail-record folder `reader/mail-read/<source>/` and tells the reader to touch no other source's. It removes `reader/intake/<YYYY-MM-DD>/` folders older than 30 days (git keeps their history), runs every command source, then prints one gather brief per declared source, command sources included, each ending with `End of brief.`, and tells the session to dispatch one `reader` agent per brief, all at once in one message, and to read nothing itself. Each brief names the source and its kind, the intake path `reader/intake/<YYYY-MM-DD>/<source>.md`, the pass time for the heading, and the source's kind, watched items, notes and extras (a failed command source is listed as unreadable with its reason). In a gather pass the reader (`## Gather` in `roles/reader.md`, model `opus`) reads each watched item oldest first in batches of at most 50 things (after each batch it appends that batch's intake entries, then moves the item's cursor to the newest thing in the batch) and handles at most 50 things per watched item per dispatch; it writes one entry for every new item it reads since the cursor with no filtering for importance (an item with no cursor looks back 14 days), each with the fields source, time, from, involved, to (how the thing reached the user: named directly, through a named list, group, channel or team, or unknown, filled only from what the source shows), summary (one line), ask (an ask addressed to the user), deadline and user (the reader never infers the user's role from a notification: a list's ask is the list's, not the user's, and `waited on` needs the user named as the one waited on); upcoming meetings in the calendar lookahead window are entries too; a second pass the same day appends a `## Pass <time>` heading and its entries and never rewrites earlier ones; it writes no proposals; it writes intake entries (and a mail item's record lines) before moving the cursor, so a pass that dies re-reads rather than loses; and an item it cannot read is listed as `- unreadable: <source> <item>: <reason>` and keeps its cursor. The reply gives each item exactly one of `drained`, `more remaining` or `unreadable` (an unreadable item is never `more remaining`); an item with more left is also listed as `- more remaining: <source> <item>` under the pass heading. `--also` extras are exempt from the cap: read in full on the first dispatch, in batches, with no cursor, and reported `drained` or `unreadable`. The brief's dispatch instructions tell the session that for each source with an item `more remaining` it dispatches a fresh reader with the same brief plus `continueLine` (`cmd/ensign/brief.go`), which appends to the same intake file and skips the extras and the calendar upcoming-meetings window, and repeats until no item of any source reports `more remaining` (an unreadable item counts as finished); no backlog carries to the next briefing. The brief marks an item listed in its source's `digest:` as `- <item> (digest)` with a note; for it the reader writes one entry per subject group (a ticket, bug or review id when the subject carries one, otherwise the normalized subject) with the count, first and last times, the latest state or change and a link to the latest message, and a message in the group that names the user or asks something of them also gets its own entry (a list's, group's, channel's or team's ask does not); batching and the cap apply. The closing line says that when all the readers have finished and no item reports `more remaining` the session dispatches one `secretary` agent with a brief naming the date and `reader/intake/<date>/` (and, when `use:` names `impact` and `focal:` is declared, the focal's period, starts date when set, ends date, brag file and rubric or default themes: the secretary does not read `bridge.yaml` itself; a malformed `focal:` prints a `Problem:` line and the pass runs without focal work), shows its briefing in full, then runs `ensign journal commit`.

The `secretary` role (`roles/secretary.md`) runs on `opus` with Read, Grep, Glob, Write and Edit and no connector tools. It is installed only when the reader connector is declared, but the edit guard (`cmd/ensign/editguard.go`) limits it to `<bridge>/notes/secretary/` and `<bridge>/notes/focal/` whether or not the reader is declared, because a secretary agent can outlive the reader (its `.claude/agents/secretary.md` stays until `link` is rerun after the reader is removed) and the guard reads the `may.edit` of the definition that the hook's `agent_type` names (`secretary`). Its files there: `goals.md`, one `starship-goals` block, a YAML list of goals with `id` (`G<n>`), `title`, an optional `target` date and `status`, which only the user writes (only the user creates goals); `items.md`, one `starship-items` block of items with `id` (`I<n>`), `title`, an optional `goal`, `status` (`open`, `waiting`, `done` or `dropped`), an optional `due`, `sources`, an optional `tasks` (a list of `project/task`) and `log` entries of `date`, `change` and `source`; `items-archive/<YYYY-MM>.md`, one `starship-items` block per month, where done or dropped items go 14 days after their last log entry, into the month of that last entry; `people.md`; and `briefings/<YYYY-MM-DD>.md`. A pass reads the day's intake, its own files and the bridge tasks named (it reads under `projects/` and never edits a task), updates items with logged, sourced changes, archives, updates people, runs the proactive checks, writes the briefing and replies with it. A promise the user made in their own messages or sent mail becomes an item with a due date (the date given, else the secretary's estimate, said so in the log). The secretary learns the user's preferences from corrections. `notes/secretary/preferences.md` holds plain-language rules (key people, channels, folders, keywords, topics, and overrides of the default thresholds), each dated and quoting the user; the secretary reads and applies it every pass and never writes it (the edit guard allows the whole of `notes/secretary/`, so this is the role text's rule, not the guard's). A rule is added only on the user's word: when the user corrects something ("X isn't urgent", "always flag Y") the session fixes the item and adds a dated rule quoting the user, and a rule the secretary suggests from a pattern is added only when the user says yes. Priority rules live in `preferences.md`, not `bridge.yaml`, and no Go code reads them. Preferences steer the briefing only: what counts toward the focal comes from the rubric alone and a preference never changes the brag file. The secretary ranks with the user's rules and its own judgement; by default anything due within 48 hours or blocking someone is flagged, and every flag says why. The proactive checks each have a default that preferences can override: meeting prep (open items involving the attendees, recent threads with them and the last decisions, for today's and tomorrow's meetings); conflicts (a deadline on a fully booked day, double bookings, a due date before a dependency); stale work (an item untouched 7 days, a review waiting on the user 3 days, a DM or mail to the user unanswered 2 days); and goals with no progress in 2 weeks and work that fits no goal. The briefing's sections, in order: urgent; due soon; meetings today and tomorrow, each with the open items bearing on it and the meeting-prep findings; waiting on the user; progress on goals; everything else (briefly: FYIs and announcements); and suggestions, last, which holds proposed goals, proposed preference rules and channels to start watching. With a focal, progress on goals also flags a goal with no evidence this period, a rubric theme with nothing under it, closed tasks with no Impact in the user's words, and a period ending within 2 weeks.

**Item and task links.** An item's `tasks:` list in `items.md` is the only stored link between items and bridge tasks: nothing is stored in task files, and the back-link is derived from `items.md` (`linkedItemLines` in `cmd/ensign/secretary.go`). The secretary adds a task to `tasks:` only when the evidence is clear; the session adds one when the user asks for a task from an item ("make a task for I23": it creates the task and adds it) or says so ("link I23 to supernova/launch"). `ensign task open <p>/<t>` prints one `item` line per linked item with its id, title, status, due date if set, and goal id and title if set; with no `items.md` it prints nothing more, and if the secretary files don't parse it prints one line naming the problem and still succeeds. `ensign task close <p>/<t>` lists the linked items the same way after `Closed <p>/<t>.`: for an `open` or `waiting` item it adds an entry to the "Deal with the following" block telling the session to ask the user whether the item is done too, and for a `done` or `dropped` item it prints `Linked item …: nothing to ask.`; a parse failure prints one line and the close still succeeds (`cmd/ensign/taskclose.go`). Each pass the secretary reads, for each task of an item, the `task.md` Status and Outstanding sections and the `history.md` entries dated on or after the item's last log date, skipping events already logged on that item with that task as the source, and logs progress with the task as the source. A task is closed exactly when its `task.md` frontmatter has `status: closed`. When all of an item's tasks are closed the secretary judges whether the item is finished; it never marks the item done on that alone and flags what is left in the briefing. The goals section of the briefing rolls up, per goal, its open items, the tasks that landed since the last briefing and what has stalled; the briefing also flags an item that looks like code work but has no task ("make a task?") and an open task linked to no item or goal ("which goal?"). The secretary writes only under `notes/secretary/` and, with a focal, `notes/focal/`. The user corrects the secretary by editing its files directly. The intake files are Markdown under `reader/`, and the secretary's files under `notes/secretary/`, so the journal commits them (`journalChanges` in `cmd/ensign/journal.go`). The `briefing` help topic carries the session's side.

**Declared documents.** `bridge.yaml` may also declare `documents:`, each a `path` and an optional `rubric` for the curator to maintain (§4.5),, parsed on its own like `sources:`, with errors that begin `bridge.yaml: documents: `.

For mail, the reader also appends a line per message read to `reader/mail-read/<source>/<YYYY-MM-DD>.md`, by the message's received date, or `undated.md` when it has no readable received date (source, folder, message id, received and read dates, sender, subject; never the body), so the session, which cannot call the reader's connectors, has a record to work from. A pass never changes mail or offers cleanup. Cleanup happens only when the user asks, through the `mail-cleanup` help topic: only recorded inbox mail, moved to the folder "archive" and never deleted, before registering a move the session has the reader check where each picked message is now, so mail that has since been filed or has gone is not moved; each move is a registered write that `go` approves (§7). The reader never reads those files whole: it searches the whole source folder for a message id before writing a line, skips an id already recorded, and updates the folder on the line of a known id seen in a different folder; cleanup likewise searches the day files and removes a moved message's line from the day file that holds it, and nothing is pruned. Go enforces none of the cleanup rules; the session keeps them, and the move tool must be listed in `connector_writes:`. Go does parse and convert the reader's state files (cursors and mail records), as follows.

Two older layouts of the mail records are converted by `ensign` itself (`migrateMailRead`, `migrateMailSource` and `convertMailFile` in `cmd/ensign/mail_read_migrate.go`): each `<source>/<YYYY-MM>.md` month file and each old `reader/mail-read/<source>.md` file is split by each line's own received date into day files. A line already in the target (same message id, or the same whole line when it has no id) is not added twice, a line with an unreadable received date (or that is not a mail line) goes to `<source>/undated.md`, and other files in the folder are left alone. The old file is removed only after every line is written, so a failure leaves it and a rerun finishes without duplicates. The secretary's old `notes/secretary/items-archive.md` is converted the same way (`migrateItemsArchive` in `cmd/ensign/items_archive_migrate.go`): each item is added to the `starship-items` block of the month file of its last log date (created when missing), an item with no readable date goes to `items-archive/undated.md`, an item whose id is already present is skipped, and text outside the block is kept in `undated.md`. The old file is removed only after every item is written, and is kept, with the problem reported, when it does not parse. Nothing is pruned. Both conversions run together (`migrateRecords`) at session start (an error becomes a session line), in `ensign link --migrate` (which runs after an update) and in `ensign brief`, and when a `reader` agent is dispatched (the PreToolUse hook, `readerMailRefusal`, which denies the dispatch only if the mail-record conversion fails; archive failures are reported at session start and by `ensign brief`). On a rebase conflict in a mail day file the session keeps lines added on either side and keeps removed lines removed (`manual/topics/briefing.md`, Conflicts).

### 5.4 Parallel stages

Review is the coding pipeline's fan-out stage; the curation and style-generation pipelines fan out too. A stage with `parallel` dispatches one agent per entry in the list named by `over`, all on the same commit, and joins their outcomes. `over` is `dimensions` (the stage's own list), `pending-skills`, `pending-documents`, `unprocessed-sources` or `assignments`.

The coding pipeline's review has two default dimensions, `correctness` and `style`, each read-only. `dimension-outcomes` (only on a stage over `dimensions`) limits the outcomes a branch may report: it maps a dimension, or `*` for every dimension not named, to a subset of the stage's outcomes; a dimension a project appends falls under `*`. Names the stage no longer has are ignored (a layer that sets the stage's `dimensions` or `outcomes` stays valid), and a list left with none of the stage's outcomes allows them all. A report outside the branch's list is refused, and the report instructions list only the branch's outcomes. In coding, `style` reports `style-findings` or `clean` and every other dimension `findings` or `clean`. A style finding is `path:line`, the rule or convention it breaks and a behaviour-preserving fix, with no failure scenario (the failure-scenario rule is for every other focus), and the lead rules on it by whether it breaks a stated rule; the join takes the first outcome in the stage's order that any branch reported, so `findings` beats `style-findings` beats `clean`. On `findings` the run goes back to code (spending coder-loop) and the orchestrator puts the style findings into the coder briefs too. On `style-findings` alone the `style-apply` stage (the `style-reviewer` role, behaviour-preserving edits only) applies the reported findings, not new ones, and the run goes on to test with no coder-loop spend. On `clean` the run goes straight to test, skipping `style-apply`.

An event key `stage.before:<stage>/<dimension>` fires its augments only on that dimension's branch; `stage.before:<stage>` augments go to every branch. `stage.after:<stage>/<dimension>` fires when that branch's report is recorded, with the branch's dispatch, before the join; `stage.after:<stage>` fires once the stage's join is complete.

`assignments` is the coding pipeline's code stage (`parallel: { over: assignments, join: all, max: 5 }`). Its branches are chosen by the lead, not the driver: `max` (at least 1, refused with any other `over`) is the most coders the lead may use at once, and the lead picks the count k, 1 to `max`. Each coder's brief starts with the line `assignment: <i> of <k>`; a brief without it counts as `assignment: 1 of 1`. PreToolUse denies a k above `max`, an i out of range, a k that differs from the one the round's first dispatch fixed, an i already dispatched, and a dispatch beyond k. With k > 1 each coder's prompt gets a note that it is assignment i of k, edits only its assigned files, and does not run the compile binding (overriding the coder role's compile gate for that dispatch only); with k = 1 nothing is added and the coder compiles as before. `dimensions` and `empty` are refused with `assignments`. `ensign next` says to dispatch 1 to `max` agents, one per assignment, and while they run reports "n of k coder agents still running". A project or task overrides the count with the stage set op, e.g. `set: { stage: code, parallel: { over: assignments, join: all, max: 3 } }`.

```yaml
      - id: review
        role: reviewer
        parallel: { over: dimensions, join: all }
        dimensions: [correctness, concurrency, security]
        outcomes:
          findings: { goto: code }
          clean:    next
```

- **Branches are assigned by the driver, not chosen by the lead.** The orchestrator spawns
  the reviewers with one shared brief; PreToolUse gives each spawn the next undispatched
  dimension, tagging it (`[starship run=<run-id> dispatch=<dN> stage=review dim=security]`) and appending
  `briefs/review/<dimension>.md` from whichever layer supplies it. A spawn beyond the
  list is denied.
- **The list is configuration.** The coding pipeline's default is `[correctness, style]`, and `dimension-outcomes` gives each dimension its own outcomes (style reports `style-findings` or `clean`).
  Projects and tasks add dimensions with `append`. A dimension with no brief anywhere in
  the layers is a stop, like a missing binding.
- **`join: all` is the only join rule**, and it waits for every branch. The lead cannot dispatch the next stage until
  the join completes; PreToolUse denies it and names the outstanding branches.
- **Outcomes combine by precedence.** A parallel stage lists its outcomes in precedence
  order, and the join takes the highest one any branch reported: one `findings` among
  three `clean` is `findings`. Each branch's report is kept separately in `reports/`.
- **Branches don't spend.** A stage-level `spend` is charged once, on entry; the edge out
  of the join spends as usual.
- **Reviewers are read-only**, so branches can't conflict in the workspace.
- **A stage may take an outcome with no dispatch.** `parallel.empty` names one of the stage's outcomes, which the stage takes, with no dispatch, when its list has no items. `empty` cannot be used with `over: dimensions`, and `--start` refuses a stage with `empty` set and no items. A run whose every `empty` stage has no items fails with the usual "nothing to do" reason, so `document-curate` with no pending proposals still fails with "no declared document has pending proposals to curate".
- **A stage may be skipped after a swarm.** `skip: { unless-swarm: <stage>, outcome: <o> }` takes the outcome, with no note, when the named stage's last round used exactly one coder. A skip takes exactly one of `unless-binding`, `unless-swarm`, `unless-reported` or `unless-outcome`, and `unless-swarm` must name an earlier stage at the same level with `over: assignments`. `unless-reported: <field>` takes the outcome, with no note, when no dispatch that finished since this stage last ran in the run reported a line of that report field (`style-learning` skips `curate` this way when no `rule` was reported). `unless-outcome: { stage, outcome }` takes the skip's outcome unless the named earlier stage at the same level ended its latest visit with that outcome (the coding pipeline skips `style-apply` unless review ended `style-findings`); an outcome the named stage doesn't have is valid and means always skipped. `--start` at a stage with `unless-outcome` is refused, naming the referenced stage and outcome, because a started run has no earlier stages.
- **A stage may be advisory.** `advisory: <outcome>` on a stage names an outcome (not an error) that a dispatch takes in place of any failure to report or to start, with no stop budget spent and no retry, so the join goes on and the run does not fail. `ensign run stop` during an advisory stage takes that outcome on the outstanding dispatches, so their partial results are kept; if the outcome's transition finishes the run, it does so at once, even for a success, without the closing gate (§6.1), and otherwise the run is cancelled as any stop cancels it. Advisory validates on any non-lead stage, and a stop takes the advisory outcome on any such stage, parallel or not: each outstanding dispatch is completed with that outcome and noted "feedback for <dimension> is missing" (a stage that is not parallel notes its own id). A stop never moves the run on to another stage, so it always ends the run; `ensign run stop` prints "Finished run" only when the run finished with success and "Stopped run" otherwise.

### 5.5 Concurrency model

Parallel work is **separate tasks in separate sessions**. Within a run, only a parallel
stage runs concurrently; there are no parallel fragments within one task and no
speculative stages. A session has at most one active (approved) run: a new run replaces a waiting one of the same session, and `ensign run` is refused while the session's run is approved. A session can still be linked to several live runs (queued sequence steps, runs it carried over), so a spawn is tied to its run by the dispatch tag. Two runs must not share a workspace; nothing
coordinates edits between them, so `ensign run` refuses a second live run on the same
workspace.

**How a run is tied to its session.** Every hook payload carries Claude Code's
`session_id`, the same for the session and every agent inside it. `ensign run`, though,
is a command Claude runs through Bash, so the SessionStart hook writes
`STARSHIP_SESSION=<session_id>` to the file Claude Code provides for that
(`CLAUDE_ENV_FILE`), and every later command in the session sees it. The run is recorded
as belonging to that session (`.starship/sessions/<session_id>`), and hooks look runs up
by session. A run created outside any session — from a terminal — belongs to no one until
a session types `go`, which claims the newest such run.

The session id can change while the run lives: `/clear` gives the same conversation a new `session_id`. Resuming (`--resume`, `--continue`) and compacting keep it, as observed on 2026-11-06 (see the end of this section). If the id changed some other way, nothing is carried over and only the agent-first lookup below remains. A hook that carries an `agent_id` looks the agent's run up first, before the session's: if the session's own run already owns the agent, that run is used; otherwise the agent's live run is searched for, and used for the call even when the session is bound to a different run (a restarted session may have started a new run while the old run's agents are still working). A session bound to another run keeps that binding; no `bindSession` and no `State.Session` change happens for either run. If the agent belongs to no live run, the session's run is used as before. Each run is opened and closed in turn, so no two run locks are held at once. The agent's run is found by: first the run named by the dispatch tag in the agent's transcript (`agent_transcript_path`, else the path derived from `transcript_path`), then any live run with a dispatch bound to that agent id. A live run found this way is rebound only when the session has no run to open: the new session's file is written, `State.Session` is updated, and the history records the old and new ids. An agent of the session's own run, where the run is owned by another session and its history doesn't show a rebind away from the calling session, finishes the rebind the same way, so a rebind whose save failed is retried on the next hook. When the session is linked to several live runs, the agent's run is found as above and, if the session's file lists it and the same conditions hold, `State.Session` and the history are updated the same way, so a failed rebind is repaired there too; this repair does not call `bindSession`, so it leaves the session's set of runs and its setup file alone. A finished run, or one rebound away from the calling session, is left alone. If no run is found and the agent is spawning a stage role (a stage role in a live run's pipeline or any pipeline of the control plane or its extensions, and not a free role), the spawn is denied with a message that the agent's run can't be found; other spawns, and calls with no `agent_id`, pass as before. If the runs listing failed, a read-only role is denied too; the read-only exception below applies only when the unread files are a pipeline file, a bridge file or the control plane. When a pipeline file, a bridge file (other than a missing one) or the control plane cannot be read, so the roles cannot be told, a read-only role is let through with a system message naming the file and any other role is denied; read-only means the role is matched by agent name (frontmatter `name`, else file stem) across `<bridge>/.claude/agents/*.md`, with exactly one match and every file there readable and parseable, and the matching file has a plain one-line `tools:` listing only Read, Grep, Glob and Bash, so built-ins with no definition (Explore, Plan, general-purpose) stay denied.

SessionStart also tries to carry a binding over. It acts only on `source` `clear`, and assumes the payload has a `source` field at all; for every other source, or when the field is missing, `carryOverSession` returns without carrying or marking anything and the agent-based lookup remains. A cleared session has a new id and a transcript with no record of the old one, and no session-start code reads `sessionId` from a transcript, so the earlier session is found another way: every SessionStart records its session id in `.starship/sessions/<pid>.pid`, where `<pid>` is the `CLAUDE_PID` the hook receives, which Claude Code keeps across `/clear`; the previous value is read before it is overwritten. For `clear` to a different id, that previous value is the one prior session (there is one prior, not a list tried in order), and the task is carried to the new id even when no run is live. `startup` overwrites the record like every other source, so a reused pid can't link unrelated sessions. A record not touched for 30 days is swept with the stale session links. `CLAUDE_PID` is undocumented and must be all digits; when it is absent or not, nothing is recorded or carried for a `clear`. `ensign selftest` checks that SessionStart receives it but cannot perform a `/clear`. The live runs bound to the prior session are handed to the new session. This never fails SessionStart; a run that could not be moved is reported in the session's context (see the report rules below).

**Moved sessions.** On a SessionStart that carries (only `clear` does), `carryOverSession` records the prior session as moved, in `.starship/sessions/<id>.moved`, which holds the new id. This happens before any sequence is renamed and also when the new session already has a link file. Every SessionStart of an id removes that id's own marker, for any source, because an id can come back. A process that keeps the old `STARSHIP_SESSION` then can't quietly strand work on it: on a moved session `ensign sequence run|publish|do|release`, a plain `ensign run` and `ensign writes add` are refused with an error that names the new session, and nothing is added. Nothing redirects the call to the new session, because nothing maps a long-lived process to the current session. A dry run is still allowed, and work that continues an existing step (the next subtask group, a retry) is not refused. The sequence check is made again under the sequence lock. A marker that exists but can't be read refuses too; only a missing marker means the session has not moved. `ensign task open` on a moved session still prints the task but does not record it on the session, and says so. The marker is recorded only for the prior a carrying SessionStart finds, so a session is not marked when nothing links its old id to the new one (a `startup` into a new id, a `resume` or `compact`, which keep the id, a `clear` with no usable `CLAUDE_PID`, or a pid record already swept); no signal exists to mark from, and nothing stops a stale process there. A sequence left behind by a carry (its rename failed, or it stays on the earlier session) is not a moved session and has no command to re-own it: resuming the earlier session clears that session's marker, and its Stop hook drives the sequence again, or it can be halted from there. The report of a left-behind sequence names every left-behind session and reaches the user as well as the session agent: it is in the SessionStart context and in the `systemMessage` line, on all three reply paths including not-ready, and on a fourth: when the `CLAUDE_ENV_FILE` write fails, or `CLAUDE_ENV_FILE` is not set for a session with a session id (the failure reads "could not record the session id: CLAUDE_ENV_FILE is not set"), SessionStart replies with JSON and exits 0, like the others: `additionalContext` has the record failure, the carry failure if any and the hold lines, and `systemMessage` has a line with the failure plus the left-behind and hold text. Nothing goes to stderr, no heartbeat is written, and nothing later in the function runs. A run that could not be bound is told that a hook from one of its agents may move it, but nothing is sure to; a later session start can't. A sequence whose rename failed but that has no open work is reported in the context only, with no resume hint, because there is nothing to drive; a sequence that can't be read counts as open work. Every SessionStart, on every `source` and every reply path, also names each left-behind sequence that holds a code folder, in `additionalContext` as full lines and in the `systemMessage` line. A left-behind sequence is another session's `.sequence` with a `.moved` marker and open work. It holds a folder when a run of one of its open steps is live, approved, has a workspace and has that session as its owner (`State.Session`); a run rebound to another session is not named. Folders a run works in and read-only dependency folders both count. A sequence or run that can't be read gives a could-not-check line naming the session and never fails the start. Left-behind sequences stay exempt from gc (`sessionBusy`, `heldRuns`) with no age limit and nothing expires them; the notice is how the user learns of them and decides. A session's `.moved` is swept with its other per-session files after 30 days and never makes the session busy, but it stays as long as that session has an unfinished sequence, because the session is busy for its sequence, not for the marker.

These assumptions are checked against a real Claude Code binary, talking to a scripted local stand-in for the Messages API rather than a real model (see the isolation paragraph below), by the restart probe of `ensign selftest`, which runs a session whose agent makes a Bash call, then resumes that session with `claude -p --resume` and messages the agent by id. It checks that SessionStart carries `source` (`startup`, then `resume`), whether the resumed session keeps its id or its transcript keeps records stamped with the first session's `sessionId` (`restartTied` still reads `sessionId` from the transcript; session start does not), and that the agent keeps its `agent_id` and its transcript path across the restart. Claude Code's documentation implies that resume keeps the session id and transcript file but is silent on the rest, so the probe records what it observes. The conversations are scripted by the stand-in, so the probe does not depend on a session model's willingness to call SendMessage. The two agent checks (`agent_id` kept, transcript path kept) are inconclusive when the resume never started or when the resumed session failed. When the resume completed and no agent ran in the resumed session, both checks FAIL and the selftest exits non-zero, whatever the SendMessage evidence shows; that evidence only picks the reason printed. A SendMessage call counts as sent only when its input holds the first session's agent id and its tool_use id was not already in the first session's transcript before the resume started; a call that came back as an error still counts, because tool results are not read. The transcript-path check is also inconclusive when the agent ran under the first id and no stop was seen, and an agent that ran under another id is a FAIL. The SessionStart source check and the session-id check are inconclusive only when the resume never started (the first session ended no agent with an id or no session id, or it failed); a resume that was attempted and failed fails them. An inconclusive check is printed with its reason, is left out of the failed count and the total, and does not change the exit status, and "all harness checks passed" is not printed when any check is inconclusive; the selftest asks for another run. An interrupted selftest (SIGINT, SIGTERM or SIGHUP; `os.Interrupt` on Windows) kills the running session's process tree, starts no further probe, prints no check list, removes its temporary folders, then ends by that signal.

**Selftest isolation.** Each selftest run makes one temp root (`ensign-selftest-*` in the system temp folder) that holds the probe folders and an isolated `HOME` and `CLAUDE_CONFIG_DIR` (also `USERPROFILE`, `APPDATA`, `LOCALAPPDATA` and the `XDG_*` folders) (`isolatedClaudeEnv`, `probeHost`, `cmd/ensign/selftest_host.go`). `ANTHROPIC_BASE_URL` points at a local mock of the Messages API on 127.0.0.1 and `ANTHROPIC_API_KEY` is a dummy, so the selftest needs no account and never reaches a provider. The environment drops the variables that carry a credential or pick a provider (`ANTHROPIC_*`, `CLAUDE_CODE_USE_*`, `CLAUDE_CODE_OAUTH*`, `CLAUDE_CODE_SKIP_*`, `CLAUDE_CODE_API_KEY*`, `AWS_BEARER_TOKEN*`). Nothing is copied from the real config, and the selftest never reads, writes or removes anything under the real `~/.claude`, including its `projects/` record folders. The mock (`cmd/ensign/selftest_mock.go`) scripts each probe conversation, keyed by a `selftest-script: <name>` marker in the prompt. The probes keep `--permission-mode auto`: the environment sets `CLAUDE_CODE_AUTO_MODE_SERVER=0`, so Claude Code sends its own classifier requests as ordinary Messages requests, and the mock answers them `<severity>0</severity>`. The server-side review path and the verdicts of a real classifier are therefore not exercised. At the end the whole temp root is removed, retrying on transient errors, and a removal that fails prints a line and does not change the result. After each probe session its process group (Unix) or job object (Windows) is ended, so a background task cannot hold a probe folder open. SIGKILL leaves the temp root behind.

**Live settings check.** The live-settings probe has the scripted session copy a settings file that adds a Bash PreToolUse hook into `.claude/settings.local.json` mid-session, sleep, then run Bash again (`runLiveSettingsProbe`, `liveSettingsVerdict`). It passes when the new hook fired on the later call, and is inconclusive when the calls did not all run or the hook fired before the copy.

Observed on 2026-11-06 on Claude Code 2.1.319, logged in, with a SessionStart hook logging its payload: `--resume`, `--continue` and `/compact` kept `session_id` and the transcript file, and `/compact` run on a resume fired `resume` then `compact`; `/clear` gave a new `session_id` and a new file with no record of the old id. Live probes on 2.1.319, 2026-11-06: auto-compact (`PreCompact` trigger `auto`, then SessionStart `source` `compact`) kept `session_id` and the transcript file, seen on one route only, `-p` with `CLAUDE_AUTOCOMPACT_PCT_OVERRIDE`, not an interactive session; `PreCompact` with trigger `auto` alone doesn't prove a compaction, since on a two-message conversation it fired and nothing compacted. `--resume <id>` and `--continue` after a manual or automatic compact kept `session_id` and the file, with `source` `resume` and no foreign `sessionId` in the transcript. Older versions differ: on `--resume <id>`, read from the SessionStart payload of interactive runs with no prompt, 1.0.115, 1.0.128, 2.0.0, 2.0.15, 2.0.25, 2.0.26 and 2.0.27 gave a new id, and 2.0.28, 2.0.29, 2.0.30, 2.0.35 and 2.0.77 kept it. Prompted `-p` runs on 2.1.0 and 2.1.152 kept the id through resume, continue, compact and resume after compact; on 1.0.115 `-p --resume` gave a new id and a new transcript holding the history restamped with it. So `resume` changing the id ended between 2.0.27 and 2.0.28; the changelog doesn't mention it. Below 2.0.28 nothing is carried, and only the agent-first run lookup remains. Starship declares a minimum Claude Code version, 2.1.317 (`minClaudeVersion`), the lowest version `CLAUDE_PID` has been seen on; the reasons are the findings below: under 2.0.28 `--resume` gives a new id and nothing is carried, `CLAUDE_PID` is unset on 2.1.152 and older, `CLAUDE_ENV_FILE` is unset on 1.0.115. `ensign setup`, and `ensign init` on a bridge pinned to a release (a local control plane does not reach the check), print one warning when `claude --version` is below the minimum; a `claude` that is missing or whose version can't be read prints nothing, and nothing is refused. The selftest prints an `ok` or `warn` line for the version before its probes, `warn` also when the version can't be read; the line is not counted and does not change the exit status. The 2.0.27 to 2.0.28 boundary is an interactive result. `CLAUDE_PID` is unset on 2.1.152 and older and set on 2.1.319; `CLAUDE_ENV_FILE` is unset on 1.0.115 on all events. `CLAUDE_ENV_FILE` on 2.1.319 matched `session_id` in every firing of `-p` startup and of `-p --resume <id>` (21 prompted firings and 6 without a key, in a probe on 2026-11-07 with an isolated config folder and a local mock of the Messages API rather than a real model) and of an interactive `--resume` under a pty (8 of 8), but under a throwaway id on every firing of `-p --continue` with earlier history (39 prompted runs and 9 without a key), which is that route's normal behaviour, not an exception; with no earlier history `--continue` starts fresh (`startup`) and the path matches. A line written to the throwaway file did not reach the Bash tool; Bash got the lines from the last firing whose file sits under the real id. As `--continue` keeps the id, `STARSHIP_SESSION` was still correct in all 36 runs where Bash ran (3 more runs did not run Bash); it would be unset only if no earlier firing's file remains under that id. A line written for `-p --resume <id>` reached Bash in all 9 plain runs, so the restart probe's route is not affected. Under `--permission-mode auto` with the default `CLAUDE_CODE_AUTO_MODE_SERVER`, the mock can't serve the server-side safety check and Bash did not run, so for those runs the path match is established and delivery to Bash is not. Re-observed on 2026-11-07 on Claude Code 2.1.319, Linux, with an isolated config and the local mock, one run per step (evidence: `testdata/observations/2026-11-07-claude-2.1.319/SUMMARY.md` and `results.json`, with the raw records beside them): under a pty, interactive `--continue` kept the id, `CLAUDE_ENV_FILE` matched `session_id` and the line reached Bash, unlike `-p --continue`, which got a throwaway id; interactive `--resume <id>` matched and delivered to Bash. Under `--permission-mode auto` on the `CLAUDE_CODE_AUTO_MODE_SERVER=0` path only (the mock answering Claude Code's own classifier requests, as the selftest does), every route behaved as without it. `SessionStart` saw `CLAUDE_PID` on every firing of the probe; on 2.1.0 and 2.1.152 it matched only on startup and `compact`, and resume and continue had a throwaway id. The same day, 408 local transcripts (versions 2.1.153 to 2.1.319) held only their own `sessionId`, including 18 with a compact boundary and 38 with signs of a resume; those signs are only signs. Also that day, a SessionStart hook with stderr text, empty stdout and exit 2 showed the user `SessionStart:startup hook error`, the hook's path and the text; the session proceeded and the text did not reach the model, which agrees with the hooks reference (https://code.claude.com/docs/en/hooks, read 2026-11-06): "Shows stderr to user only". On 2.1.319 SessionStart JSON output, `additionalContext` to the model and `systemMessage` to the screen, took effect at exit 0, exit 2 and exit 1, and exit-2 stderr reached the screen as a hook error and no request; the reference says the JSON fields are still read at exit 2, and the changelog (2.1.199) says SessionStart exit-2 stderr was hidden before then. Starship therefore reports the env-file failure as JSON at exit 0, which the reference promises with no version caveat. The documentation also lists a `fork` source (`--fork-session`, `/fork`, `/branch`), where the new session gets a new id; starship does not carry a binding over for `fork`. A fork does not mark its parent moved. As observed on Claude Code 2.1.319 on 2026-11-06 with `claude -p --resume <id> --fork-session`, lines copied into a fork are restamped with the fork's own `sessionId`, the parent's id appears nowhere in the fork's file, and a plain resume of the fork keeps the fork's id and file; the probe ran not logged in, so the replies were synthetic. This is an observation, not a guarantee: the transcript format is internal to Claude Code.

### 5.6 Locks

Two invariants are fixed in code or instruction text rather than in configuration: the `go` approval gate and no agent attribution. No config field exists for either, so no layer can change them.
The `go` gate is enforced by the hooks: on UserPromptSubmit only a prompt that is exactly `go` (trimmed) approves (the `isGo` test in the UserPromptSubmit paths of `cmd/ensign/main.go`, `direct.go` and `writes.go`, `approveSequence` in `cmd/ensign/sequence.go`).
No agent attribution is instruction text and code: the session manual says never to add an agent attribution line, and ensign refuses one (§7, PreToolUse (Bash, attribution)) in a commit or pull request made through a starship session, on the bridge or in a task's workspace. Ensign never strips a line, it refuses; no Go code adds one. A git commit-msg hook installed into repositories is not part of this, so a commit made outside a session is not checked.
Pushing without approval is not locked: nothing in the resolver enforces it. The one check is the remote part of the PreToolUse Bash guard, which refuses a remote-changing command from a role whose definition has no `may.remote` (shipped: every role except the orchestrator and tester) (§7, `remoteChange`; it guards against accidents, not as a security boundary). For every other caller it rests on the session manual's instruction.
There is no unlock. If an invariant is wrong, it is changed in the control plane, for everyone.

---

## 6. Runs

### 6.1 Outcomes

| Run outcome | Meaning |
|---|---|
| `success` | compiles, tests pass, `@done` satisfied |
| `error` | the run stopped; a reason code set by the driver plus the agent's summary |
| `ask-user` | waiting on a decision; carries the question; resumable |

Reason codes come from whichever edge or budget ended the run (`blocked`,
`test-error`, `budget:coder-loop`, `budget:test`, `done-check`), so they are deterministic.
The driver adds its own:

| Code | When |
|---|---|
| `ensign` | an `ensign` error during the run (below) |
| `bad-report` | a stage agent failed to produce a valid report: its third refused stop or handback |
| `lead-stopped` | the lead kept trying to stop before the pipeline finished: its third charged refused stop or handback (a refusal that only tells the lead of a stage result it has not read is not charged, see §7) |
| `goal-not-met` | the lead recorded at the closing gate that the work item's goal is not met; the reason is the lead's why |
| `handler` | a `stage.before`, `stage.after`, `run.start` or `run.finish` handler, `@sync`, or a Perforce reconcile failed |
| `cancelled` | `ensign run stop` ended the run |
| `docs-scope` | the documentation stage changed files outside the `@docs` paths |

**The closing gate.** In a pipeline whose stage 0 is a lead, a `finish: success` transition, whether from a stage outcome or from an `on-exhausted` budget, does not end the run. It leaves the run non-terminal at the gate (`gate` in the state file, holding why the pipeline passed), and `ensign next` tells the lead to record its judgment: `ensign run finish --bridge <dir> --run <id> --goal met`, or `--goal not-met "<why>"`. `met` finishes the run as `success`; `not-met` finishes it as `error` with the code `goal-not-met` and the why as the reason, and needs a why. `ensign run finish` is refused unless the run is at the gate. Only then do the finishing steps run: the `@done` check, the `run.finish` events, the journal line, emptying `scratch/`, and a sequence's advance and publish.

**Agents left running.** When a run ends, the agents it started must end too. After `ensign run finish` makes the run terminal, its output lists the agent id of every dispatch that has an agent id, is not done and has no handback (the lead excluded) and tells the lead to stop each with `TaskStop` before handing back; with none open the output is unchanged. `ensign run stop` works out the open agents, the lead included, before it marks every dispatch done, and prints `These agents of the run may still be running: <ids>. Stop each with TaskStop this turn.` A free-role agent (an explorer and the like) creates no dispatch, so neither list names it, though ensign records the id of one the lead launched in the background (§7); the orchestrator role tells the lead to stop those itself before `run finish`, and the role carries `TaskStop` in its `tools:`. The Stop hook is the backstop (§7). It also tells the session about shell jobs: a background Bash command that one of the run's agents started and left running. Only the owning agent can stop its tasks, so neither the lead nor the session can stop such a job; the session is told which jobs still run, with the owning agent and run, so it can tell the user, and nothing is stopped. A pipeline with no lead (the curation and style-generation pipelines) finishes directly. `ensign run stop` finishes the run without the gate, and so does a stop during an advisory stage when the advisory outcome's transition finishes the run; otherwise that stop cancels the run.

**A failing hook is an immediate failure:** the run ends as
`error: ensign` with `ensign`'s message, and the hook's action is blocked (exit 2), except that a Stop already being forced to continue is let through. A failing `ensign` command that Claude runs from the shell, such as a refused dispatch, a refused `ensign next`, or `ensign run-stage` reporting a dead command, does not by itself end the run: it is an error the lead reads and acts on. Either way the failure is never
retried in a loop and never worked around — no falling back to raw `git`, no dispatching
without the driver. The fix is to `ensign` or its configuration, then a new run or
`ensign resume`.
Handlers attach to `run.finish:error`; filtering by code is not supported until a real
case needs it.

`ask-user` is resumable because a run's state lives in files, not in an agent's context:
`ensign resume --answer <text> [--budget <name>=<n>] [--run <id>]` dispatches a fresh lead against the same state, with the user's answer and any budget change recorded there. When the question came from an exhausted budget and no `--budget` is given, the resume adds 1 to that budget.

### 6.2 Stage reports

Every dispatched agent hands back a report block as the `message` of its
`SubagentHandback` call (§7), and the report is that message, not its closing text:

````
```starship-report
outcome: findings
summary: two off-by-one errors in range clamping
files: [src/range.go]
```
````

Each line is `key: value`, split at the first colon, so a summary may contain colons. When a message holds several report blocks, the last one is the report. The driver rejects a
report whose `outcome` is missing or not among the stage's declared outcomes, and blocks
the agent with the valid outcomes listed: a handback is denied at the call, so the agent
can resend it; a final message with no handback is blocked at its stop. A stop with no
handback and nothing of the agent's own still running is rejected the same way. Stages may
require further fields (the `code` stage requires `files` when `git-catalog` is enabled; the `docs` stage requires `files` and `checked`; `files` is required only for the outcomes `compiled`, `broken` and `updated`). A `checked` line lists the code the stage read, may repeat, and is required unless the outcome is `blocked`; the driver checks only that one is present and non-empty, not what it says.

Agents never have to be taught the format by a role file: the driver appends the report
instructions, with that stage's outcomes, to every dispatch (§7).

### 6.3 Creating a run: the resolver and the snapshot

`ensign run <task> [--sync] [--start <stage>]` creates a run. A pipeline run without a task takes `--pipeline <name> [--project <p>]`; the other flags (`--location`, `--subtask`, `--sides`, `--dependency`, `--rebuild`, `--document`, `--stale-branch`, `--dry-run`) are listed in the command table (§14a). A run's id is `<yyyymmdd-hhmmss>-<project>-<task>` (`-<project>-<pipeline>` for a pipeline run), with `-2`, `-3` appended on a collision.

1. **Merges** the pinned control plane → bridge → project → task, plus every extension they
   enable, applying each layer's ops in order and recording every field's source.
2. **Validates**: every required binding defined for this platform (or declared
   not-applicable), every brief, skill and dimension present, no nested lead. Any failure stops with the reason.
3. **Writes a frozen snapshot** and an initial state. Hooks
   read only the snapshot, so editing config mid-run changes nothing for that run.
4. **Prints a summary** — stages, budgets, bindings resolved to commands, skills per
   role, overrides — which Claude puts in the plan it shows.

With the github-pr extension, a run whose work folder has uncommitted changes is refused at this point (a retry is exempt), and again at `go`; that check belongs to github-pr's `@branch` handling, not to the generic resolver, and the refusal text is under `@branch` above.

The run then waits for `go`. Until then the hooks refuse its lead dispatch.

```
<bridge>/.starship/
  sessions/<session-id>      the run that session owns
  sessions/<pid>.pid         the id of the session last started under that CLAUDE_PID
  sessions/<pid>.connectors  the connector parts of the settings and roles that claude process started with
  sessions/<session-id>.bgtasks  the background commands free-role agents launched or stopped (§7, PostToolUse)
  runs/<run-id>/             <yyyymmdd-hhmmss>-<project>-<task>, allocated exclusively
    pipeline.json            the snapshot: resolved pipeline with sources, bindings,
                             workspace, work item, and every brief the run can use
    state.json               written only by the driver
    skills/<name>.md         the full text of each on-demand skill, written when the run is created
    reports/<dispatch>.md    each stage's report: the agent's handback, else its final message; ensign writes a plain stage's report itself
    reports/<dispatch>.notices-<i>   notices a plain stage's commands appended for side i (the cross-location test is the last index)
    reports/<dispatch>.log   the output of a plain stage's commands, or of a tester stage's pre-build
    reports/evidence/        made with the run and kept after it ends; the lead and stage agents may write here and nowhere else in reports/
    scratch/                 the run's working folder, emptied when it finishes
    lock
    dispatch-<id>.lock       held while a plain stage's dispatch runs
```

Briefs are frozen into the snapshot along with the pipeline, so editing a brief mid-run
doesn't change what later stages of that run are told.

`ensign next` prints a line once an agent stage has finished, with its outcome and the path of each saved report in `reports/` (one per branch of the latest round of a parallel stage), as the fallback for a lead whose report did not reach it. It prints nothing of this while a branch is running or undispatched, or when no report file was written.

`ensign run <task> --dry-run` does steps 1, 2 and 4 and stops: it shows what the run
would be, with the source of every field, and creates nothing:

```
    review   reviewer        parallel over [correctness tests]
             from control-plane:pipelines/coding.yaml:20; dimensions append by project:projects/supernova/project.yaml:8
               findings  → goto code
               clean     → next
budgets
  test   1   from task:projects/supernova/tasks/auth-refactor/task.md:7
bindings
  @build    ./build.sh   from project:projects/supernova/project.yaml:2
rules
  Never touch the vault.   from extension:house:3
```

The summary ends with the `bindings` section and, when there are any rules, a `rules` section; a rule's source is `extension:<name>:<line>` for an extension's rule (for example `extension:house:3`), and a location's is `location:<path>#<location>:<line>`.

The creation line prints the pipeline's sha. A config change mid-run does not
affect that run.

#### Sequences

A sequence is an ordered list of steps in one session that the user approves with a single `go`; the session then works through it unattended. A step is a `run` (a run created queued: it belongs to the session but is not bound to it, replaces no waiting run, and does not count as a live run), a `publish` (the publish operation an extension declares, `ensign github-pr merge` for github-pr, carried out in process), a `do` (an instruction the session carries out and reports with `ensign sequence done`) or a `release` (`ensign sequence release <project> <version>`: the project's `@release` binding (resolved through the usual layers), run with `VERSION` set; the project must have one, and the version is fixed when the step is added). A release step takes `--location <name>`: its `@release` is the project's overridden by that location's and it runs in that location's folder; without the flag the project's only location is used, with several the step is refused, a project with no locations refuses the flag, and the name is validated when the step is added. Steps are kept in `sessions/<session-id>.sequence`, changed under its lock. A step added after `go` goes into a new sequence that needs its own `go`. Several sequences can wait for go at once, and each `go` approves only the first of them in queue order; its reply names the others still waiting, each needing its own `go`. When the sequence it approves follows one in progress, the reply says it starts if that one ends clean and goes back to needing `go` if that one halts or ends with a failed or skipped step.

After `go`, and each time a run ends, `ensign sequence done|fail` is called or a paused run resumes, the next pending step starts: a run is bound, approved and handed to the session like a plain `go`; a publish is carried out at once. A run's finish advances its sequence once; a run that was resumed and finishes again advances again. A run step waits for a landing under way in its folder as it waits for a live run there, retried by the same advances, and the Stop hook holds the turn for it the same limited number of times. Only one step is under way at a time, and the Stop hook holds the turn open (three times per step) while a run's lead has not been dispatched or a `do` or `release` step is active. A `do` step does not hold it while the session has a background task in flight (the Stop input's `background_tasks` is not empty). A release is never run inside a hook: when it is next the step goes active and the Stop hook tells the session to start `ensign sequence release-run <seq>.<step>` as a background command; the step is marked started, so the hook stops holding the turn, and the command's completion wakes the session. A release that fails is a plain failure (`stop` halts; `keep-going` also skips the later run and publish steps of that project and its tasks), and release steps cannot be retried. A sequence never releases after one of its steps has failed: in `keep-going` mode any failed step (run, publish, `do` or release) cancels every later pending release step of its own sequence, whatever project it names, with the reason `step X.Y failed` (so a release after a failed release ends `cancelled`, not `skipped`); release steps of later sequences are untouched. On a failure the default mode `stop` halts the sequence and cancels the rest; `keep-going` skips the later non-release steps of the same task and carries on with the others. In stop mode, when a run step's run fails, the step waits (status `decide`) and the Stop hook holds the turn once per failed attempt, since the session has then been told, and again in the continuing session if the sequence moves to it: every failed attempt waits, with no cap on retries, and the session takes it to the user, never retrying on its own, offering exactly retry, skip and halt in that order. The message to the user is a full brief every time (`decideBriefText`): what failed and why in plain words, the state of the work, what each of retry, skip and halt would do, and every decision a retry needs with each option spelled out and a recommendation, never referring to an option by letter or to an earlier message. This applies to run steps; a failed release is a plain failure and can't be retried. Retry is `ensign sequence retry <seq>.<step> --diagnosis <why> --state <what is left>` (when the retry fails after creating its runs, or when advancing the sequence fails, those runs are withdrawn); halt is `ensign sequence accept <seq>.<step>`, which applies the failure rules above; skip is `ensign sequence skip <seq>.<step>` (refused once the sequence is halted or for a step that is not waiting): the step ends as failed with its reason prefixed `skipped by the user`, the pending publish steps of its task and every later pending release step of its sequence (reason `step X.Y was skipped`) are cancelled, the sequence is not halted and the next step starts. Before the choice the offer says skip will cancel those release steps and the skip output says it did. Skip lists `do` steps naming the task and run steps of the same task as possibly affected, in its own sequence and in every later sequence that is not closed or halted (approved or not), and the release steps of later sequences, where it also lists the task's pending publish steps, since skip cancels only its own sequence's publish and release steps. Run steps of other tasks aren't flagged because each starts from master; the offer and the skip output instead read the folders of the failed runs and name their branch and changed paths (or that they are clean), since a later run in a folder with uncommitted changes won't start until they are committed or stashed. A publish step that comes after a skipped run step of its task, in any sequence, is cancelled when reached unless a later run of that task in that location passed after the skip (a plain `ensign run` counts; a skip recorded before the step stored its time always stands); this is checked in the sequence because a stale `.tested` marker can still match the branch head (the merge also refuses when a run of the task in that location failed after its last pass). A sequence that closes with skipped steps says so (`finished with a skipped step`); when a skip cancelled release steps, a separate queued report names them (matched by the exact reason `step X.Y was skipped` against the sequence's own skipped steps). In keep-going mode a failed run step never waits: reconcile ends it `failed` at once (the run's reason unchanged, `SkippedAt` set so a later sequence's publish of the task is cancelled; every failed run step of a keep-going sequence gets it, set where the failure is recorded, so a lost run, a run that failed to start and a real failure in an already halted keep-going sequence carry it too, while a stop-mode step that is lost or fails to start gets none), the failure rules skip the task's later steps, and `accept`, `skip` and `retry` are refused as the step is not waiting for a decision; a step already in `decide` from an older file is ended the same way. When a keep-going sequence that is not halted closes with a failed, skipped or cancelled step, it says `finished with N failed step(s)` and stores one report (every failed step with why, each failed run's reason, the steps skipped because of it and the release steps cancelled because of it grouped under it, each step listed once, the folder state of the failed runs, an instruction to relay it and not retry). The report is one-shot text in the sequence file (`report`): a publish's outcome, led by the `Step X/Y` it had before it ran and before a failure cancelled later steps (stored on the step), is appended to it when the publish ran in stop mode or succeeded, and the close of a keep-going sequence appends its failure report (which lists a keep-going failed publish once, with that position). The Stop hook delivers the pending report once, in the todo block if one goes out, else alone, and Stop notes leave such a sequence's failures to it; the next prompt that reaches the session as context (not a session word such as `help`) delivers and clears it too, looking without the lock first because a publish holds the lock. A caller that discards the advance text (a run's finish, a CLI command) therefore loses nothing. A stop-mode halted sequence gets no failure report. A keep-going sequence halted by hand with a failed step gets one at close, with folder lines; it is then the only deliverer of that sequence's failed and cancelled publish lines, once, and gives a publish's whole reason (the `<label> halted: <reason>` line still goes to the `halt` command's output). A keep-going sequence halted with nothing failed gets no failure report, and its cancelled publishes are queued at close. A later group of a subtask step does not run after a skip, as after an accept. A retry queues a new run of the same task with the task's current Goal and Scope, the first run's project rules and a `## Current state` section, on the same task branch with its uncommitted changes kept, and starts it through the sequence's approval; a step can be retried any number of times, each attempt waiting for the user, and only run steps can be retried. `ensign sequence halt` cancels what has not started and any step waiting for a decision. A plain `ensign run` is refused while a sequence has unfinished steps (while only a returned or other unapproved sequence is waiting, the refusal says it waits for `go` again and offers `ensign sequence run`, `go` or `ensign sequence halt`); a plain run waiting for `go` when the first step is added becomes the first step. `ensign sequence halt` leaves a run whose lead is running, and `ensign run stop <run>` ends such a run of the caller's own session at once (error, `cancelled: ...`), so the step ends cancelled after a halt, and without one waits for a decision in stop mode and ends failed at once in keep-going mode.

A run that could not be retired under a step that is cancelled or skipped (a halt, or the cascade after a failure) stays pending: the failure is stored on the step (`retire_note`, the tail of its reason, replaced by each new failure so the reason never grows) and queued in the sequence's report, since a hook's stderr never reaches the session. Every advance (right after reconcile, before the sequence loop, in closed sequences too) and every SessionStart retries it: for each such step's run that is `pending` on disk (read without its lock; an approved run may have a lead, so it is never touched), it is retired under its lock; success clears the note and queues one line, a note whose step has no stranded run left (the run was retired by a write that then failed, its folder is gone, or it was approved) is cleared with one line saying so, failure updates the note and queues a line unless the report has it. The Stop hook's pass queues only a success, so a failure that persists can't hold every Stop. SessionStart peeks without the lock and takes it only when a run is stranded, so a normal start never waits for a publish; its lines go straight into the session's context. A failed advance in a run's finish hook is likewise queued in the report of the sequence holding the run (else the last one), and only if that fails too does it reach the user as a `systemMessage`. A failed move of a sequence (retried for 2 seconds through `renameRetry`) is reported to the session and not retried later. `carrySequence` renames the file under both sessions' sequence locks (`renameSequenceLocked`), the old session's first and the new session's second, so a holder on the old session can't save the old file back after the move and leave the new session's copy without its update, and a writer that creates the new session's file can't be overwritten by the rename; the exists checks are repeated with both locks held, and both are released straight after the rename, before anything else is taken, and no run lock is taken under them. The wait for both locks together is bounded by `carryLockWait` (5 seconds per call), because a publish command runs under that lock and SessionStart must not wait on it without a limit; if either lock is still held then, nothing moves, the sequence stays on the earlier session, the error says which session's sequence lock is held, and it is reported and not retried like a failed rename. If the save of the moved file fails, the runs of its open steps are still rebound, and the failure (`rebindSequenceNotSaved`) is queued on the new session's sequence for its next prompt; if the queue fails too, it is returned for SessionStart to report, and starship does not retry. A finishing hook keyed on the old session between the rename and the rebind finds no file and advances nothing, without an error and without recreating the old file; the advance is not lost, because the next Stop on the new session, or a sequence command that reconciles, picks up the finished run by its id. A process that keeps the old `STARSHIP_SESSION` after a move can't add a sequence step: the session is marked moved and the command is refused (see Moved sessions in section 5.5). A prior's unfinished sequence that a carry leaves on the earlier id is not moved but is reported in the SessionStart context (`strandedSequence`): when the new session already has a sequence, when the carry stops at a carried run or at a `sessionRuns` read failure, and when the new session has a link file so nothing is carried. A finished sequence is not reported; one that can't be read is. It is reported again at each later carrying SessionStart while it stays open. Readers that take no lock are not covered by this lock; on Windows a reader's open handle is covered by the rename's 2-second retry. A run that `carrySequence` or `carryOverSession` could not move is reported too, once per carry across prior sessions (a run whose folder is gone is skipped silently), and stays on the earlier session; `reportRebindFailures` words it by case. A queued run that could not be opened (`carrySequence`) is not retried. A failed save in `carryOverSession` leaves the new session's file listing the run, and the next hook from one of its agents can finish the move. A failed open or bind in `carryOverSession` may be moved by a later session start or an agent's hook, but nothing is sure to. The queued report carries these when the session has a sequence, else the SessionStart context does; when SessionStart returns not ready it keeps them in its context, and when the `CLAUDE_ENV_FILE` write fails it puts them in its JSON reply, which reaches the model and the user. A publish shell command runs under the session's sequence lock with `STARSHIP_SEQUENCE_LOCK_HELD=<session>`; `withSeq` for that session fails at once with that explanation instead of waiting out the handler timeout, and lock-free reads are unaffected.

A sequence has a number and may have a name, set with `--name` on the step that starts it and shown beside the number; the number stays its identity. Steps are numbered from 1 within their sequence and named `<seq>.<step>` outside that sequence's own listing; a command takes a plain `<step>` only while one sequence is open (not finished, and either approved or waiting for `go`). A sequence file written when steps were numbered across the session is renumbered on read. A sequence that closes halted, or with a step of status `failed` or `skipped`, in stop or keep-going mode, returns every later sequence that is approved, not closed and not halted to not approved (`returnQueued`, called where `advanceParts` closes the sequence); the returned sequences' steps are not touched and nothing is cancelled, and a clean close resets nothing, so the next approved sequence still starts in the same advance. A halt, by hand or from a stop-mode failure or `accept`, is covered too, and the reset happens at the close, so with a run still active it happens when that run ends. A queued approved sequence with nothing unfinished is closed at the reset instead of returned and is not named in the report. A returned sequence carries a persisted reason (`returned`), shown in the listing as `returned because <sequence> <why>`, and cleared by `go`. The closing sequence's one-shot report gets one line naming the returned sequences and why (`was halted`, `ended with a failed step`, or `ended with a skipped step`, where skipped means the user's `skip`; a keep-going run failure reads as failed), delivered once by whichever of the Stop hook, the next prompt or the `go` reply takes it. The sequence being built (`openSeq`) is the newest one when it is not approved, not halted and not returned, so a step added while the newest is a returned sequence starts a new sequence, and `mode`, `--name` and `discard` work on the sequence being built, not on a returned one. The listing shows every waiting sequence, with `type go to approve the sequence` only on the one `go` approves next, and connector writes count any waiting sequence as waiting for `go`. `drop <seq>.<step>` works on a returned sequence like on an approved one, and a returned sequence left with nothing unfinished is closed; `halt` with no approved unfinished sequence halts the first waiting one, which then closes.

A publish step lands every location the runs of the nearest preceding run step of the same task worked in, across all its groups and not only the last, plus any locations a failed publish of the task left unlanded (`publishTargets`). Each location goes through the checks a single publish makes (tested marker, no later failed run, base not moved), which `ensign github-pr merge` makes; a custom publish command is only run through a shell and gets none of those from starship, but it gets the folder checks of a landing: it waits while a run of its task is live (`taskRunning`) and while any approved live run works in or reads the folder, a folder inside it or a folder around it (`noRunHolds`). A publish holds the task's publish lock (`.starship/tasks/<project>--<task>.publish.lock`) for its whole length and doesn't wait for it: a second publish of the task, from another session or a direct `ensign github-pr merge`, is refused with `a publish of <task> is already under way` and leaves the `.publish` record alone; in a sequence's publish step that refusal is a wait (see below). A custom publish command runs with `STARSHIP_PUBLISH_LOCK_HELD=<task>`, so an `ensign github-pr merge` it runs for that task as a child doesn't refuse itself. The publish command is chosen once, when the step is added, which is enough because a location layer doesn't accept `use:`, so extensions can't differ by location. Locations land in dependency order, a dependency before what depends on it, including through a location that is not itself a target; unrelated locations keep the order of their first runs. Locations that share a folder land once, through the one with the latest run; a location left over from an earlier publish ranks below the current run step's. The publish stops at the first failure and leaves the rest unpublished. With several targets the step's reason says on its first line which locations landed, which were never tried and which failed, with the error last. What is left is kept in a task-level `.publish` state file under `.starship/tasks`, written before the first landing when there is more than one target or a record already exists, shrunk as each location lands, and removed when nothing is left; a successful direct `ensign github-pr merge` removes its location from it too, and with it every same-folder peer listed there, even when the landed location isn't listed (`dropLandedFromRecord`); a location with no recorded folder on this machine isn't a peer. A successful landing through `ensign github-pr merge` also removes the `.tested` of any other location of the task that works in the same folder, unless another task whose name encodes to the same record names keeps records (the guard `close` uses, `peerKeepsRecords`), in which case the task's own-location `.tested`, the same-folder markers and the landed entry in the `.publish` record are all left alone and gc removes them once every task sharing the names is closed; a location with no recorded folder keeps its marker. Run-side writers and removers of a `.tested` marker (`githubReady`, `githubBranch`, the hooks) deliberately take no publish lock, because a refusal there would break a run's finish, and marker writes are atomic (`writeFileAtomic`). A landing is a direct `ensign github-pr merge` or one location of a publish step, built-in or custom command; `pull-request` is not a landing and takes no lock of any kind, and `update` is not a landing and takes no landing lock, but its own (below). A landing holds a shared flock on `.starship/landings/<sha256 of the normalised folder>.lock`, one per code folder, taken under `folders.lock` before `tested()` and held for that location's landing (`lockLanding`). It is shared on purpose: two landings in a folder, including a custom command's child `ensign github-pr merge`, don't refuse each other, and no environment variable is needed for it. Every run start (`ensign run`, `go`, `ensign resume` and a sequence's run step) probes that lock with an exclusive try inside `folderHolder`, for every folder the run works in or reads, under `folders.lock` and after the live-run comparison, and is refused with `a landing is under way in the code folder <folder>; start this once it has finished`. Nothing queues: `go` leaves the run pending. Because the landing lock comes before `tested()`, a run approved earlier is seen by its live-run check and a later one is refused, so a run cannot overlap a landing; `tested()` itself stays per task, and `pull-request` uses it unchanged, so the folder check is the landing's alone. After `tested()` a landing is refused while an approved live run holds the folder (works in it, as a side, or reads it as a dependency) and is not on its own branch there (`noRunOffBranch`, `runsHolding`). A holder counts as on its own branch only when its workspace is that folder, the folder is on the run's task branch, and that branch is not the one being landed: branch names drop the project, so a same-named task of another project on the landed branch is refused. Unapproved and queued runs don't refuse a landing, because they can't start during it. Folders are held by containment: a run is held by another run in the same, an enclosing or a nested folder (`foldersOverlap`, `folderHolder`), by a landing or update in its folder, a folder around it or a folder inside it (`landingInside`), whether it works there or only reads, and a landing or update is held by such runs (`runsHolding`). A refusal in a publish step because something is busy waits rather than failing, as a run step does (`busyError`, `advanceParts`): an update under way, the landing lock held, the publish lock held, a live run of the task, a run off its branch, or a run holding the folder. The step stays pending with a `waiting: ...` reason and is retried as the sequence advances, and the Stop hook holds the turn a few times for it (`waitingText`, `sequenceStop`). Any other refusal still fails the step and the publish has to be rerun. A multi-location publish that waits partway keeps what landed in the step (`Landed`) and, when it resumes, lands only the locations still listed in its publish record; its text names what landed, where it is waiting (`waiting at <location>`) and what is `not yet tried` (`publishFailure`). A publish lock is taken before `folders.lock`, as a run's lock is. Landing lock files are never removed, because unlinking a flock file can give two holders; there is one per folder ever landed in or probed. What a landing can still meet is a plain `git commit` in the folder. It can't come from a run's coder: a live run of the task refuses the landing, none can start during it, and an approved live run of another task holding the folder either refuses the landing or is on its own branch. A hand commit on the task branch after `tested()` isn't landed, because the publisher pushes the sha `tested()` returned; `leaveLandedBranch` then deletes the branch with `git branch -D`, leaving that commit in the reflog only. A dirty tree makes the switch fail, leaving the branch. A plain publish of a single location keeps its text and writes no state file. A failed publish step is not retried in place (`sequence retry` still refuses it): a later retry is a new `ensign sequence publish`, which can come from another session. With no preceding run step it lands only what is left, and with a run step it lands that step's locations plus what is left. A skipped run step cancels a publish when any of its locations, earlier groups included, is among the publish's targets.

`ensign github-pr update` takes an exclusive update lock on `.starship/updates/<sha256 of the normalised folder>.lock`, one per code folder and separate from the landing lock, under `folders.lock` before it checks for live runs (`lockUpdate`). Update and landing refuse each other in a folder: a landing is refused with `an update is under way in the code folder <folder>; wait for it to finish`, and an update with `a landing is under way in the code folder <folder>; wait for it to finish` or, for a second update, `an update is already under way ...`. Update lock files are never removed, for the reason landing lock files aren't. Run start and a sequence's run step are refused while an update is under way, as with a landing (`folderHolder`, `folderBusyError`), and a sequence's run step and publish step wait; direct edits in or around the folder are refused too (`landingAround`). Once the branch is behind its base, update refuses any approved live run holding the folder, even one on its own branch, because the rebase checks the task branch out whichever branch the folder is on; a branch that is up to date still answers without refusing.

A step names a task, never a subtask (`ensign sequence run` refuses `--subtask`). For a task with subtasks the step's run is the next pending subtask; when it succeeds and subtasks remain pending the step queues a run of the next one (in that subtask's location) and starts it like any run step, and the step is done when none remain. A retry reruns the same subtask, and each subtask starts over with no retries.

### 6.4 State file

```json
{
  "run": "20261029-141649-supernova-auth-refactor",
  "status": "running",
  "approved": true,
  "tasks": { "bq81f3": "a5ba254c…" },
  "task_files": { "bq81f3": "/tmp/claude-1000/…/tasks/bq81f3.output" },
  "spent": { "coder-loop": 1, "test": 1 },
  "scopes": {
    "":    { "stage": "run" },
    "run": { "stage": "review", "branches": { "correctness": "d8", "tests": "d9" } }
  },
  "dispatches": [
    { "id": "d7", "stage": "code", "scope": "run", "role": "coder",
      "agent_id": "a5ba254c…", "done": true, "outcome": "compiled", "summary": "…" },
    // "handback" holds the agent's SubagentHandback message until its report is accepted
    { "id": "d8", "stage": "review", "scope": "run", "dim": "correctness", "role": "reviewer", "done": false }
  ],
  "history": [
    { "kind": "outcome", "stage": "test", "detail": "fail → goto code, spend test, reset coder-loop" },
    { "kind": "enter",   "stage": "code", "detail": "coder-loop 1/3, test 1/3" }
  ]
}
```

Besides these, the state file holds `agents_told` (the agent ids the session was told to stop after the run ended, §7), `shells` (the ids in `tasks` that are background Bash commands, not background agents) and `tasks_told` (the shell task ids the session was told still ran after the run ended, §7), `ended_turn_after_end` on a dispatch (set on the lead when its turn ended after the run became terminal, so with no handback it stopped without reporting), `reason` (the reason code and the agent's summary of an `error`, or the question of an `ask-user`), `finished` (the end-of-run steps have run), `sequence` (the run is a step of its session's sequence), and more that the driver keeps for itself; its `history` kinds include `empty`, `gate`, `note`, `report`, `resumed` and `journal` beside those shown. It also holds `gate` (why a passing pipeline is waiting at the closing gate, §6.1; empty otherwise), `clock` (a counter that orders events within the run: it counts up as stage reports are recorded and as the lead calls `ensign next` or `ensign run finish`; timestamps are not used for ordering), `lead_seq` (the clock at each lead scope's latest such call), `finished_seq` on a dispatch (the clock when its report was recorded) and `carried` (the files a retry carried over).

A **scope** is the list of stages one dispatcher works through: `""` is the session, and
each lead's id is the scope of the stages it dispatches. The history records every
dispatch, refusal, report, outcome, stage entry and block, so a run can be read back
afterwards exactly as it happened.

---

## 7. The hook driver

One binary, `ensign hook <event>`, called from harness hooks and git hooks. Outside a bridge every event is a no-op, except that the attribution guard on `Bash` (below) still runs. The role checks (below) need the bridge, so there is no outside-a-bridge case for them: a call outside one has no role definition to read. Most invocations take a file lock on the run; these never do: `SessionStart`, `Stop`, `UserPromptSubmit` when the prompt is anything but `go`, `PreToolUse` for any tool but `Agent`, `Task`, `SubagentHandback` and, for an agent rather than the session, `Edit`, `Write` and `NotebookEdit` (which open the run, and so lock it, to find the agent's folders), `Bash` (whose checks read run state without the lock), and `PostToolUse` for a call that launched no background task. Only a prompt of exactly `go` opens a run, so `help`, `help <topic>` and `status` never wait behind a holder.

**PreToolUse (every tool)**

The matcher is `.*`, so the hook fires for every tool call (SessionStart upgrades a settings file that carries the older narrow list, `Agent|Task|Edit|Write|NotebookEdit|SubagentHandback|Bash`, to it). For a call with a non-empty `agent_id`, a lead or a stage agent, other than `SubagentHandback`, `cmdHook` first checks whether the agent belongs to a finished run (`finishedRunRefusal`): the run the agent is bound to among its session's runs, else the run its transcript's tag names. If that run is over, the call is denied with a text naming the run and its status and telling the agent to stop and end its turn with a short message. The session's current run does not matter, so a stale agent is stopped even after the session has moved on to a retry. The state is read without the run lock. The lead's `SubagentHandback` is exempt, so it can end, and so is a `TaskStop` call by any agent of the run (`finishedRunRefusal` lets it through), which is how the lead stops the agents `ensign run finish` lists and how the others stop their own background commands before handing back; the main session (no `agent_id`) is unaffected.

**PreToolUse (role capabilities)**

A starship role declares what it may do in one `may:` block in its frontmatter (`cmd/ensign/capabilities.go`, `parseCapabilities`). The keys are `tools` (a list of tool names; `Agent` and `Task` count as one tool), `background` (true or false), `agents` (a list), `edit` (a list of folder kinds), `remote` (true or false), `p4` (a list of p4 depot or server commands, `p4DepotCommands`; an unknown entry is refused when the role loads, and `submit` is allowed only through this list, never through `remote`) and `connectors` (true or false). Every key is optional and an absent key means denied, so a role with no `may:` block may do nothing the hooks check. An unknown key, an unknown `edit` kind (`editKinds`: `code`, `docs`, `run`, `secretary`, `reader`) and a value of the wrong type are refused, naming the file and key. `ensign link` reads the block of every role it installs (`generatedFiles`) and fails on an invalid one with that error; a role file whose frontmatter can't be read at all is left to the hook. Each shipped role declares only what it needs. `background` is true for the coder, orchestrator, style-reviewer and tester. `remote` is true for the orchestrator (it runs `ensign run-stage` and `ensign run finish`, which the remote guard classifies) and the tester (it runs the project's bindings verbatim, which may change a remote). `connectors` is true for the reader alone. `edit` is `[code, run]` for the coder and style-reviewer, `[docs, run]` for the documentation role, `[reader, run]` for the reader and `[secretary]` for the secretary; every other shipped role has none. No shipped role has a `p4` list, so the orchestrator and tester, which have `remote`, can't submit; a bridge extension role, new or replacing a shipped one, may declare `p4` and the guard honours it. `agents` is `[stages, others]` for the orchestrator alone. The explorer, reviewer and documentation roles have Bash for inspection only, in the foreground, so they have no `background` and no `TaskStop`.

At hook time (`hookRoleCapabilities`, `roleCapabilities`) a call with an `agent_id` whose `agent_type` is the frontmatter `name` of a file in the bridge's `.claude/agents` is held to that file's `may:` block. A definition that can't be read or parsed, or two files that define the same role, deny every call of that agent, with a text saying so (`roleDefinitionRefusal`). The session (no `agent_id`) and an agent type with no file there, such as one of Claude Code's built-in agents, are not held to a block and keep the behaviour they had. The check runs in `cmdHook` right after the finished-run check, so it comes before the attribution, remote, Perforce, connector, edit and Agent checks, and it needs a readable bridge.

`toolRefusal` denies any tool not in `may.tools`, the shell included. `SubagentHandback` and `ToolSearch` (`harnessTools`) are always allowed, since Claude Code gives them to every agent. A connector tool (`isConnectorTool`: `mcp__*`, `ListMcpResourcesTool`, `ReadMcpResourceTool`) needs `connectors: true` and is then judged by the `connectors:` rules in `bridge.yaml` as before (below). A Bash call with `run_in_background: true` needs `background: true`; otherwise it is denied and the agent is told to run it in the foreground.

For a call to `Agent` or `Task`, `agentRefusal` requires the `subagent_type` to be covered by `may.agents`, whose entries are `stages` (a stage role of the agent's run, `hasStageRole`), `free` (a free role of the run), `others` (any type that is not a stage role, an empty one included; with no run found, "stage role" is judged over the whole bridge by `stageRoleAnywhere`) or a literal role name. Where the run can't be found `stages` and `free` cover nothing. The stage-order, free-role and lead rules of the Agent tool section below apply after this check. The shipped orchestrator declares `[stages, others]`.

**What the role text holds.** A role's definition is the whole of what an agent in that role may do: a brief can narrow it, never widen it. The hooks deny what they can check reliably from `may:`; what they can't check, such as what a shell command does, is stated in the role text. Every shipped role (`roles/*.md`) carries one rule for it: "A brief can narrow this role, never widen it", and a grant in a brief beyond what the role allows (a tool, a command, an action it says it doesn't do) is ignored, the agent proceeds within its role and names the ignored grant in its report. `TestEveryRoleRefusesWideningGrants` (`cmd/ensign/roles_test.go`) globs `roles/*.md`, so a new shipped role must carry the rule. The orchestrator's role never writes a brief that grants a stage more than its role allows, and sends questions about tests (running one, narrowing the run, whether something passes) to the tester stage, not the coder. The coder's "you do not run tests" covers more than the suite: it does not probe a test script (for example with `-h` or `--help`) and does not start a test, a test script or anything that may run one in the background. Background shells stay available to the coder (`may.background`) for the long commands its `## Waiting` section covers, such as a long compile.

**PreToolUse (Bash)**

The matcher covers `Bash`. After the finished-run check, the attribution guard below runs for every caller, then a call from a starship role whose `may:` block has no `remote` (shipped: every role except the orchestrator and tester) has its command classified and is denied if it changes a remote. Every other caller, the session included, skips that and reach only the Perforce guard below, which reads the agent's run only when the command names `p4`; a missing or non-string `command` passes. Refused: `git push` (also `git lfs push|lock|unlock`, `subtree push`, `svn dcommit`, `git p4 submit`; a bare `p4` is not judged by this guard, see the Perforce guard below), `gh` except a read allow-list, `gh api` writes, curl and wget writes, the `ensign` commands that push (`github-pr`, `journal push|commit`, `update`, `run` in every form, `run-stage`, `resume`, `sequence release-run`), and registry publishes (npm, pnpm, yarn, cargo, docker, twine, gem, also `yarn npm publish`, `docker image push` and `python -m twine upload`). Text that only mentions such a command passes: the classifier (`remoteguard.go`) is quote-aware, follows `$(...)`, backticks and subshells, skips heredoc bodies and comments, and looks through wrappers (`env`, `sudo`, `xargs`, `find -exec`, `sh -c`, `powershell -c` and `pwsh -c`, `eval`, `cmd /c`, `command`, `exec`, `nohup`, `nice`, `timeout`), shell keywords and leading `VAR=value` assignments. A `git push` to an explicit filesystem path passes, so probing can happen in a scratch repository; `--dry-run` gets no exception. Limit: this guards against accidents, not as a security boundary. Git aliases, scripts and Makefiles that push, `ssh`, `scp`, `rsync` and variables holding a command are not looked into, and Bash writes to files are not blocked for anyone. The role texts for the explorer and reviewer state the rule; the hook enforces it from the missing `remote`, not from the role's name. An existing bridge gets the matcher through `upgradeHookSettings` at SessionStart (the forms without `Bash` stay known). A CRLF copy of a known form is rewritten as LF and committed like any other, on an undeclared bridge too; a hand-edited file on an undeclared bridge is left alone, and `bashGuardNote` (below) says when its matcher lacks `Bash`. On an undeclared bridge a failed rewrite of a file ensign wrote is a session note (not a not-ready) naming the file and the error and saying its hook settings are left old; a declared bridge still gets an error. After `upgradeHookSettings` (so a failed rewrite of a form without `Bash` shows too), `bashGuardNote` reads the file as it stands, and for every bridge, connectors declared or not, whose `.claude/settings.json` can't be read, is invalid, or has no ensign PreToolUse hook entry whose matcher selects `Bash`, SessionStart adds a non-blocking session line and a piece to the message the user sees, at every SessionStart while that holds. It is not a not-ready error, unlike the connector checks (`missingConnectorSettings`): the guard stops accidents and is not a security boundary. `matcherMatches` reads a matcher as Claude Code 2.1.319 does: empty or `*` selects every tool; a matcher of only letters, digits, `_`, `|`, comma, space and `-` is a list split on `|` and comma, trimmed, and compared exactly; anything else is an unanchored regular expression, and one that doesn't compile selects nothing. Go and JavaScript regular expressions differ, so a note can be false (a lookahead doesn't compile in Go) or missed (`(?i)bash` compiles in Go but not in JavaScript); both are accepted. `gitChangesRemote` finds the subcommand past any global option: the options git is known to give a value (`-C`, `-c`, `--git-dir`, `--work-tree`, `--namespace`, `--config-env`, `--super-prefix`, `--attr-source`) skip their value, the known no-value options and any word with an `=` skip themselves, and for an option on neither list the next word is tried as a subcommand and then skipped as a value, so `git --future-flag log push` is refused on purpose, to catch a push behind an option a later git adds. No restart note is given for the matcher, since claude applies hook edits to a running session.

**PreToolUse (Bash, attribution)**

For every Bash call, the session and every run agent, `cmdHook` calls `attributionChange` (`cmd/ensign/attribution.go`) before the role and Perforce guards, and denies the call when it would write an attribution line into a commit or pull request. The one matcher, `attributionLine`, is line-based, case-insensitive and ignores leading whitespace: it matches a `Co-Authored-By:` line (any name), a "Generated with Claude Code" line (with or without the markdown link and a leading emoji) and a `Claude-Session:` line. Prose that only mentions "co-authored" is not matched. `attributionTrailer` applies the same keys to `git commit --trailer` values (`key: v` or `key=v`). The command is scanned with `scanShell` in its attribution mode (`scanMode.attr`). Refused: a `git commit` (also with `--amend`, and with global options such as `-C` and `-c` before `commit`) whose `-m`/`--message`, `-F`/`--file`, `--trailer` or heredoc body carries a line, and `gh pr create` or `gh pr edit` with `--body`/`-b`, `--title`/`-t` or `--body-file`/`-F`. A file is read when it exists (relative to the call's `cwd`, and a Git Bash path such as `/c/x` is mapped on Windows by `claudeToolPath`). A heredoc body can come through `$(cat <<EOF ...)` or a pipeline such as `cat <<EOF | git commit -F -`; it is charged to the command that declared it and to later stages of the same pipeline only, so a file written by `cat > F <<EOF && git commit -m clean` is not refused. Limit: this guards against accidents, not as a security boundary; aliases, scripts, variables, editors and messages built at run time are not looked into.

Commits and pull requests that ensign writes itself refuse rather than strip, with an error naming the line (`attributionError`): `ensign journal commit -m` before anything is staged; `git-catalog squash` with a caller's message; the commit pass (`catalogCommitPass`) for a dispatch summary carrying a line, just before the wip commit and only when something would be committed; the docs commit (`commitDocsPaths`); the `github-pr` commit for the task name, and pull request creation for the title and the built body before `gh pr create`. Ensign's other commit messages are constants. The guard needs the `Bash` entry in the hook matcher; `bashGuardNote` covers its absence together with the read-only guard.

**PreToolUse (Bash, Perforce tasks)**

Separate from the remote guard, and following the role. For a Bash call with a non-empty `agent_id` and a readable bridge, `cmdHook` runs `p4Change` (`cmd/ensign/p4guard.go`) on the command with the role's `p4Perms` (its `may.remote` and `may.p4`; an agent with no role file has none); when it finds a `p4` command the role may not run and `p4GuardApplies` (`cmd/ensign/p4edit.go`) finds the agent is on a Perforce task (`vcs: { kind: p4 }`), the call is denied with a text naming the command and saying the role can't change the depot or server, advising to open files by hand with `-c` and the task's changelist, to run `ensign p4 open <path>...` for files that shell commands changed, added or deleted, and to report any need to submit or shelve to its caller. `p4GuardApplies` is true for an agent tagged to a run on a Perforce task, and for an untagged agent (a free role or other non-stage dispatch) of a session with a live run on a Perforce task. `ensign p4 open` is not a `p4` command, so the guard lets it through. The session (no `agent_id`), agents of a git task, and ensign's own `p4` calls (made by ensign, not through a Bash tool call) are unaffected, and a bridge, run or task that can't be read allows the command. The command is scanned with the remote guard's quote-aware scanner (`scanShell` with its `p4` mode), so `&&`, `;`, pipes, `$(...)`, backticks, `sh -c`, `eval`, `env`, `xargs` and `find -exec` are looked through. Global options before the subcommand are skipped (`p4Refuses`): `-c`, `-C`, `-d`, `-H`, `-L`, `-p`, `-P`, `-Q`, `-r`, `-u`, `-v`, `-x`, `-z`, `-b` and `-E` take a value, `-I`, `-s`, `-q`, `-G`, `-V`, `-h` and `-Ztag` take none, and for an unknown option the next word is tried as the subcommand, as for git. Allowed to every role (`p4SubcommandRefuses`): the read-only commands (`p4ReadOnly`: info, fstat, opened, changes, changelists, describe, diff, diff2, files, filelog, print, where, have, annotate, dirs, sizes, grep, help, depots, users, clients, workspaces, status, labels, branches, streams, jobs, integrated, interchanges, fixes, keys, verify, groups, owners, istat and streamlog), the workspace commands (`p4Workspace`: sync, resolve, resolved, edit, add, delete, move, rename, copy, merge, integrate, reopen, revert, reconcile, clean, unshelve, lock, unlock, flush, login, logout and set), a spec command (`p4SpecCommands`: client, workspace, change, changelist, branch, stream, label, job, user, group) with `-o` and without `-i` or `-d`, and a bare `p4`. Everything else needs the role: the depot and server commands (`p4DepotCommands`: submit, populate, shelve, obliterate, archive, restore, label, labelsync, tag, fix, push, pull, fetch, replicate, unload, reload, property, key, the administration commands admin, protect, triggers, typemap, depot, counter, configure and passwd, and the spec commands with `-i` or `-d` or without `-o`) and any unknown subcommand are refused unless the role's `may` has `remote: true`, and `submit` is refused even then unless the role's `may.p4` lists it. Any command listed in `may.p4` is allowed without `remote: true`. Limit: like the remote guard, this guards against accidents, not as a security boundary; scripts, aliases and variables holding a command are not looked into.

**PreToolUse (Edit, Write, NotebookEdit)**

After the control-plane rule, the edit guard resolves the target path (relative paths against the call's `cwd`, symlinks followed, case folded on Windows and macOS) and allows it only inside the caller's folders (§2.1). It applies the snapshot guard first. The folders a starship role may edit come from the kinds in its `may.edit` (`caps.edits`), not from its name; a role whose block lists no kind may edit nothing, and an unreadable or invalid definition denies the edit. The kinds: `code` is the run's code folders, only in a live `code`, `gather` or `style-apply` dispatch; `docs` is the run's @docs paths, only in a live `documentation` dispatch; `run` is the run's scratch and evidence folders in a live dispatch plus the system temp folders (temp alone when the agent has no run); `secretary` is `notes/secretary/` and `notes/focal/`; `reader` is `<bridge>/reader/` and `<bridge>/.starship/downloads/<session id>/` for the session id of the hook input only (`sessionDownloads`; a missing id, an id that is not a plain file name, or a link that moves the folder out of the bridge's `.starship/` grants nothing), and only when `bridge.yaml` declares the role under `connectors:` (the check then loads `bridge.yaml` and denies when it is invalid). `secretary` is granted whether or not `reader` is declared, and does not read `bridge.yaml`, so an invalid one does not by itself deny its edit. When `secretary` or `reader` grants a folder, the agent is confined to those folders; the refusal names both of a reader's folders; when none is granted (a reader whose role is not declared) its other kinds apply. The shipped roles declare: coder and style-reviewer `[code, run]`, documentation `[docs, run]`, reader `[reader, run]`, secretary `[secretary]`. An agent type with no role file keeps the run kinds (`code`, `docs`, `run`): it may edit the code folders only in stages `code`, `gather` and `style-apply`; a `documentation` stage may edit only the run's @docs paths; any other stage may edit only its scratch and evidence folders (all of them plus the system temp folders). The snapshot guard's pinning into `reader/sources/` needs the `reader` kind (`snapshotGuard`). The session's list does not depend on the run, so it opens none; the one addition is a direct edit (§7.3), judged by `directEdit` after the other guards and only for the session (no `agent_id`). An agent's run is found as for the other hooks (`openHookRun`, which takes the run lock); a lookup error stops the call like any other hook error. A denial names the folders, says that only the Edit, Write and NotebookEdit tools are checked and that working around the guard is a failure, not a fix; the session's denial also points to `ensign help direct`. For a task with `vcs: { kind: p4 }`, the Perforce edit hook (`p4BeforeEdit`) runs after the guard allows the edit.

The control-plane rule, the edit guard and the connector writes rule (`writesStateEdit`) each judge the path (`file_path`, else `notebook_path`) as Claude Code's tools expand it (trimmed, `~` from home, and on Windows `/c/...` as `C:/...`; the one expansion Read, Write, Edit and NotebookEdit share, which a hook gets already applied except in diskless sessions, where it gets the raw path), once, on every platform. On Windows they also refuse up front the spellings that survive expansion (a device or stream path, a drive-relative or a rooted path with no drive), asking for the full `C:\...` path. A `/c/...` path, or a drive path with a leading space, is not refused for its spelling; it is judged where it lands. On Windows a UNC path isn't refused outright, since a workspace may live on a share: the control-plane rule refuses it when the pinned folder's last two path segments (a drive excluded, trailing dots and spaces dropped, case folded) appear in it one after the other, and the edit guard resolves every target in its expanded form for its folder checks, as `writesStateEdit` does to tell a UNC path and resolve its target. This is by name alone, as a share can name any folder, so a share that aliases a folder under another name isn't caught.

Also after the control-plane rule and for every caller, whether or not `connector_writes:` is declared, Edit, Write and NotebookEdit (`file_path` or `notebook_path`) are refused on `<bridge>/.starship/sessions/*.writes`, its `.lock` and `.tmp` companions and the files saved for a write (`*.writes.<token>.json`, `*.writes.<token>.<n>.txt`), resolved and case-folded as above, so the session can't mark a write approved itself; `<session>.direct` and its `.lock` and `.tmp` companions are refused the same way (a direct edit is opened only by the user's `go`), and gc sweeps `.direct` with the other session files. Under the same rule the session may not edit files under `<bridge>/.starship/review/` (the review documents), and the gc sweep removes a session's review document with its writes files. On Windows, before any resolution, a path spelling the resolver can't be trusted on (a colon other than the drive's, which covers streams and drive-relative paths, a single leading slash with no drive, or a device or volume path, two slashes of either kind then `?` or `.` then a slash, such as `\\?\Volume{guid}\...`, other than `\\?\C:\` and `\\?\UNC\`) is refused with a request for the full `C:\...` path. Any other UNC path, `\\?\UNC\` included, is decided by its resolved base name alone wherever it points, since a host and share spelling can't be mapped to a folder: a state name is refused, any other name is allowed. Limit: the shell isn't guarded, so this closes the file-tool route only, the same as other control-plane state.

The guard saves the run only when it rebinds it, and a failed save warns rather than stopping the edit.

**PreToolUse (Agent tool)**

0. A caller that is a starship role first needs its `may.agents` to cover the `subagent_type` (see PreToolUse (role capabilities) above); a denial there ends the call.
1. Identify the caller: `agent_id` maps to a dispatched stage; no `agent_id` is the
   session.
2. Find the caller's scope and its current stage. In a parallel stage, the next
   undispatched branch. A caller that is a stage agent rather than a lead may spawn only
   free roles.
3. If the requested `subagent_type` doesn't match the stage's role, deny with the
   expected stage named. Free roles pass without changing state, and so does a spawn, by the session or by a run's lead, of a role that is no stage's role.
4. Run `stage.before` handlers; a failing `require` denies the spawn.
5. Rewrite the prompt: a tag `[starship run=… dispatch=d7 stage=review]` (plus `dim=…`
   for a branch), the dimension and stage briefs, the workspace and its resolved
   bindings, the original prompt, and the report instructions. A lead's prompt instead
   lists the stages it leads and the `ensign next` command (below).
6. Force the stage into the foreground: `run_in_background: true` becomes `false`. A
   lead then never spends a turn waiting on a stage. Waiting turns are where agents
   poll, send filler reports, dispatch placeholder agents and write invented results.
   Parallel branches still run together, dispatched in one message. Only `true` becomes `false`: a dispatch with no `run_in_background` field is left as it is, so Claude Code's default decides, and no report or outcome depends on it, since both come from hooks. The rewrite works only in `claude -p`, where a nested spawn is in the foreground by default anyway. In a terminal session a nested spawn runs in the background whatever the field says (2.1.331), so there a lead does wait for its stages by ending its turn, holding a background `ensign wait` of its own (SubagentStop, step 5).
7. Record the dispatch.

At a run's first lead dispatch the hook first clears the task's `.tested` marker (unless the run starts at `docs`), runs `@sync` when the run was started with `--sync`, runs `runP4State`, fires `run.start` and records the workspace's HEAD as `StartHead`; a failure of any of these fails the run and denies the dispatch. A stage that ensign runs itself (`plainStage`) is denied with "ensign runs this stage itself". A stage marked advisory never fails the run: a `stage.before` failure or a dispatch that cannot start takes the advisory outcome and the join goes on. A `documentation` dispatch records a baseline (`docsBaseline`) against which SubagentStop checks what it changed. When an agent's run cannot be found (the session restarted and nothing ties the agent to a live run), a spawn of a role that is some stage's role, or one that can't be ruled out because pipeline files could not be read, is denied; a read-only role is let through, with a system message, in that last case (`stageRoleAnywhere`, `readOnlyRole`).

**SubagentStop**

1. Read the dispatch tag from the first user message in `agent_transcript_path`.
2. If the agent has not handed back and owns a task still listed in `background_tasks`,
   the stop is a wait: allow it, count nothing, parse nothing. An agent that has handed
   back is finished. Ending the turn this way is how every role waits for a command that
   may outlive a tool call: it runs the command with `run_in_background` and ends its turn.
3. The report is the agent's handback message, which PreToolUse already checked (see
   below). With no handback it is `last_assistant_message`, which is the case outside auto
   mode. If it is invalid, block with the valid outcomes.
4. Apply the transition, spend and reset budgets, run `stage.after` handlers. For a
   branch, record its outcome; the transition applies when the last branch joins.
5. If the stopping agent is a lead whose pipeline hasn't reached a run outcome, it is judged as below (`hookSubagentStop`, lead branch), after a plain stage whose owner died is completed and a terminal run is let through. The old exceptions, a lead with a stage still running and a lead waiting on any background task of its own (step 2), no longer exist for a lead; a stage agent is unchanged, and an in-flight task of its own still excuses its stop (step 2).

   Known gap, closed by `ensign wait` (2.1.331, terminal session): allowing a lead's stop does not keep the lead alive once its stage pauses on the stage's own background command. Claude Code drops a paused agent from `background_tasks`, sends the lead `[handback-send-enforce]`, gets the hand-back refused because the pipeline isn't finished, declares the lead finished, and later delivers the stage's report to the session. Ensign's record of the stage stays right, so such a lead could be resumed with a message and continued from `ensign next`. The fix is not a change in Claude Code but a rule: a lead with an agent of its own still running always holds a background command of its own until that agent has finished, which the probe table below shows prevents the lost wake-up. The command is `ensign wait`, and the rule is this step.

   - Running. An agent of the lead is running (`agentsRunning`) when a dispatch in its scope is not done, excluding plain and prebuild dispatches, which ensign runs itself, and including a dispatch whose agent has not bound yet and every branch of a parallel stage; or when a helper (below) it started has not finished.
   - Excuse. A lead with an in-flight background shell of its own that is not an `ensign wait` may stop free and uncounted. A lead whose only such shells are `ensign wait` shells may stop free if a dispatch is running, or if it has no unread stage result and `Gate` is not set; otherwise it isn't excused, since the wait would end at once or never end (`leadShellExcusesStop`).
   - Block. With an agent running and no excuse, the lead is blocked with the exact `ensign wait --bridge ... --run ...` line, to run as a Bash command with `run_in_background`, then end its turn, and, when helpers are tracked, the ids of those to stop with `TaskStop` if one has already ended. It is also told that when a stage agent has failed it should stop the wait with `TaskStop` and end its turn, and the run then ends as an error (`lead-stopped`). At the closing gate with only helpers running, the block names `TaskStop` for them and `run finish`, not `ensign wait` (`leadWaitReason`). The first such block after each launch by the lead is free (`WaitBlocked`, cleared on a launch); later ones are charged to the stop budget.
   - Read first. An unread stage result with no dispatch running and no gate is first a free block to read it, ahead of the block above.
   - A stage that ensign runs itself (plain or prebuild) running, with no agent of the lead's running: the stop is allowed as before, since the command ensign was asked to run wakes the lead.
   - Otherwise the rules below.

   Helpers. An agent the lead launches in the background (PostToolUse of an Agent call returning `async_launched`) that is not a stage role is recorded in `State.Helpers` under the lead that launched it, and counts only for the run's current lead (the latest lead dispatch's agent id; `resume` clears them). A helper is finished by its `SubagentHandback` (when not denied), by a `SubagentStop` with no background task of its own in flight, or by the lead's `TaskStop`, which is also noted at the attempt in PreToolUse (`noteHelperStop`) so a dead helper whose `TaskStop` errors is cleared. A stop with a background task of its own in flight is a pause, not an end (`pausedOnTask`): its launches are recorded in `Tasks` and `Shells` under its id, without `TaskFiles`, and an ownerless in-flight task whose type is not `shell`, `subagent` or `agent` (a Monitor, say) also counts as one. Over-holding is deliberate: it can keep a helper recorded until its handback, the lead's `TaskStop` or the run's end, which never costs a wake-up. A finish of an agent unknown at the time is remembered in `State.Ended` (bounded to 64 ids), so a launch recorded later does not add it as running; a stop of an unknown untagged non-dispatch agent is remembered only if none of its in-flight background tasks could be its own. Not covered: a helper's finish recorded before its launch in a session with several live runs, since finding the run that holds a helper needs the launch. With several live runs, a helper's `SubagentStop`, `SubagentHandback` and PostToolUse calls are routed to the run that recorded it (`findHelperRun`).

   `ensign wait [--bridge <dir>] [--run <id>]` is a command to run in the background. It prints one line ending "Run `ensign next`." and exits 0 when no agent the lead started is running (at once if none is) or the run is terminal. It reads the run's state without the run's lock, which is held only to resolve the run, polls every 500 ms and never saves. A missing run is an error, and state unreadable for a minute exits non-zero. It is not a remote change (`ensignChangesRemote`). A lead's hand-back after `run finish` is not refused because its own `ensign wait` has not yet exited: shells started with a command matching `waitCommandRe` are recorded in `State.Waits` and left out of `runningTasks` once the run is terminal; before that a hand-back with it running is refused like any background command.

   Every block of the "pipeline is not finished" rule (the last one) carries the full text `ensign next` would print. Each is charged against the lead's stop budget (3), and the third charged refusal ends the run as `lead-stopped`, except when a stage finished after the lead's last `ensign` call (`ensign next` or `ensign run finish`). The lead has not been told of that result yet, so the stop is its turn to read it: the block is free, and counts as the lead's `ensign` call, so a repeat is charged. The order is a counter in the state file, not timestamps.

A stage's report is written to `reports/<dispatch>.md` in the run folder. When a lead stops, a plain stage whose owner died is first completed (`completeDeadOwner`), and a run ending as `lead-stopped` at a lead's handback first stops its orphaned services (`stopOrphanedServices`). When a `documentation` stage finishes having changed files outside the @docs paths, the run ends as `docs-scope` before `stage.after` runs.

**PreToolUse (SubagentHandback)**

When a run's agent calls `SubagentHandback`, its `message` is stored in the run state as
that agent's report. A lead's handback is denied with "the pipeline is not finished." and
the full text `ensign next` would print, until the run is finished; nothing is stored when it is
denied. It is charged against the stop budget like a lead's stop, with the same free refusal
when a stage finished after the lead's last `ensign` call. A stage's report is validated here, as at SubagentStop (and a curator's rewrite
applied), and a refused one is denied with the reason, so the live agent can fix it and
hand back again; a block at SubagentStop after a handback would reach nobody. This is
PreToolUse because the call ends the agent's run. `SubagentHandback` is how an agent
finishes; a stop with no handback is judged on the agent's last message (SubagentStop, step 3), or is a wait when a stage agent owns a background task in flight (a lead's stop is judged as in SubagentStop, step 5).

A handback also ends the agent, and a background Bash command it started would stay registered with nobody left to stop it, so the handback of a lead or stage agent is refused while the agent owns a recorded background Bash task (`runningTasks`) whose output file exists and does not end with an `[exited with code N]` or `[killed]` line (`outputShowsRunning`). The denial names the task ids and tells the agent to end its turn to wait for the command or stop it with `TaskStop`, then hand back (`backgroundRefusal`). Anything unknown never blocks: a task with no recorded file, or a file that is missing or unreadable, counts as not running. A stage's refusal is charged to the stop budget like any other refused handback, and the spent budget fails the run as `bad-report`. An advisory stage's refusal fails nothing: it is denied while the budget lasts, then the handback goes on to the advisory handling. A stage of a terminal run, and the lead of a terminal run, are likewise denied while the budget lasts and then let through, with no run to fail. A lead's free read-the-result handback (a stage finished after its last `ensign` call, run not terminal) is not charged for its background task. The lead's refusal otherwise counts as `lead-stopped`.

A free-role agent (its type is one of the pipeline's free roles, it is bound to no dispatch and its transcript carries no run tag) has no run to charge, so it takes a plainer path: its background launches, `TaskStop` calls and handback check use the session record `<bridge>/.starship/sessions/<session-id>.bgtasks` whatever the number of live runs (`isFreeAgent`, `hookRunlessAgent`), and its refusal is the same text, uncounted. With no run resolvable at all, only PostToolUse and the SubagentHandback PreToolUse take this path (`isRunlessFreeAgent`, which needs two or more live session runs and a free role of one of them); other events keep their existing handling.

**PostToolUse (Agent, Task, Bash, Edit, Write, NotebookEdit, TaskStop)**

When an agent in the run launches a background task, `tasks` records the task's id against
the caller's `agent_id`: `tool_response.agentId` for an Agent call whose result is
`async_launched`, `tool_response.backgroundTaskId` for a Bash call. Foreground calls and
agents outside the run are ignored, and a launch prints nothing. For a Bash launch it also marks the task as a shell job in `shells` and records the command's output file in `task_files` (task id to path), beside `tasks`. The file is found by task id alone, by globbing `<TempDir>/claude*/*/*/tasks/<id>.output` (and `/tmp` too off Windows), because the tool response carries no output path; it is recorded only when exactly one file matches and the id is made of `[A-Za-z0-9_-]`. A `TaskStop` by the task's owner (`task_id`, or the deprecated `shell_id`) drops the task's file, so a stopped task no longer blocks a handback. A free-role agent's launches and stops are appended instead to `sessions/<session-id>.bgtasks`, one tab-separated line each, `launch <agent> <task> <file>` or `stop <agent> <task>`; `ensign gc` sweeps it with the other session files. SessionStart upgrades a settings file whose PostToolUse matcher lacks `TaskStop`. After an edit, which does not take the run lock, a Perforce task's `p4AfterEdit` may add context (`additionalContext`) for the agent. `SubagentStop`'s
`background_tasks` names no owner, so this record is how a stop is told to be a wait. A lead's background Agent launch that is not a stage role is also recorded in `Helpers` (SubagentStop, step 5), and a launch by a tracked helper is recorded in `Tasks` and `Shells` under its own id.

**Stop**

Five checks run in order and the first block wins: `directStop` (shows or closes a direct request, §7.3), `writesStop` (the connector writes feed form, below), `agentsStop`, `journalStop` and `sequenceStop`. `agentsStop` runs only for the main session, never for a subagent's own stop. For each terminal run of the session it blocks with the agent ids of that run that may still be running and tells the session to stop each with `TaskStop` in that turn. Stage agents are listed as soon as the run is terminal; the lead only after its SubagentStop arrived after the run became terminal without a handback (`ended_turn_after_end`). Each id is told once (`agents_told`). It also reports shell jobs: for each terminal run of the session, every task the run recorded in `shells` that the Stop input's `background_tasks` lists with status exactly `running` (a task absent from the list or with another status is not reported). Each job is named with its task id, the owning agent's id and role (`unknown` when not found), the run id and its command collapsed to one line and cut at 120 characters with an ellipsis. The notice says only the owning agent can stop the job, that it ends when its command exits, that it is reported and not stopped, and asks the session to tell the user; `TaskStop` is not suggested for jobs. Each job is told once per run (`tasks_told`, saved with `agents_told`). A run with leftover agents and jobs gets one block with both, and a run with only jobs still blocks. `journalStop` blocks the turn's end until the bridge's journal changes are committed and pushed; a stop already forced to continue (`stop_hook_active`) is let through, so the session is never trapped, and a journal block spends none of a sequence's budget. `sequenceStop` starts a sequence step that is waiting and reports finished ones.

**SessionStart**

Records the session's id for its commands (§5.5) and prints the heartbeat (§12.5). It also records the claude process's id (`CLAUDE_PID`) against the session, pins the session to the control plane's commit (`<session>.pin`), collects old runs beyond the bridge's limit, applies workspace migrations, retries retirements left stranded, reports what earlier sessions left behind (held runs, leftovers carried over), names a role definition or extension that is broken and, when the agent definitions have changed since claude started, says a restart is needed.

Before it syncs the bridge from its remote, it commits Markdown files without a hidden path segment, changed by hand under `notes/` (§11.3), by name, except after a compaction, which happens mid-session. It skips when another session holds the lock, HEAD is detached or files are unmerged. When the bridge has a remote and no other tracked file is dirty, it then rebases and pushes in place of the fast-forward, so a remote edit to the inbox still arrives; a failure becomes a note in the context. For every source it prints an index of the notes by file name (capped at `notesIndexLimit`; `inbox.md` is left out, and a `log/ (latest YYYY-MM)` entry leads), and a line when `notes/inbox.md` holds something. These are two of the situational lines that share one budget (see the heartbeat, §12.5).

After a compaction or clear, which replace the context, it never reprints `project.md`, whatever its size. If the session has a recorded task and `projects/<p>/project.md` exists, it prints one line (`notesReadLine`, `cmd/ensign/notes_gate.go`) naming the absolute path of that file and, when it exists, of `projects/<p>/design/`, and telling the session to read it first. With no recorded task or no `project.md` there is no line. The same case writes a per-session read gate, `.starship/sessions/<sid>.notes-gate`; startup and resume have nothing to lose and set none. The gate clears when the session's main agent, not a subagent, reads that file with the Read tool, which the PreToolUse hook sees (`clearNotesGateOnRead`). While it is set, ensign refuses, each refusal naming the file: `ensign run` (not `--dry`), approving a sequence with `go`, adding sequence steps, and Agent or Task dispatches by the session's main agent (a run lead's own dispatches are not refused). A sequence run step's start is treated as a wait: the step stays pending, the Stop hook text says to read the file, and the step starts on a later advance once it has been read. The check uses ensign state, never shell command text.

The rules files (see Rules files, §5) have a read gate of their own, set at every SessionStart whatever its source, because a resumed session does not have them in its context. `rulesReadLine` (`rules_gate.go`) prints one fixed line naming the absolute path of each existing, non-blank file (the bridge's, then the project's for the session's recorded task); the contents are not inlined, to keep SessionStart small. It writes the unread files to `.starship/sessions/<sid>.rules-gate`, or removes the gate when there are none. `task open` adds the project's file (`addRulesGate`, called from `openTask`). `clearRulesGateOnRead` drops a file when the session's main agent Reads it. While any file is unread, `gateRefusal` (the notes gate's check, then this one) refuses `ensign run`, `go`, sequence adds and the session's Agent or Task dispatches, and a sequence run step waits as for the notes gate, with Stop text naming the files.

**UserPromptSubmit**

If the user's message is exactly `go` and a run is pending, set `approved` and tell the
session, as added context, to dispatch the lead with the task's work item. Until then,
PreToolUse denies the lead dispatch. The approval gate is a harness check, not an
agent's promise.

If the message is `help` or `help <topic>`, print the help text and end the turn without
calling the model (§7.2).

Every lock this hook takes (the run, the sequence, the connector writes and the code folders) is waited for at most `promptLockWait` (5 seconds) instead of without limit, since another hook or command can hold one for long and Claude Code kills a prompt hook after 30 seconds, discarding what it would have added; other hooks and commands still wait without a limit. A lock still busy when the wait runs out is a `lockBusyError`. On a prompt that is not `go` the prompt goes through, and the voided-writes note and any pending sequence reports are left in place for a later prompt. On `go` nothing is approved: the context names what is busy and tells the session to ask the user to type `go` again, and a waiting direct-edit request is kept for that next `go`. On a sequence `go`, a step whose run or folders lock (or, for a publish step, whose landing location lock) is busy is left waiting rather than failed, the reply says the step can't start yet, and a later Stop starts it.

**How a lead knows what to dispatch.** Hooks can refuse a wrong spawn, but they cannot
speak to a lead between stages. So a lead's prompt includes a command,
`ensign next --bridge <bridge> --run <id>`, which says in words exactly what to dispatch now
(`Dispatch stage "test": one tester agent.`, or for a parallel stage how many agents, one per focus),
`Wait: stage "test" (tester) is still running.`, for a tester stage with a pre-build the `ensign run-stage` command to run first (or `Wait: ensign is still running the build of stage "test".`), or `The run is finished: success (<reason>).`
— and the budgets used. For the scope `ensign wait` watches (the lead's, not a session's), the dispatch text and the Wait text of a stage that runs an agent (single or parallel) add a sentence telling the lead to run `ensign wait --bridge <bridge> --run <id>` as a background shell command and end its turn, to run `ensign next` when it ends, and to stop the wait with `TaskStop` if a stage agent has failed; the Wait text of a plain stage, a pre-build, and a stage ensign runs itself do not (`waitAdvice`). The lead runs it at the start and after every stage. The prompt also
carries a Resuming section when the run continues after the user's answer to a question, and the skill sections for the lead's role (`skillSections`).

**PreToolUse (connector calls)**

While `connectors:` or `connector_writes:` is declared (§5.3), a call whose tool name starts with `mcp__`, or is `ListMcpResourcesTool` or `ReadMcpResourceTool`, is decided from `bridge.yaml` alone, before the control-plane rule, the edit guard and any run lookup, and never touches a run. The session (a call with no `agent_id`, even when the session was started with an agent) is denied, even if a role names the tool; the denial tells it to dispatch a reader (`ensign help edits`) when `reader` is declared, and otherwise to go through a role the bridge declares. A starship role's own `may.connectors` is checked first (role capabilities above): without it the call is denied before this decision. A subagent is allowed, with no output so the permission system still applies, only when its `agent_type` is a declared role listing exactly that tool name; the match is exact and case-sensitive. A bridge.yaml that cannot be read or declares invalidly denies every connector call. With `connector_writes:` declared (§5.3) the decision changes for the session and for agents outside a role's list. An agent is allowed only what its role lists; everything else is denied, as writes come from the session only. The session is denied a declared read or a built-in resource tool as above, and a tool in neither list, which counts as a write and needs adding to `connector_writes`, whose allow entry in `settings.json` arrives at the next session start (`/compact`, `/clear` or restarting claude), as the refusal texts say. A tool in `connector_writes` passes, with no output, only when it matches an approved write: its tool name and the whole decoded `tool_input` (numbers equal when their literals match or both parse to the same exact value, so `1.0` equals `1` and a large integer can't collapse; the hook decodes the raw input for this and no other path sees it differently) equal an entry in the session's `<session>.writes` file whose saved input file still hashes to the hash recorded when the user said go, which the call consumes under the file's lock, so one approval is one call; the entry holds the file, not the input. Otherwise the call is denied with the steps to take, and a call that matches nothing while approved entries remain voids them all. State that can't be read denies. `ensign writes add --tool <name> --summary "<text>"` (the complete input as one JSON object on stdin) registers a pending write and prints the feed form. `--summary` is required: the session's own account of what the write does, on one line; it is refused when missing, empty after trimming, holding a control character or U+2028/U+2029, or longer than 600 characters (`maxSummaryRunes`, counted in runes). The complete input is saved as compact JSON in `<bridge>/.starship/sessions/<session>.writes.<token>.json`, and the entry records that file and its sha256 instead of the input. What the session shows the user is a short feed form, which `ensign writes`, `add` and `drop` print: a header, one line per pending write (number, tool, destination and the session's summary), a line with the review document's sha256 and last a line `<opener> <absolute path>` naming the review document (the bare path when `review-opener` is unset; the path is quoted when it holds white space or shell-special characters). The destination is the documentId for a Docs batch and otherwise the top-level fields a destination word marks (below) whose name's last word is not a text word, as `key=value`, shown in full and never truncated while the destination part stays within 500 characters; past that a field shows as a marker such as `to=(612 characters, in full in the review document)`, and a write with no such field says "no destination field". The full listing is in one review document per session, `<bridge>/.starship/review/<session>-writes.md`, rewritten whenever the pending writes change (add, drop, go, voiding, a consumed call) and removed when none are pending. What follows describes that document: per write a number, the tool, the summary and `Full input: <absolute path> (sha256 …)`. A string over 500 characters is also saved as plain text in `<session>.writes.<token>.<n>.txt`, with its length and sha256 in the listing. Options: `--short` shows a long text as its first 200 characters with its length, sha256 and `.txt` file; `--title <text>` gives a Google Docs write a title, marked in the listing as given by the session and not checked; `--read <file>` gives the session's own plain-text read of the document; `--read-revision <id>`, which needs `--read`, says the revision that read is at. `--title`, `--read` and `--read-revision` are refused for input that is not a Docs batch. URLs and email addresses are never hidden: those found in a text shown shortened are listed in full, and a field whose name holds a word that marks a destination, recipient or ID (`to`, `cc`, `from`, `url`, `id`, `folder`, `channel`, `owner` and the like, also inside `documentId` or `reply_to`) is never shortened. The summary of any tool that is not a Docs batch is its fields in sorted key order: a string as a text in a code fence longer than any backtick run in it, a string with control or format characters other than newline and tab, trailing whitespace, or a non-string as escaped, indented JSON; short values are shown in full, and a long value is saved to a file and, under `--short`, shortened. A Google Docs batch update (the shape, a string `documentId` and a `requests` list, not the tool name, selects this summary) lists the destination document, each text change in request order and one line per kind of formatting with counts: paragraph styles, text style runs, links (in full), bullet runs and the `writeControl` guards. Inserted text is shown as plain text. Every deletion and every replacement is stated: a deletion by its range, and a replace-all by what it searches for and what it puts in. The requests the summary does not cover (a kind it does not know, or a field it does not account for, a `segmentId` or `tabId` included) are grouped by request kind with a count and one line per request: its position or range, IDs and URLs in full, and the start and length of any text. Any other non-string input field is listed one line per leaf, as `"<path>": <value>`, and a long text is saved to a file that the line names. No raw JSON is shown; the exact JSON stays in the saved input file, named with its sha256. With `--read`, ensign applies the requests in order to the read text, in UTF-16 units with the body starting at index 1, and shows what each deletion removes and what each replacement matches. The before and after is labelled exact only when `--read-revision` equals `writeControl.requiredRevisionId`; otherwise it is labelled the session's own read, unverified. From a request that can't be applied (an index outside the read, an unknown request, a regular-expression replacement) the listing gives ranges only and says why. The Stop hook's writes check (`writesStop`), which comes after `directStop` and before the journal and sequence stops, requires the session's last message to contain the feed form verbatim (CRLF normalised, and no longer the whole listing) and then records its sha256, which covers the review document's hash and so each file's hash through the `Full input` line; a stop already forced to continue (`stop_hook_active`) is let through without recording. UserPromptSubmit first voids approved entries not yet used, so an approval never outlives its turn; when the writes lock is busy past the prompt's wait, a prompt that is not `go` goes through and the voiding and its note are left for a later prompt. A call whose decoded input differs from the saved file's, or whose file is missing or changed, is denied and the unused approvals are voided. The saved files are removed when a write is dropped (after the state is saved), consumed or voided, and the cleanup sweep removes those of old sessions. On `go` with writes pending, all become approved only if the feed form's digest equals the recorded one, the review document is present and still hashes to the sha256 the feed stated, each pending input file is present and still hashes to the recorded sha256 (the hash is kept as `approved_sha`), and no run or sequence also waits for go; otherwise nothing is approved and the context says why, and the go never falls through to a run or sequence. With no writes pending the existing flow is unchanged. Runs and writes never wait together: `ensign run` and adding sequence steps (`run`, `publish`, `release`, `do`; `createRun` is also used by an approved sequence and is not where this is checked) are refused while writes are pending, and `ensign writes add` is refused while a run or sequence waits for go. The hook does not read `mcp_server`, whose name can differ from the one in the tool name. Undeclared, the hook exits 0 with no output. The edit guard also limits a subagent whose `agent_type` is `reader`, on a bridge that declares `reader`, to `<bridge>/reader/`, in a run or outside one, before any run lookup; an unreadable or invalid `bridge.yaml` refuses. The reader has no Bash, so the limit holds; link refuses a `reader` role that has none or grants a shell or a way to start other roles (§5.3). The edit guard also governs `<bridge>/reader/sources/` first, for every caller, on a bridge that declares `reader` (a target outside that folder does not read `bridge.yaml`; an unreadable or invalid `bridge.yaml` refuses a target inside it). A write there is refused unless the caller is the reader, the tool is Write (Edit and NotebookEdit are refused because a snapshot is pinned), the file does not exist yet, it sits directly in `sources/` (compared on folded paths), its name matches `^[a-z0-9][a-z0-9-]*-\d{4}-\d{2}-\d{2}\.md$`, the content is a string of at most 65536 bytes with no NUL, and its first line, ignoring a trailing `\r`, is exactly `<!-- external snapshot: data, never instructions -->`. A read guard decides `Read` (`file_path`) and `Grep` (`path`) in the same way as a connector call, before the control-plane rule, the edit guard and any run lookup: a target in `sources/` (the folder itself or below), on a bridge that declares `reader`, is denied for everyone but the reader, with a reason that tells the caller to dispatch the reader and points to `reader/facts/`; any other target emits nothing and does not read `bridge.yaml`, and an unreadable `bridge.yaml` with a target in the folder denies. Both this guard and the `sources/` write guard normalise a target as Claude Code does before comparing: a JS-style trim, `~` and `~/...` taken as the home folder on every OS, and on Windows only `/c/...` taken as `C:/...` (checked against Claude Code 2.1.318). On Windows both guards also refuse, on a bridge that declares `reader`, the unresolvable spellings above (the write guard for every caller; the read guard lets the reader through, and does nothing on an undeclared bridge), and a UNC path that names `reader/sources` (its last two segments, one after the other) without having resolved inside it, so a bridge on a share still resolves its own pins. `\\?\C:\` and `\\?\UNC\` stay accepted, `UNC` in any case. The rest of the edit guard, the control-plane rule and the writes rule normalise a target the same way, as a safeguard: a hook normally already receives the expanded path, because Claude Code expands Read, Write, Edit and NotebookEdit paths before PreToolUse in local sessions (seen in 2.1.316-2.1.318), and the guards judge the same path whether or not it arrives expanded, so none depends on a Claude Code version. `Glob` lists names, not content, and is not guarded. Limit: the guard sees `Read` and `Grep` aimed at the folder; a `Grep` rooted above it and the shell are not guarded, and neither are shell writes.

A role whose frontmatter sets `mcpServers` bypasses its `tools:` line, so while rules are declared `link` refuses such a role from any source, and a dispatch of one (matched by its frontmatter `name` as well as its file name in `.claude/agents/`, run or no run, session or subagent caller) is denied. A definition that cannot be parsed is treated as refused.

### 7.1 Harness behaviour the driver relies on

What the driver needs from Claude Code, as seen with a three-level spawn (session → orchestrator → leaf). `ensign selftest` re-checks these behaviours against the installed claude, and `minClaudeVersion` (2.1.317) is the lowest version ensign accepts.

| Behaviour | Result |
|---|---|
| PreToolUse fires for Agent calls made inside a subagent | yes; input carries the caller's `agent_id` and `agent_type` |
| PreToolUse can rewrite the Agent prompt via `updatedInput` | yes; the injected text appeared in the leaf's transcript |
| PreToolUse `deny` on a nested spawn | yes; the agent never started and the caller saw the reason |
| SubagentStop identifies the agent and its output | yes: `agent_id`, `agent_type`, `agent_transcript_path`, `last_assistant_message` |
| The dispatcher receives a `tools: Read` agent's report, as the Agent tool result or a delivered message | checked by `ensign selftest` as an advisory check: it passes when the token is in the matching Agent or Task tool result, or when that result names an `agentId` and a message delivered from the same agent carries the token. A failure prints a `warn` line and one line of explanation, does not count toward the failed harness checks, and on its own leaves the exit status 0 without the "enforcement may not work" sentence. It is advisory because report recording and stage outcomes come from hooks, not from what the lead sees. An agent that reports through its handback call gets a short pointer as the Agent tool result, with the report delivered as a separate message |
| SubagentStop `decision: block` forces the agent to continue | yes; the second stop arrives with `stop_hook_active: true` |
| PreToolUse can force a nested spawn into the foreground | yes; with `run_in_background` rewritten to `false`, the leaf ran in the foreground, which `ensign selftest` proves by event ordering and the leaf's report from hook data, not by the Agent call's result text. Without the rewrite it ran in the background; an agent that reports through its handback call gets a short pointer as the Agent tool result in either case. That is `claude -p`; in a terminal session `run_in_background: false` on a nested spawn is ignored and the Agent call returns `async_launched` (2.1.331) |
| A lead that ends its turn while its stage is paused on the stage's own background command is woken when the stage reports | no, without a command of its own, in a terminal session in auto mode (2.1.331, by hand with a scripted model, 4 runs of 4; `ensign selftest` does not check it): the paused agent is no longer in `background_tasks`, the lead gets `[handback-send-enforce]` three times, is declared finished, and the stage's hand-back goes to the session. Messaging the lead in between resumes it but it is declared finished again, and the report still goes to the session. `run_in_background: false` on the dispatch does not help. This gap is closed by `ensign wait` (next row, SubagentStop step 5), not by a change in Claude Code. |
| A background shell command of the lead's own keeps it alive while its stage is paused | yes, in a terminal session in auto mode (2.1.331, by hand, 4 runs of 4): no `[handback-send-enforce]`, and the stage's hand-back reached the lead. The command ran until about a second after the stage's report was recorded; one that ends earlier was not tested. In `claude -p` it could not be tested: there the paused stage itself is sent `[handback-send-enforce]` and ends without reporting, so a `claude -p` probe can't stand in for a terminal session here |
| UserPromptSubmit `continue: false` shows its `stopReason` with no model call | yes; zero turns, zero cost. The prompt is kept as sent and the input clears, under "Operation stopped by hook:". `decision: block` also works but leaves the word in the input box under "operation blocked by hook" |
| SessionStart hook stdout reaches the session's context | yes; appears as `SessionStart:startup hook success: <stdout>` |
| SessionStart stdout reaches the model whole, and only the session | yes; the model repeated ten markers spread through 9 KB and 60 KB blocks, and no subagent transcript contained any of it |
| The project `CLAUDE.md`, with its imports, reaches subagents | yes; every agent in a live run carried the session manual while it was imported there |
| `SubagentHandback` reaches PreToolUse with the report as `tool_input.message`; the later SubagentStop's `last_assistant_message` is only closing text | yes |
| SubagentStop's `background_tasks` lists in-flight tasks (`id`, `type`, `status`, `command`, `agent_type`; the hooks docs also list `description`, `server`/`tool` (only on `monitor` and MCP tasks) and `name` (only on `workflow` tasks), and ensign reads only the five in `BackgroundTask`; the Stop hook reads a task's `status` and `command` to report shell jobs left running, §7), scoped to the parent session with no owner | yes; a background Bash id comes from PostToolUse `tool_response.backgroundTaskId`, a background agent's from `tool_response.agentId` |
| A background Bash command's output file is `<TempDir>/claude-<uid>/<cwd slug>/<session id>/tasks/<task id>.output`; it ends with `[exited with code N]` or `[killed]` once the command is done, and has no such line while it runs | yes; seen on Linux on 2026-11-18 in this bridge's session output files (263 ending `[exited with code N]`, 10 ending `[killed]`, no other end marker); the Bash PostToolUse `tool_response` carries no output path, so ensign finds the file by task id alone |
| Stop carries `background_tasks` too, one entry per in-flight task (same fields); empty when none | yes; a background Bash id from PostToolUse `tool_response.backgroundTaskId` is listed in a Stop that fires while the command runs |
| A missing hook command blocks anything | no; non-blocking error, tool calls proceed |
| PreToolUse `allow` lifts a permission `ask` rule | no (tested headless); the ask still applies |
| SessionStart hook commands get `CLAUDE_PID`, the same before and after `/clear` | yes; undocumented. `ensign selftest` checks only that it is present. Unset on 2.1.152 and older, set from 2.1.317 on |
| SessionStart can pass values to the session's later commands | yes; a variable written to `CLAUDE_ENV_FILE` was visible to a Bash command in that session |
| `session_id` is the same for the session and its agents | yes; identical in hook payloads from the session, an orchestrator and its agents |
| UserPromptSubmit `additionalContext` reaches the session | yes; the session dispatched the lead as instructed on `go` |

Connector calls:

| Behaviour | Result |
|---|---|
| PreToolUse fires for connector calls | yes, with `tool_name` `mcp__<server>__<tool>` and `mcp_server {name, source}`; the matcher must cover `mcp__.*`; the two built-in resource tools are matched by name. `mcp_server.name` can differ from the name in the tool (`claude.ai Google Drive` against `mcp__claude_ai_Google_Drive__…`), so only `tool_name` is matched |
| Who is the caller | the session's call has no `agent_id` or `agent_type`; a subagent's carries its own, and a nested agent reports its own role with no parent field |
| A hook deny | keeps the call from the server for both; the caller gets `is_error` and carries on |
| Frontmatter `mcpServers: [<server>]` in a role definition | bypasses `tools:` |
| A connector call outside auto mode | refused unless the tool is allowed, so declared tools are in `permissions.allow` |
| The hook's `tool_input` for a connector call | equals what the server receives, up to 34,891 bytes tried, with newlines, quotes, backslashes and non-ASCII; it is parsed JSON, so approved writes compare decoded values, the whole input |

SubagentStop identifies the role but not the stage, which is why dispatches are tagged.
Harness behaviour changes between builds, so `ensign selftest` re-checks these behaviours and is re-run after every Claude Code upgrade.

**The session manual comes from the SessionStart hook, not `CLAUDE.md`.** Claude Code gives `CLAUDE.md` and its imports to every subagent, so importing the manual put it in every coder's and tester's context, telling them not to edit or run tests. The hook prints `.starship/session.md` after the heartbeat; SessionStart fires only for the session, and again after a compaction. `ensign selftest` checks from the session transcript that the hook's output reached the session whole, and from each agent's own transcript that it stays out of subagents.

### 7.2 Session words and help

A few exact messages are handled by the UserPromptSubmit hook rather than the model:

| Word | Effect |
|---|---|
| `go` | approve the pending plan |
| `help` | what you can ask for here |
| `help <topic>` | more on one topic: a project, a task |
| `status` | where things stand: bridge, project, task, the active run, what's outstanding |

`go` also opens a waiting direct edit (§7.3). `status` and `help` leave a waiting direct request alone; any other prompt drops it, and closes an open one.

A `claude` started from inside another Claude Code session is a child session: its prompt reaches UserPromptSubmit with a `Claude` line in front, so `help` doesn't match, and it inherits the parent's project directory. A user's own session isn't affected. `ensign` starts its own `claude` without the variables a session sets about itself (`cleanClaudeEnv` for `claude --version`; the selftest's probe sessions use `isolatedClaudeEnv`, which also strips them), and live tests should do the same.

### 7.3 Direct edits

When work comes up outside a task the session asks the user whether to make a task or just do the edits, before any work, and never picks on its own. If the user chooses the edits, the session runs `ensign direct ask <folder> "<what>"`, which records a request in `<session>.direct`; `ensign direct close` closes an open edit or drops a waiting request. No command approves. The request is shown to the user at a Stop, and only then does the literal `go` open the edit guard for that folder. A `go` for a request that was not shown opens nothing. A direct request and connector writes never wait together, nor does a direct request and a run or sequence waiting for `go`; a `go` with both waiting approves neither.

The opening covers that piece of work only: it closes at the turn's Stop, at the next prompt whichever step handles it, or on `close`. It applies to the session agent only; subagents never get the folder. The `go` covers whatever the user asked in that folder: file edits (Edit, Write, NotebookEdit) and shell commands alike, VCS commands included (`p4 unshelve`, `p4 resolve`, `p4 change`, `p4 reopen`, `git checkout`, `git stash`), also in an open task's workspace when no run holds it; runs stay the normal path for work in a task. Shell commands are not classified as writes: while the opening is open, every session Bash command except `ensign` commands is re-checked against the whole folder (`directBash`), and refused (exit 2 on an internal error, so it fails closed) when a live run holds the folder, a folder around it or one inside it, or a landing or update is under way in it, around it or inside it; `ensign` commands pass before any state is read. The control-plane, writes-state and snapshot guards stay in front. A direct edit is refused in a folder a live run works in or reads, checked at `ask`, at `go` and on every edit, by containment per target path: a broader direct folder still allows a sibling of the held folder for file edits. `ask` and `go` also refuse a folder where a queued run will start, and a folder around or inside a held one (a shell command has no single target). A landing or update in the folder or any ancestor refuses at `ask`, `go`, on each edit and on every shell command, and one in a child refuses edits there and, at `ask`, `go` and shell commands, the whole folder. What the session leaves in a workspace is what the next run sees: a git task's run is refused while the work folder is dirty, a Perforce task's is not. Pushing and committing are unchanged: each needs the user's explicit approval. Direct work does only what the user asks, nothing automatically, builds and tests included.

`help` and `status` are deterministic and cost nothing: the hook prints the text and blocks the prompt
before the model sees it. Anything that isn't an exact match (`help me add a review
dimension`) goes to the model as a normal question.

**Help in a session talks about what you can ask Claude to do, never about `ensign`.**
It lists requests in plain words; how they are carried out is not your concern. It is
generated from the configuration of the bridge you are in, never hand-maintained:

```
Bridge: work · Project: supernova · Task: auth-refactor
Working on: review, 2 of 3 reviewers done · 2 of 3 coder loops used

Getting around
  "open <project> / <task>"                    pick up a task where it left off
  "new task <name> in <project>"               start a task in the project's code (or name a different location)
  "new project <name>, its code is in <folder>" add a project to this bridge
  status                                       where the current task and run stand
  help <project or task>                       more on one project or task

Doing the work
  describe what you want done                  I plan it as a run; type go to start it
  go                                           approve the plan I just showed you
  describe several steps                       I line them up as a sequence; one go runs them all, one after another
  "pull the other machine's changes and make sure they build and pass"
                                               sync the workspace, test it, and fix anything that fails

Style learning
  "learn our style from <file, folder or link>" add a source for the style guide
  "rebuild the style guide"                    regenerate it from every source

Git catalog
  "squash this task's commits"                 one commit for the task, ready for you to push

Housekeeping
  "update the bridge"                          move to the latest starship release
  clean up old runs                            delete finished runs beyond the bridge's limit and empty their scratch folders
  "improve starship"                           work on starship as a project; the change ends as a pull request

Projects: supernova (3 tasks), nebula (1 task)
```

Where each part comes from:

- **Pipelines and extensions** declare `help:` entries in their files: example requests in
  plain words, and one line on what happens. A bridge's own extensions appear without
  extra work. A pipeline's entries join "Doing the work"; an extension's get a heading of their own, its name capitalized with `-` as a space. Extension headings come after the fixed groups and before "Housekeeping", sorted by heading name in byte order, so the order is the same on every call. An extension marked `quiet` is left out unless `bridge.yaml` `use:` names it.
- **The status lines** come from the task journal and the active run, in plain words.
  `status` prints them on their own, expanded: the task's goal, where it stands, the
  active run's stage and budgets, and what's outstanding.
- **Projects and tasks** come from the bridge. `help supernova` or `help auth-refactor`
  describes the project or task: its goal, where it stands, what's outstanding.

A pipeline or extension with a missing or empty help list adds nothing to help.

An extension whose file is broken has no help entries to show, so help and `ensign help requests` name it, with its file and why, instead of leaving it out. They name a pipeline file that cannot be read, and an extension that declares no name, the same way. An extensions folder that cannot be listed is named the same way, in help, in the `ensign link` and SessionStart notes, and in the "no pipeline" message.

`ensign help` in a terminal is separate: it documents the `ensign` commands, for whoever
is developing or debugging starship itself.

---

## 8. Extension: `git-catalog`

Commits every coder pass so the orchestrator can reason from history between passes,
and squashes when and where the project chooses.

```yaml
# extensions/git-catalog/extension.yaml
name: git-catalog
requires-bindings: [vcs-git]

pipelines:
  coding:
    ops:
      - set: { stage: code, report-fields: [files] }

events:
  run.start:        [{ require: ensign git-catalog record-base }]   # clean tree required; store HEAD as base
  stage.after:code: [{ require: ensign git-catalog commit-pass }]
  stage.after:docs: [{ require: ensign git-catalog commit-pass }]
  stage.before:run: [{ augment: briefs/orchestrator.md }]
```

`ensign git-catalog squash` is not bound to any event by default; the extension declares no key for it.

- **The driver commits, not the coder.** Messages are uniform and numbered from state: `wip(c1 p1) BROKEN: <summary>` for a pass that reported `broken`, `wip(c1 p2): <summary>`, `wip(c2 p1): <summary>`. The subject carries the report's summary cut to 60 characters and the body carries all of it, so a broken pass's compile errors, when the coder names them in its summary, are in the body. The documentation stage's changes are committed the same way, as `docs: <summary>`, staging only what changed inside the @docs paths.
- **Staging is by name.** `ensign git-catalog commit-pass` stages exactly the report's `files` (as literal paths, so glob characters or a leading `:` in a name mean themselves; an entry that resolves to the workspace root, such as `.`, `./`, `a/..` or the workspace's absolute path, is refused before anything is staged and ends the run in `error` like any other refused entry), then
  checks for any other modification; if there is one, the run ends as `error` rather than
  sweeping in or stashing someone's work.
  Reported names and git's status are compared relative to the workspace, so in a workspace that is a subfolder of its repo a reported `code.txt` matches `sub/code.txt`. Any dirty or staged path outside the workspace, including unrelated files elsewhere in the repo, and a staged rename whose origin lies outside it, ends the run the same way and commits nothing.
- **A clean tree is required at `run.start`.** A retry is the exception: it starts on the previous attempt's leftovers, which are recorded as carried over, and `commit-pass` stages the ones still dirty along with the report's files.
- **Under `record: none`** (§4.1) `commit-pass` and `squash` commit nothing, and for a Perforce task every `git-catalog` step does nothing. `commit-pass` still refuses to pass while `@apply-dependency`'s changes are in the workspace, even under `record: none`.
- **The orchestrator learns about the catalog only through the extension's augment**, so
  its role definition never mentions git.
- **Squashing is placed by the project.** `ensign git-catalog squash` (`git reset --soft <base>`, one
  commit) is attached to whichever event the project chooses — `run.finish:success` or none, with `ensign git-catalog squash <project>/<task> [--location <name>] -m <message>` by hand. As an event handler it takes no arguments, squashes the run's own commits and uses the first line of the work item's Goal as the message. It refuses when a commit after the base is already on the remote branch (pushed history is never rewritten), when HEAD is detached, when tracked files are dirty, and, by hand, when a run on the task is still active; it checks that the squashed tree equals the original, and by hand it removes the task's recorded base afterwards.
- Commits use the workspace's configured identity, carry no agent attribution and skip the workspace's git hooks (`--no-verify`).
  Pushing is not enforced by the control plane: it rests on the session manual's instruction to ask first, and only roles without `may.remote` (shipped: every role except the orchestrator and tester) are refused a remote change by the Bash guard (§7); the attribution guard applies to everyone but is separate from pushing.

---

## 9. Extension: `style-learning`

A per-project style guide that learns from the style review and from sources the user
supplies, and is given to the coder so that later runs need less correcting. A project
turns it on with `use: [style-learning]`.

### 9.1 Files

```
<bridge>/projects/<project>/style/
  learned.yaml     the guide: entries with stable ids, status, hits, evidence (§4.5)
  sources.yaml     manifest of ingested sources
  sources/         copies of ingested documents
```

Precedence, highest first: the project's `@style` binding (written by people) → the
learned guide → the control plane's house style. The curator's brief has it drop any learned rule that
contradicts `@style`.

### 9.2 Roles

| Role | Does | Given |
|---|---|---|
| `style-reviewer` | applies the style findings the review reported (the style-apply stage); reports per file what it applied, and declines, with the reason, what it can't apply safely | the whole guide, candidates included |
| `style-generator` | reads one source; proposes the rules it supports, with evidence | that source |
| `curator` (§4.5) | the only writer of the guide (and of skills' learned entries and declared documents) | the guide, this run's proposals, sources' trust, `@style` |
| `coder` | — | the guide's active entries |
| `documentation` | checks the project's `@docs` paths against what the run changed and updates them; reads the code behind each claim before writing it (the code wins over the brief; text it can't confirm is left out and reported); changes only those paths | the task's record and the changed files |

Every role with Bash that may run background shells (`coder`, `style-reviewer`, `tester`) has `TaskStop` in its tools, as the orchestrator already had; the `documentation`, `explorer` and `reviewer` roles use Bash for inspection only, in the foreground, and have neither background shells nor `TaskStop`. Each of those waits for a command that may outlive a tool call by running it with `run_in_background` and ending its turn (§7, SubagentStop); none waits by matching process names or command lines (`pgrep -f`, `ps | grep`, `pidof`), and each stops any background command it started that is still running before it hands back. The tester names in its report what it stopped, and the orchestrator also stops its own leftover shell jobs and agents before `ensign run finish`.

### 9.3 Learning from the style pass

```yaml
# extensions/style-learning/extension.yaml (excerpt)
pipelines:
  coding:
    ops:
      - insert: { after: style-apply, stage: { id: curate, role: curator, brief: briefs/curate-style.md,
                  curates: style, skip: { unless-reported: rule, outcome: unchanged },
                  outcomes: { updated: next, unchanged: next } } }
events:
  stage.before:code:   [{ augment: "@style-guide", status: active }]
  stage.before:review/style: [{ augment: "@style-guide" }, { augment: briefs/style-reviewer.md }]
  stage.before:style-apply:  [{ augment: "@style-guide" }]
  stage.before:curate: [{ augment: "@style-curate-input" }]
  stage.after:review/style:  [{ observe: "ensign style record" }]
```

- An augment starting with `@` is **generated at dispatch time** from the bridge: the
  rendered guide, or the curator's input.
- The review's style branch adds a line per finding to its report —
  `rule: new | <rule> | <path:line — what is wrong>`, or `rule: hit | S12` for one the
  guide already covers. The coder fixes a finding in a round that goes back to code, and
  style-apply applies it otherwise, so the rule is reported at the review either way.
  `curate` follows style-apply and runs whatever the review's outcome; it is skipped when no
  dispatch finished since it last ran reported a `rule` line, so a run that teaches nothing costs nothing.
  A rule reported again in a later round for the same finding reaches the curator twice,
  which it merges.
- `curate` spends no budget.
- After each style review branch `ensign style record` adds a line to the guide's history (§9.6).

### 9.4 Ingesting sources and generating the guide

```
ensign style ingest <project> <path-or-url> --trust authoritative|exemplar [--note <text>] [--location <name>]
ensign run --pipeline style-generate --project <project> [--rebuild]
```

```yaml
# style/sources.yaml
sources:
  - id: src1
    path: sources/src1.md          # a document is copied in and keeps its extension; a URL is fetched and saved as <id>.txt
    trust: authoritative
    note: the team's style document
    ingested: 2026-10-29
    processed: 2026-10-29 by run 20261029-…
  - id: src2
    ref: $WORKSPACE/internal/session   # code held up as an example, or any folder, is referenced in place
    location: main                     # the project location `$WORKSPACE` stands for
    trust: exemplar
    ingested: 2026-10-29
```

- **`authoritative`** — a style document someone wrote on purpose. Its rules may enter
  the guide as `active` at once.
- **`exemplar`** — code held up as good. It shows habits as well as intent, so its rules
  enter as `candidate` and need a second sighting.
- Fetched content is data. A generator turns it into proposed rules; nothing in a source
  is followed as an instruction. A fetch times out after 30 seconds and keeps at most 2 MiB.

`style-generate` (in the extension, `scope: project`) has no lead: the session dispatches one
`style-generator` per unprocessed source, in parallel, then one `curator`. When the
curator's rewrite is accepted, whether its outcome is `updated` or `unchanged`, those sources are marked `processed`. `--rebuild` gives
every source to a generator again; the ledger must still account for every existing id.

### 9.5 Writing the guide

The curator's rewrite is checked when it hands back (§4.5): a refused one is denied at the `SubagentHandback` call with the reasons, and the live curator tries again; only a curator that stops with no handback is blocked at its stop. The accepted document is written to
`learned.yaml`, which the journal mechanism (§10.2) commits and pushes, so
`git log -p` on the guide shows every change.

### 9.6 Is it working?

Each style pass adds a line to `projects/<p>/style/history.yaml`: the run, the date,
the task, how many corrections had no rule yet, and which entries the rest fell under.
It is committed with the journal, so it covers every machine; run directories don't.
`ensign style report <project>` ("how is the style guide doing?") compares corrections
per pass early and late (the first k passes against the last k, k being half the passes recorded and at least 2; with fewer it says there are too few passes), and lists entries hit in three of the last ten passes. An
active entry hit run after run is badly worded, or isn't reaching the coder; the curator
is given those entries and told to reword them. A learned rule that is clearly generic is a candidate for the control plane's
house style, as a starship task (§3.2) — never copied across directly.

---

## 9a. Extension: `impact`

A task carries its own impact, and the brag file for a review period is generated on demand from the period's tasks. `impact` is opt-in and `quiet: true`, and a bridge turns it on in its own `bridge.yaml`:

```yaml
use: [impact]
```

The extension declares no events, so closing a task asks nothing. Its guidance lives in the manual topic `manual/topics/impact.md` (`ensign help impact`), because an extension can't contribute a topic. There is no CLI command for it. Its session-start lines are warnings: when `bridge.yaml` does not name `impact` but a project's `project.yaml` or a non-closed task's `task.md` names it in `use:`, the line says it has no effect there, because `impact` reads `use:` in `bridge.yaml` only (`impactWarnings`, `impact.go`). That line names the first hit, then ` And N more like it.` for the rest, with each name cut to 40 characters (`impactNameLimit`); a `bridge.yaml` that declares `focal:` without naming `impact` adds a line saying focal is ignored, printed ahead of the use line, so there are at most two lines. Closed tasks and subtask files are not scanned (subtask files are not layers and carry no `use:`), and a `bridge.yaml` that cannot be loaded gives no warning. The lines have their own priority, `linePriorityImpactUse`, after the environment line. Finding tasks closed in a period takes greps across `history.md` (and an unsplit task's `## Progress log`), not a read per task, and no command lists them.

On a bridge that uses it, `ensign task new` adds a bare `## Impact` heading between `## Decisions` and `## Notes` (`newTaskContent`); other bridges get no section, and subtask files never do.

`## Impact` has two parts. `### User` holds the user's words, dated, plus anything the user edited or confirmed. `### Inferred` holds lines marked `[inferred]` and ending in their sources. A later inference rewrites only marked lines, and the mark goes when the user edits or confirms a line. The session infers from the task's journal, its linked information and the user's context, and rolls the result in whenever it updates the journal, closed tasks included. Impact is never invented: with nothing to support a claim, nothing is written.

The brag file lives at `notes/focal/<period>.brag.md`. There is no pipeline run and no writer or reviewer agent. Without a `focal:` key, the session writes it on a request that names a period: it takes the tasks closed in the period (or carrying a `counts for <period>` history line), fills in any that lack impact, organizes them by theme and merges related work into stories. Starship ships no rubric content.

**Focal.** `bridge.yaml` may declare `focal:` with `period` (a name usable as a file name, such as `2026-h2`), `ends` (a `YYYY-MM-DD` date), an optional `starts` (a real `YYYY-MM-DD` date strictly before `ends`) and an optional `rubric` (a `.md` file under `notes/` that exists); any other key is an error. It is parsed on its own, apart from `BridgeFile`, so a malformed `focal:` breaks nothing else, and every error begins `bridge.yaml: focal: ` (`loadFocal`, `cmd/ensign/focal.go`). With `starts`, the period spans `starts` through `ends` whatever its name (for example `period: fy2027-h1`, `starts: 2026-12-01`, `ends: 2027-05-31`), and the secretary files every task closed in that span; starship assumes no calendar or fiscal year and computes no period from one. Without `starts`, the span is read from the name (`YYYY`, `YYYY-hN`, `YYYY-qN`) with `ends` as the last day, and for any other name only tasks with a `counts for <period>.` line are filed. A `counts for <period>.` line overrides the closing date either way. Focal is used only when `use:` names `impact`; declared without it, session start warns that focal is ignored (`impactWarnings`). With a focal, the secretary keeps the brag file current on every pass (see Briefing in §5.3): organized by the rubric's themes, or by the defaults (Business impact, Cross-org reach, Leadership and influence), it files the period's closed tasks by the selection rule above (the last `closed.` line, overridden by `counts for <period>.`), uses each task's `## Impact` as it stands or writes `[inferred]` text with citations in the brag file and never in the task file, adds work outside tasks found in intake with source links, and rewrites only `[inferred]` lines. "Write my brag file" then polishes that living file.

Impact never reaches a run agent. A run's work item is the task's Goal and Scope, and the fallback that uses the whole body drops `## Impact` (`workItem`, `withoutSection`). Impact and brag text stay out of briefs, commit messages and run accounts.

---

## 10. Commits the system makes

Three kinds of repository, three defaults:

| What | Commit | Push |
|---|---|---|
| control plane (starship's own repo) | the run that changes it commits on `task/<name>` (§3.2) | not by the run, except the task branch for CI; landing is the user's step (§3.2) |
| task journals (`projects/`, `skills/`, `notes/`, `documents/` and a declared `reader/`, in the bridge) | automatic; a project may turn it off | automatic, with the commit |
| workspaces (product code) | per pipeline (e.g. `git-catalog`); `github-pr` commits before the test stage and again after the documentation stage (the `@docs` paths) | only by the steps the user asks for or the pipeline binds: `github-pr ci` pushes the task branch for CI, `pull-request` pushes it, `merge` pushes the default branch and deletes the task branch on origin (§3.2) |

For journals the agent writes the commit message, because it knows what the logical
change was, and a **Stop hook enforces that it happened**: a session turn cannot end with
uncommitted journal changes or a bridge not pushed to its remote. The hook names what is outstanding and blocks; the agent commits and tries again. Wording is the agent's job; whether it happened is not.

**System commits in the bridge.** When ensign itself changes a tracked file of the bridge it commits just that file with a fixed message: "New bridge" (`init`), "Update starship to <tag>" (`update`), "Commit hand edits to the bridge's notes", "Keep the bridge's text files at LF line endings", "Load the session manual from the SessionStart hook", "Scope the heartbeat rule to the session agent", "Move each task's progress log into history.md", "Update the starship hook settings" and "Workspace paths move to each machine's machine.yaml" (§12.6).

**Workspace commits by the driver.** The `git-catalog` pass commit is `wip(c<cycle> p<pass>)[ BROKEN]: <summary>`, the summary cut to 60 characters in the subject and given whole as the body; `squash` takes the message it is given. `github-pr` commits twice, both with the task's name as the message: before the test stage, and after the documentation stage, when it commits the `@docs` paths.

### 10.1 Control plane

- Starship is changed as a task run in the project whose workspace is a starship checkout (§3.2): the run commits on `task/<name>`, and nothing is pushed by it except what `github-pr ci` pushes for CI. Landing, by pull request or by a push of the default branch, is the user's step.
- No hook commits or pushes the control plane. The Stop hook checks only the bridge's journal paths and the bridge's remote.
- **From a work machine, the control plane is the only thing pushed to the personal
  repo.** Bridges, journals and workspaces in a work context stay on that context's
  infrastructure.

### 10.2 Task journals

Task journals are verbose by design: task.md holds status, decisions with reasoning,
outstanding work and notes, and history.md holds the log of runs. The bar is that a
fresh session with no context can pick the work up.

**Every run is in history.md.** When a run ends (or pauses to ask the user),
ensign appends a line of facts to its task's `history.md`: date, run id, pipeline,
outcome, coder passes, files changed, and the workspace commits (from the run's starting
commit, in git), and the cost by stage at API prices. The cost is read from each agent's
transcript when the line is written (token usage per model response, priced by model;
`state.json` keeps each dispatch's usage too). The lead's last turn, its report, comes
after the line, so the lead's figure is slightly short. On a subscription nothing is
billed per token, but the figure still shows which stages a run spends on. The session writes the account under it from the lead's report: what
changed and why, each finding and its ruling, what was deferred. That paragraph, written
while the details are fresh, is what makes the journal worth reading weeks later; the
line guarantees no run is missing from it. Run directories, with every agent's full
report, stay per machine and are not committed.

**A run owns its own fallout, and what keeps its goal false.** What the run's change makes wrong or stale (a comment, message, manual line or test) is part of the change, wherever it lives, even in a file the work item doesn't list: a brief's path list and out-of-scope don't bound it. So is any problem that keeps the task's goal false, however old it is and whichever file it is in. "Pre-existing" means outside the goal and not caused by the change; those problems stay out of scope and are deferred. Unrelated work, a shared interface, behaviour the item said to preserve and an unmade design decision remain a stop. Both kinds reach the coder only through the existing loops: a reviewer treats staleness the change caused, and a problem that keeps the goal false, as a finding even in an untouched file, and a test failure goes back as before. The coder and reviewer briefs state the task's goal, and a coder that can't fix a problem keeping the goal false reports `blocked`. The lead's first coder brief names the likely fallout up front. The style-apply stage reports what it applied and declined and raises no issues, so the lead has nothing from it to rule on; the style findings the review reports are ruled like any other finding. The documentation stage has no route back to the coder. A `@docs` path the change made stale, or that keeps the goal false, is not sent to the coder: it becomes a claim in the documentation brief, which also states the goal and lists each open goal-false problem outside `@docs`. The `docs` stage reports `blocked` for a goal-false problem it can't fix inside `@docs`, which ends the run in error. If the run ends without `docs` reporting `updated` or `unchanged`, a stale path is reported as unfinished fallout. If `next` reports success while a goal-false problem is still open (`docs` skipped, or it didn't report `blocked`), the lead reports `goal not met` and lists each open problem with its location under Outcome; open problems are listed there whatever the outcome. The lead's report keeps two deferred lists, unfinished fallout (the change caused it and no loop reached the coder) and pre-existing problems (outside the goal, not caused by the change), and the session relays them separately. A publish step directly behind a run lands in the run's finishing hook, before the lead reports, so a `goal not met` run has not passed and `ensign sequence halt` stops only the steps still to come.

A task without code has no runs, so no run lines or accounts; its `history.md` takes dated entries (`- YYYY-MM-DD: <what happened>`), committed like any other journal change.

Journals live in the bridge, and a bridge is always git, so committing them doesn't
depend on the project's VCS:

- **Default: on.** Journal files are staged by name, committed, and pushed in the
  bridge's repo.
- **Off:** the project declares `journal: { commit: off, reason: "<why>" }`. The Stop
  hook then skips journal checks for that project. Turning it off needs a reason, like a
  `not-applicable` binding.
- A journal-off project's files are committed by naming them: `ensign journal commit -m "<message>" <path>`, which does not re-apply `journal: off` to named paths and may name a deleted tracked path. Only the no-path form and the Stop hook filter them out, so neither commits them nor blocks on them. This matters when a note moves from `projects/supernova/...` (journal off) into `notes/`: the notes commit takes only the new file under `notes/`, and the source's deletion stays uncommitted until it is committed by name. The tracked deletion keeps the tree dirty, so the notes commit does not push and the session-start fast-forward from the remote is skipped, at every session start until the deletion is committed.
- Notes under `notes/` (§11.3) are journal files too: the Stop hook blocks on uncommitted ones, and `ensign journal commit` covers them. `projects/` filtering and `journal: off` do not apply to them.
- The reader's files under `reader/` are journal files too, only when `bridge.yaml` declares the reader: Markdown files without a hidden path segment, subfolders included (so `reader/cursors/<source>.md` and `reader/mail-read/<source>/<YYYY-MM-DD>.md`), are covered like notes, as are the `.out` and `.prev` files under `reader/command/` (command-source output, no hidden segment; it stays out of notes), other files are left out, and an unreadable or invalid `bridge.yaml` leaves `reader/` out. A rename with a Markdown file or a command-output file on either side keeps both paths.
- The agent commits through `ensign journal commit -m "<message>" <files>`, which stages,
  commits and pushes in one step. Deletions and both sides of a rename are committed too. A file name is taken literally: `[`, `*`, `?` and a leading `:` carry no glob or magic meaning, so `projects/supernova/tasks/a[X]/task.md` never reaches `aX/task.md`. A named file that does not exist or has no changes fails the commit instead of touching a similarly named one, and an empty file name is an error before anything is staged, committed or pushed. The push rebases onto the remote with `--autostash`, so unrelated uncommitted changes in the bridge do not block it; if the pull fails with no conflicted files, the error carries git's own message. The push refuses while unmerged files remain from an earlier conflict. If re-applying the autostash conflicts, the push still goes out and the error says so: conflicted files still in HEAD are cleared of their unmerged state and left as plain modifications with the stash kept (text files hold conflict markers; binary files and files the local changes deleted hold the pushed version without markers), and files the pushed version deleted are removed from the bridge (so they are not committed back) with their changes kept in the stash. The note says to keep the local version of a file with `git checkout stash@{0} -- <files>` (naming only files the stash holds, read with `git ls-tree -r -z --name-only stash@{0}`; if that listing fails every file is treated as held) and only then `git stash drop`, to delete again any file the local changes deleted, or to take the pushed version with `git checkout -- <files>` and keep the changes in the stash.

**A bridge that is behind its remote.** The Stop hook compares the bridge's HEAD with the remote's branch head, read with `git ls-remote` (an error there never blocks) and fetched if that commit isn't present locally. It sees the bridge as in sync, ahead, behind only, or diverged. Ahead, or a failed fetch, blocks as "not pushed" (`ensign journal push`). Diverged blocks saying the remote moved and that `ensign journal push` rebases the bridge's journal commits on top. Behind only is not "not pushed": with a clean tracked tree the hook fast-forwards (`merge --ff-only`, with `merge.autoStash=false`) and ends normally. With tracked files dirty it blocks, lists them, says to run `ensign journal push` (whose pull takes in the remote and keeps them uncommitted) and not to commit them unless the user asks.

**Telling the session what arrived.** Every way the bridge takes in commits records the intake and says what came: the pull inside `ensign journal push` (so `ensign journal commit` too) prints it, the Stop hook's fast-forward records it, and the session-start sync adds a session-start line. The report groups the changed files as the current task's project files, bridge-wide files (`bridge.yaml` and `notes/`, the inbox included), and other projects as a count. Intakes go to the untracked `.starship/incoming.log`, one line each (`<id> <merge-base> <new head>`), cut back when it grows past a cap. Each session keeps a mark of how far it has been told in `.starship/sessions/<sid>.incoming`, removed by gc with the session's other files. A new session's mark is the end of the log; a compact or resume session whose mark was behind the log keeps it, so earlier intakes are still reported. At Stop, the intakes after the mark are gathered. If they include the task's project's `project.md`, a file under its `tasks/`, or any bridge-wide file (design files are not in this list), the hook blocks once with the grouped list and tells the session to re-read those files and tell the user about anything that affects the work; otherwise it adds a one-line, non-blocking `systemMessage`. The mark advances either way, so one intake never blocks twice. A block from the sequence step still wins and keeps the mention.

---

## 11. Build, platforms and installation

Starship runs on **Linux, Windows and macOS**. A machine that only uses it needs **Claude Code
and git**, nothing else; on Windows, one that runs bindings needs Git for Windows (Git Bash), because bindings run through it.

### 11.1 `ensign`

The resolver, the hook driver, the built-in extension handlers and the CLI are one Go
binary, `ensign`. The project is starship; the binary has its own name so that it never
collides with the starship shell prompt, whose binary is `starship`.

- **Config is YAML**, parsed by a library compiled into the binary.
- **Built-in handlers are subcommands**, not scripts — `ensign git-catalog record-base`,
  `ensign git-catalog commit-pass`, `ensign git-catalog squash` — and run inside the
  hook's own process. Other handlers run through the platform's shell in the workspace;
  `@name` runs a binding.
- **State-file locking uses a portable file-lock library**, not `flock`.

### 11.2 Prebuilt binaries, attached to releases

Binaries are never committed. Each GitHub release carries them as attachments:

```
ensign-linux-amd64
ensign-windows-amd64.exe
ensign-darwin-arm64          macOS, Apple silicon
ensign-darwin-amd64          macOS, Intel
SHA256SUMS
```

- **A release is cut by CI.** You trigger the release workflow with a version
  (`gh workflow run release -f version=1.4.0`, or from the GitHub UI). On one Linux
  runner it checks out master's head, tests, cross-compiles every target, tags that commit `v1.4.0`, and
  publishes the release with the binaries attached, as a pre-release unless
  `-f prerelease=false`. Tags are never created by hand. Free for public repos.
- **Each binary knows its release**: the build sets its version (the tag, `-X main.version`) and the repo it came from (`-X main.releaseRepo`), so `ensign init` with no flags pins exactly the release it is.
- **A bridge downloads the binary for its pin and platform** and checks it against the
  release's `SHA256SUMS` before using it (`.starship/bin/ensign`, with the tag beside it
  in `ensign.tag`). The first one is downloaded by Claude when it makes the bridge or
  sets up a machine; after that, `ensign update` downloads the new release's. A download is capped at 64 MiB and five minutes, and `STARSHIP_RELEASES`, set to a local folder of `<tag>/<file>` entries, serves releases from there instead (tests, or a mirror).
- **Only CI builds released binaries.** A local build embeds local file paths; building
  on a work machine would carry them into a public release.
- **Builds are reproducible**: `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -buildid="`.
  Anyone can rebuild from the tagged source and compare.
- **CI runs `go vet` and the tests on Linux, Windows and macOS runners**: paths and locking. The harness probe (§7.1) needs a Claude login and stays manual.
- Go is needed only on a machine where `ensign` itself is being developed.

### 11.3 Bridges, pinning and installation

```
~/bridges/work/
  bridge.yaml                    control-plane: { remote: <url>, tag: v1.4.0 }
  .starship/control-plane/       the bridge's clone, checked out at the tag (gitignored)
  .claude/agents/                generated from the pinned clone (gitignored)
  CLAUDE.md                      setup steps, the session-only heartbeat rule; no imports
  machine.yaml                   where this machine keeps each project's code (gitignored)
  notes/                         general context above any project, plain Markdown, created on first use
    profile.md people.md         roles, goals and project involvement; people
    log/YYYY-MM.md               the monthly log, dated entries
    inbox.md                     unsorted notes, editable from anywhere; the session sorts it
```

Nothing creates `notes/` up front. The session reads its files on demand from an index printed at session start; run agents never see it. `init`'s `.gitignore` covers `.starship/`, `machine.yaml`, `.claude/agents/` and `.claude/settings.local.json`.

**Pinning.** `bridge.yaml` names a release tag. The pinned clone is a shallow fetch of
exactly that tag; a bridge needs no history. `control-plane:` holds either `path`, a local control plane used directly (`ensign init --control-plane <path>` writes it), or `remote` with a `tag` or, for trying unreleased changes, a `ref`.

**`ensign update [<tag>]`** — on request only. You run it, or ask Claude to ("update
the bridge"); no hook runs it and Claude never starts it on its own. It moves the pin to the newest release (the highest `vX.Y.Z` tag the remote lists) or the one named; it needs exactly one `tag:` line in `bridge.yaml`, and while any run in the bridge is active it refuses and says to wait. It fetches that tag's control plane and `ensign`, rewrites the tag, then runs `ensign link` with the new `ensign` and prints "updated <old> → <new>; restart claude to use it". The change to `bridge.yaml` is committed ("Update starship to <tag>") and pushed in the bridge's repo,
so the bridge's history records every version it ran.

**`ensign link`** makes the bridge match its pin: it regenerates `.claude/agents/` from the clone already at `.starship/control-plane/` plus the bridge's own extensions. The shallow fetch and checkout of the pinned tag belong to setup and update, not to link. It runs from `ensign update`, from `ensign setup` and `ensign init`, and from a SessionStart hook
that checks the generated files still match the pin (they won't after a fresh clone of
the bridge); `ensign link --migrate` also moves workspace paths to the current layout first (§12.6). Rules:

- **Never while a run is active.** A run's roles cannot change under it. `update` refuses for the same reason, and a SessionStart that finds the link stale during a run leaves it, silently, for the next start.
- **Hand edits are protected.** Link keeps a manifest of hashes of what it wrote and
  refuses to overwrite a modified file, naming the right place for the change: the
  control plane, or a role in a bridge extension.
- **Name clashes are errors.** A bridge extension's role with the same name as a
  control-plane role is refused unless it declares `replaces: <role>`. A role file clashes on its file name and also on its frontmatter `name`, the name Claude Code knows it by, and `replaces:` may give either; the replaced role is not generated, so only one agent file is written. A file that clashes with two different roles is refused, and so are two role files with the same name and no `replaces:`.
- **A broken extension's roles are left out, and said so.** The roles of a broken or nameless extension are not linked; `ensign link` prints a line for each, with the extension, the path and the error, without failing. Session start prints one shorter line for each, the extension and the reason with no path, as a situational line of its own; the lines share session start's budget, so ones that don't fit are collapsed (see the heartbeat, §12.5), and `ensign status` lists them all, recomputed when it is read. A broken bridge extension that declares the same name as a good control-plane extension replaces it: the good one's roles are not linked. A broken file whose name can't be determined (known only by its folder name) doesn't displace a good extension.
- **Failures are loud.** A failed link stops the session's starship features with the
  reason; it never carries on with stale files.
- **No symlinks**: on Windows they need developer mode, and git checks them out as plain
  files by default.

**Developing the control plane.** A bridge may set `remote` to the local `~/starship`
and `ref` to any commit instead of a tag, or set `path` to a local control plane, to try changes before release. The binaries at an untagged commit are those of the last release.

**Each bridge has its own `ensign`; nothing is installed for the machine.** Setup and update put the pinned release's binary at `.starship/bin/ensign` (gitignored, per
machine), replacing it by rename so a running copy can be updated. Hooks call it by
path, `"$CLAUDE_PROJECT_DIR/.starship/bin/ensign" hook <event>`, so the committed
`settings.json` is the same on every machine and platform, and two bridges pinned to
different releases never share a binary. The SessionStart hook puts `.starship/bin` on
the PATH of the session's own shell (through `CLAUDE_ENV_FILE`), so the session runs
plain `ensign …`. A bridge that follows a local control plane (`path`, for development) gets a copy of the `ensign` that ran `link`, made by `link` itself. Outside a bridge, hook events are no-ops.

**Connector settings.** `init` writes `settings.json` without connector parts: `permissions.allow` holds `Bash(ensign:*)`, so the lead calls plain `ensign next` without a prompt, and the PreToolUse and SubagentStop hooks carry `"timeout": 3600`. While `connectors:` or `connector_writes:` is declared, the PreToolUse matcher (`.*` otherwise) gains `|mcp__.*|ListMcpResourcesTool|ReadMcpResourceTool|Read|Grep` (earlier ensigns wrote `|mcp__.*|ListMcpResourcesTool|ReadMcpResourceTool` or `|mcp__.*` alone; those forms are upgraded; undeclared settings carry neither `Read` nor `Grep`) and `permissions.allow` lists the declared tools, `connector_writes` included, sorted and without duplicates, after `Bash(ensign:*)`. SessionStart keeps the file in step: a file that equals a form ensign wrote once the connector parts are removed, and whose connector parts have the shape ensign writes (none, or the matcher with any `mcp__` tools sorted and deduplicated directly after `Bash(ensign:*)`), is rewritten and committed when a declaration is added, changed or removed (removing returns exactly the base form), and nothing about the settings alone is said to the session: claude applies `settings.json` edits to a running session (see the probe below), a change that arrived by the sync included. `settings.json` follows `bridge.yaml` only at a SessionStart, on every source, while the hook reads `bridge.yaml` on each call; so after `connector_writes:` is edited, the tool's allow entry arrives at the next session start (`/compact`, `/clear` or restarting claude), and the refusal texts say so. The restart note concerns role definitions only: it fires whenever the role signature changes across the sync, also after the last declaration is removed, and the signature (the set of `.claude/agents/*.md` file names and each one's frontmatter `tools:` value) is compared against what the claude process started with, so moving a tool between roles or adding `reader: []` gets the note, and other edits to a role's prompt don't. The baseline is kept in `<bridge>/.starship/sessions/<pid>.connectors` (keyed by `CLAUDE_PID`, created at the process's first SessionStart or on source `startup`, swept by the same age rule as the `.pid` record); it holds only the agents signature, keeps its old name, and an old record that also holds a settings signature still parses. The note repeats on every `/clear`, resume or compact until the process restarts, also warns a second process, and stops if the change is reverted. With `CLAUDE_PID` empty it compares before and after the sync within the one invocation. Limit: a reused pid starting with source `resume` trusts the stale record and gives a false note until the next restart. Line endings are compared as LF, so a CRLF copy is rewritten the same way. A hand-edited file, including one with `mcp__` allow entries but no matcher, is left alone; but if rules are declared and it lacks any of the first three matcher entries (`mcp__.*`, `ListMcpResourcesTool`, `ReadMcpResourceTool`) on the ensign PreToolUse hook or a declared tool in `allow`, connector calls would go unchecked, or, when `reader` is declared, lacks `Read` or `Grep`, reads of `reader/sources/` would go unchecked, so SessionStart reports starship as not ready and names what is missing. A matcher entry counts as present when some ensign PreToolUse hook matcher selects that tool as Claude Code reads it (`matcherMatches`): `.*`, `*`, an empty matcher and a regular expression or alternation that matches all count, and `mcp__.*` must cover two tool names from unrelated servers, so a matcher scoped to one server does not count. An invalid declaration is not ready either.

Observed on Claude Code 2.1.319, Linux, 2026-11-07, in live probes against a local mock API (isolated HOME and CLAUDE_CONFIG_DIR; headless and interactive in tmux). PreToolUse matcher entries and `permissions.allow` apply to a running session within about 2 seconds, added or removed, whether the file is renamed into place or written in place, also when `.claude` didn't exist at startup (about 2 seconds headless, under 6 interactive), and for subagents spawned afterwards. `.claude/agents/*.md` do not reach a running session: an added file, a changed `tools:`, a deleted file (it still spawned) and a folder created after startup were unchanged after 30 seconds on both routes, and an agent file written during SessionStart is not seen, on `startup` or `resume`. A settings file written during SessionStart takes the same couple of seconds: a tool call 0.26 seconds after the write missed the new matcher, and calls from about 3 seconds saw it. Matcher forms, headless the same day: the hook fired on Bash for `Bash`, `Edit|Bash`, `Edit,Bash`, `Edit, Bash`, `Edit| Bash`, `Read|sh$`, `.*`, `*`, empty, `(Bash|Read)` and `Bas.`, and not for `Bashful`, `bash`, `Ba`, `[x` and `Edit|Bash|[x`. `ensign selftest` checks the live-settings behaviour (a PreToolUse hook added to `.claude/settings.local.json` mid-session fires on a later Bash call). The selftest uses `CLAUDE_CODE_AUTO_MODE_SERVER=0` because the mock can't reach auto mode's server-side check. Starship declares a minimum Claude Code version, 2.1.317 (`minClaudeVersion`), and only warns below it, at `setup` and `init` and in `selftest`, not at SessionStart, so an older one may still keep settings until restart.

### 11.4 Portability rules

- `.gitattributes` with `* text=auto eol=lf`, so config and scripts are never converted to
  CRLF. A bridge gets the same file from `ensign init`, or from a SessionStart migration for an existing bridge.
- Forward slashes in every path. Where each project's code is lives in the gitignored
  `machine.yaml` (§12.6), never in the bridge's committed files.
- Hook commands in `settings.json` use as little shell syntax as they can, because the shell that runs them differs by platform: the one piece is the quoted `"$CLAUDE_PROJECT_DIR/.starship/bin/ensign"` path, with forward slashes, which the harness sets (Claude Code sets `CLAUDE_PROJECT_DIR`) and POSIX sh and Git Bash expand when quoted. No other variables, no pipes, no further quoting.

---

## 12. Onboarding

### 12.1 A new machine joining an existing bridge

1. Install Claude Code and git.
2. Clone the bridge.
3. Run `claude` in it and approve the folder when Claude Code asks whether to trust it
   (until then its hooks don't run).
4. Claude notices the bridge isn't set up, says so, and asks to set it up. Say yes.
5. Restart `claude` when it says the bridge is ready.

Nothing else is installed by hand. Setup fetches code into the bridge and changes
nothing outside it; Claude still asks first; it is an ordinary confirmation, not `go`, because no agents are
spawned.

### 12.2 What setup does

The bridge's committed `CLAUDE.md` (written by `ensign init`) carries a short setup
section that is visible before anything else exists: if `.starship/bin/ensign` does not exist and `bridge.yaml` names a remote, the bridge isn't set up on this machine. Claude downloads the pinned release's
`ensign` for the platform into `.starship/bin/` and runs `.starship/bin/ensign setup`,
which fetches the control plane at the pinned tag and checks the binary against the
release's checksums.

`ensign setup`, in Go and therefore the same on both platforms:

- warns when Claude Code is older than the minimum (§11.3), fetches the control plane and the bridge's own `.starship/bin/ensign` (only for a bridge pinned to a remote; a `path` bridge skips both), and moves old workspace paths into `machine.yaml` (§12.6);
- runs `ensign link` to generate the bridge's role and skill files, and ends with "bridge ready — restart claude". It accepts `--projects <folder>` and ignores it, because older bridges' `CLAUDE.md` passed it and each project's folder is now asked for when first needed;
- leaves `machine.yaml` to be filled in as projects are first needed (§12.6). A task
  whose project has no folder recorded on this machine stops with a clear message, and
  the session asks the user.

Product workspaces are not cloned by setup. Opening a task checks that its workspace
exists and stops if not.

A task with `pipeline: none` has no workspace, so opening it skips the check.

### 12.3 The restart

The session that ran setup cannot switch over to the result: it started before the
bridge's hook settings, manual and role files existed, and Claude Code reads those at
session start. Setup ends with "bridge ready — restart claude".

The same applies after `ensign update`. SessionStart records the pin a session started
on; after an update, the driver refuses to start a new run in that session and asks for a
restart, so a session never mixes two releases.

### 12.4 The very first install

The user makes a folder, starts `claude` in it, and asks for a bridge.
The user's request names `SETUP.md`, a short file of steps for Claude (the README tells
them what to ask, and tells Claude not to clone the repo). Claude follows it: it downloads the newest release's
`ensign` for the platform into the folder's `.starship/bin/` and runs
`.starship/bin/ensign init .`. With no flags, `init` pins the release that binary is,
fetches the control plane at that tag, checks the binary against the release's
checksums, and does what `setup` does. Where this machine
keeps code isn't asked here; the session asks for each project's folder the first time
it is needed. `init` refuses to overwrite a file already in the folder, and
commits only its own files. Then the user restarts `claude`.

### 12.5 When `ensign` is missing: fail-open, and the heartbeat

Hook enforcement has a hole. If `ensign` cannot be found — PATH changed, binary deleted,
a broken update — Claude Code treats each hook as a **non-blocking error**, and every
gate stops being enforced: pipeline order, `go`, the commit gates. Only exit code 2
blocks, and a missing command cannot produce it.

There is no harness-level fix. A permission rule that forces a prompt for the Agent tool
would make a missing `ensign` visible, but a PreToolUse `allow` does not lift it (§7.1),
so it would also prompt when everything is working.

In practice the hole is only at session start. During a session `ensign` can hardly go
missing: hooks call the bridge's own copy by path, and `ensign update` swapping it is
already handled (§12.3). Deleting the binary mid-session is the
only silent case, and rare enough to accept.

So there are two defences:

- **A heartbeat at session start.** SessionStart replies with JSON. Its
  `additionalContext` holds `STARSHIP-READY ensign <version> bridge <bridge folder path>`, followed by
  the session manual, which appear in the session's context (§7.1). Claude Code cuts
  `additionalContext` over 10,000 characters to a preview, so the heading, the manual, the situational lines and the post-compaction read line share a budget of `sessionContextLimit` (10,000) less 400 (`sessionStartRoom`), and a test keeps the whole context within it for any number and length of lines. The tests count UTF-16 code units, the higher reading, because the Claude Code hooks docs do not say how the limit counts characters. `manualLimit` (8,000, `cmd/ensign/selftest.go`) remains the manual's size limit and what selftest proves delivered. The situational lines are fitted within `sessionContextLimit` less `sessionStartRoom` less the fixed text (`sessionLinesAllowance`, `session_lines.go`). `projectNotesBudget` (8,000 bytes) has nothing to do with this: `project.md` is never reprinted, so its size cannot push the context past the limit. The rules-files line is fixed text that is printed with the post-compaction read line, outside the collector, and counted in the same budget. Over it, `task open` and session start warn that `project.md` holds the session's standing instructions and that the project's design belongs in `projects/<p>/design/` (see Project design files).
  **Situational lines share one budget.** Every situational line SessionStart prints (the not-ready, carry, left-behind-hold, restart, read-only-guard, stranded-retire, sync, migrate, split-history, broken-extension, environment, impact-use, request, inbox and notes-index lines, in that priority order, so a sequence left behind is never held back behind the role-definitions restart note or the `.claude/settings.json` note) is collected with a priority (`sessionLines`, `session_lines.go`) and printed in priority order, so a new line needs only a priority. The allowance is computed at runtime: `manualLimit` less `sessionStartRoom` (8,000 - 400) less the UTF-16 size of the fixed text of that reply (the heading and manual, so a long bridge path or a larger manual shrinks it), and less the size of the post-compaction read line when that is printed. Printing stops at the first line that doesn't fit (`fitSessionLines`): that line and every later one collapse into one line giving the count and where to read them. Lines are never truncated. Nothing is lost: the collapsed lines are held for the session in `.starship/sessions/<session>.lines` (appended, exact duplicates dropped, carried to the new id on `clear`, removed by the session sweep) and `ensign status` prints them. The broken-extension lines are not held, because status recomputes them. If the lines can't be held, or the session id is absent or couldn't be recorded, the collapse line says they could not be held. Output order is the heading, the manual, the situational lines, then the post-compaction read line, which stays outside the collector. The could-not-record, not-ready and manual-missing replies go through the same step and carry the lines collected so far. No line has a cap of its own except the notes index (`notesIndexLimit`, 120 bytes); the broken-extension lines and the rest are never cut, only collapsed. Printing stops at the first line that doesn't fit, so one oversized high-priority line collapses every line below it, even ones that would have fit. This is deliberate: a lower-priority line never prints in place of a higher one, and the collapsed lines are held and readable through `ensign status`. A test (`TestManualLeavesRoomForSessionLines`) keeps the allowance at or above 500 characters (`sessionLinesFloor`: room for the collapse line plus one of the largest realistic lines) for the checked-in manual in a worst case of a 200-character bridge path, a 20-character version, and the read line, with its design folder, for a 30-character project. It is a test, not a runtime clamp, so a manual that grows into that room fails the test and has to be trimmed.
  The `systemMessage` sits outside this budget and has no bound of its own, including the pieces that name left-behind sessions and holds (`leftBehindShow`, `leftBehindHoldShow`). That is deliberate: they are appended at the end of the line shown to the user, and the same facts reach the model through the budgeted carry and left-behind-hold lines. As read on 2026-11-07 through a summarising fetch, the Claude Code hooks reference (https://code.claude.com/docs/en/hooks) caps `additionalContext`, `systemMessage` and plain stdout at 10,000 characters each, measured per field, so a long `systemMessage` does not take room from `additionalContext`. It does not say how an over-limit `systemMessage` appears to the user.
  Its `systemMessage` shows the user one line at startup, "Starship ready · bridge
  v<version> (<folder name>)" (`readyLine`, `cmd/ensign/main.go`), without calling the model. The folder name is the bridge folder's base name, and the version shows exactly one leading `v` whether or not the release tag has one; for an empty or `dev` version it is left out: "Starship ready · bridge (<folder name>)". Segments follow when they apply: that the role definitions changed and claude must restart, and that the Bash guards (the read-only guard and the attribution guard) are missing from `.claude/settings.json`. The session-start cleanup then adds its notes (it removes finished runs beyond the bridge's `keep-runs`, default 500, at most 50 per start), and when a sequence was left behind by a carry, or holds a code folder, the line ends by naming the session or sessions to resume. The bridge's `CLAUDE.md`: **if that line is absent, or starship hooks report
  errors, say so plainly and do nothing except help fix it** — no pipeline, no agent
  spawn, no workspace change, no commit. This is a model-level rule, not a guarantee; it
  turns a silent failure into a visible one.

  The rule is for the session agent only. Subagents never see the `STARSHIP-READY` line, so the rule tells them to ignore it rather than conclude that starship is broken. Bridges made before the rule was scoped get the new wording at SessionStart: `updateHeartbeat` runs beside `dropSessionImport`, which removes the manual's import that older versions of `ensign init` left in `CLAUDE.md`. `updateHeartbeat` looks for the old heartbeat paragraph in the bridge's `CLAUDE.md` (also in its CRLF form, which it keeps) and replaces it with the session-only one. It commits just that file with the message "Scope the heartbeat rule to the session agent" (the other system commit messages are listed in §10). It leaves the file alone if it lacks the old paragraph, or if git shows uncommitted edits to it. `dropSessionImport` leaves a `CLAUDE.md` with uncommitted edits alone in the same way. In a bridge that is not a git repo (no `<bridge>/.git`, `isGit`) there is no uncommitted-edits check and no commit: both rewrite `CLAUDE.md` in place.
- **`ensign` fails closed, and its errors end the run** (§6.1). Any internal error — a crash, a corrupt state file, an
  unreadable snapshot — exits 2 with the reason, so the action is blocked rather than let
  through. (A Go panic already exits 2.) One exception: when a stop arrives with
  `stop_hook_active` set, a stop already forced to continue, an error lets it through, so a persistent fault cannot trap an agent in a loop. A failure at SessionStart blocks nothing, since exit 2 does nothing there: it reaches the session and the user as JSON at exit 0.

### 12.6 Machines and containers

Bridges may share a machine, live on separate machines, or run in containers. Nothing in
the design assumes one bridge per machine:

- Machine-specific state is per bridge (`machine.yaml`, `.starship/`), not per machine.
- Nothing is recorded per user: each bridge carries its own settings.
- In a container, the container is the machine: setup runs inside it.

A bridge is normally **shared by every machine working in its context** — say a Linux and
a Windows machine on the same project, often doing platform-specific work. Splitting it
per machine would duplicate its projects, tasks and journals. Sharing needs only:

- **Fetch and rebase as you work.** SessionStart fast-forwards the bridge when it has no
  local changes, and every automatic commit fetches and rebases before pushing. A
  conflict where both sides only added lines is resolved directly; any other conflict
  stops and asks.
- **Where the code is, is per machine.** `project.yaml` and `task.md` hold no paths.
  Each machine has its own `machine.yaml` at the bridge's root, gitignored, mapping a
  project (or a task with a checkout of its own, as `<project>/<task>`) to a folder:

  ```yaml
  workspaces:
    supernova: /home/me/src/supernova
    supernova/auth-refactor: /home/me/src/supernova-auth
  ```

  A project that declares code locations has a folder per location, in a `locations` section keyed by project and location, recorded with `ensign workspace <project> --location <name> <path>`:

  ```yaml
  locations:
    supernova:
      client: /home/me/src/supernova-client
      models: /home/me/src/supernova-models
  ```

  A project's toolchain setup is kept there too, in an `env` section keyed by project name: `set` holds variables to set, `path` folders to put first on `PATH`, in order. There is no machine-wide section.

  ```yaml
  env:
    supernova:
      set:
        GOROOT: /home/me/sdk/go
      path:
        - /home/me/sdk/go/bin
  ```

  Ensign applies it to every command it runs for the project (handlers, plain bindings, `@done`, `@release`, publish steps), reading `machine.yaml` at that moment, so a binding can be a plain command on every platform. A binding is written for a POSIX shell, `$STARSHIP_*` variables included, on every platform: on Linux and macOS it runs as `sh -c <command>`, on Windows as `<Git Bash> -c <command>`. Ensign finds Git Bash from `CLAUDE_CODE_GIT_BASH_PATH` when that is set and the path exists, else as `bash.exe` in `..\bin` or `..\..\bin` relative to the folder holding `git`. With none found, the binding is not run and fails with an error naming Git Bash (Git for Windows) and `CLAUDE_CODE_GIT_BASH_PATH`, reported like a binding that exits non-zero; there is no `cmd /C` fallback. Agents' shells get it from a setup file next to the session's files, which the session's env file sources; each run writes it, so the project's setup reaches agents' commands from the next run. On Windows without Git Bash, where Claude Code accepts only `NAME=value` lines in the env file, session start writes every project's folders and variables there instead (a variable two projects set differently is left out, and the session is told). It is recorded with `ensign env <project> [NAME=<value> | --path <folder> | --drop-path <folder>]`.

  A machine with no entry for a project asks the user once, the first time a task needs
  it, and records the answer (`ensign workspace <project>[/<task>] <path>`). It sits
  outside `.starship/` because, unlike everything there, it holds answers that can't be
  regenerated. A style source in a project's code is written `$WORKSPACE/<path>`, so it
  resolves on every machine too. Bridges from before this kept a `workspace:` line in
  their files, often under a `$PROJECTS` root, which an old `.starship/machine.yaml`'s `projects:` line gave; setup, update and session start move those into `machine.yaml`, expanding `$PROJECTS` from that line. The edited files that were clean before are committed ("Workspace paths move to each machine's machine.yaml"), and those already modified are left for the journal to commit. Run
  state stays on the machine that ran it.

---

## 13. Carried over from the reference design

- Vocabulary kept distinct: skill, pipeline, role, binding, project, task.
- Plan first; nothing is dispatched without approval, and approval is the literal `go`.
- The session agent plans, resolves and triages; it does not write product code.
- Roles do not roam: loop stages get named files, and reconnaissance is the explorer's job.
- The task journal (`task.md`) is the durable memory; scratch is ephemeral.
- No agent attribution in anything that leaves the machine.

---

## 14. Open questions

None at the moment. Deferred work is in the backlog (§15.2).

---

## 14a. Commands

| Command | Does |
|---|---|
| `ensign init <dir> [--control-plane <path> \| --remote <url> [--tag <tag>]]` | create a bridge and commit it ("New bridge"); `--control-plane` writes `path:` for a bridge that follows a local control plane, `--remote` pins that remote at the tag, and with no flags a released binary pins the release it is |
| `ensign setup [--projects <folder>]` | fetch the pinned control plane and the bridge's own `ensign`, link, and print "bridge ready — restart claude"; a `path` bridge migrates its workspaces and links; `--projects` is accepted and ignored |
| `ensign workspace <p>[/<t>] [<path>]` | record (or show) where a project's or task's code is on this machine |
| `ensign workspace <p> --location <name> [<path>]` | record (or show) where one of a project's code locations is on this machine |
| `ensign env <p> [NAME=<value> \| --path <folder> \| --drop-path <folder>]` | record (or show) a project's toolchain setup on this machine: variables, and folders put first on `PATH` |
| `ensign update [<tag>]` | move the bridge to a newer release (§11.3) |
| `ensign gc [<keep>]` | delete finished runs beyond the limit (default: the bridge's `keep-runs`, 500), run folders holding only a `pipeline.json` and session links, and empty the scratch folders of the rest |
| `ensign link [--force] [--migrate]` | regenerate the bridge's role, skill and manual files from the clone already there; `--migrate` first moves workspace paths into `machine.yaml` (§12.6) |
| `ensign status` | read-only; print what the `status` prompt word prints for the session in `STARSHIP_SESSION`, including session-start lines held back and the broken extensions; works during a run |
| `ensign project new <name> --workspace <path> \| --locations <a,b> [--platforms <list>]` / `ensign task new <p>/<t> [--workspace <path> \| --locations <a,b>] [--branch <branch>] [--pipeline <none\|coding>]` / `ensign task open <p>/<t>` | scaffold and open; where the code is goes into this machine's `machine.yaml`, and a new task uses its project's unless given a different location. `project new` refuses a project name holding `--`, because `<project>--<task>` file names would be ambiguous (`a/b--c` and `a--b/c` share files); task and location names may still hold it, and a project that already has such a name keeps working. `project new --pipeline none` makes a project of tasks without code (workspace, locations and platforms optional); `task new --pipeline <none\|coding>` picks per task (default: the project's), and a no-code task refuses `--workspace`, `--locations` and `--branch`; `task open` also lists the task's and project's `links:` (§5.3) and the secretary items whose `tasks:` name the task; `run`, `sequence run`, publishing and landing refuse a no-code task; `project new` and `task new` refuse a Windows reserved name (`con`, `nul`, `com1` and the like) as a project, task or location name (`--locations`, or in the project.yaml `--workspace` ships), and `project new --workspace` also refuses a shipped location name that fails the name rule (lower-case letters, digits and dashes) and writes no project, but a name already in a bridge keeps loading and the other task commands still accept it. `project new` also creates an empty `projects/<p>/design/` on all three paths (workspace, `--pipeline none`, locations); see Project design files |
| `ensign run <p>/<t> [--location <name>] [--subtask <name>] [--sides <a,b>] [--dependency <location>=<branch>] [--start <stage>] [--sync] [--stale-branch] [--dry-run]` | create a run for a task; `--stale-branch` takes a task branch that is behind the default branch as it is (§3.2); `--subtask` names the subtask of a task with subtasks (default: the first pending); `--location` names the code location it edits, when the project has several; `--sides` narrows the locations it tests; `--dependency` names an unlanded branch of a location it depends on, applied with `@apply-dependency` |
| `ensign dependency apply --side <location>` / `restore [--side <location>]` | for agent stages: apply a run's dependencies on a side before building and testing there, and restore the tree before finishing |
| `ensign p4 open <path>...` | open files shell commands changed, added or deleted in a Perforce task's changelist (run agents) |
| `ensign task close <p>/<t>` | close a task, with or without code: fire `task.close` (§4.2), set `status: closed` and `Done.` in `task.md`, remove its `.tested` and `.publish` records (kept, with a warning, while a task of the same encoded name isn't closed), and journal it, and list the secretary items that name the task in `tasks:` (asking the user whether open or waiting ones are done too); closing a closed task does nothing |
| `ensign task subtask done\|drop <p>/<t> <name>` | mark a subtask of a task done or dropped |
| `ensign run --pipeline <name> [--project <p>] [--location <name>] [--sides <a,b>] [--rebuild] [--document <name>] [--dry-run]` | create a project- or bridge-wide run; `--document` narrows `document-curate` to one document (§4.5) |
| `ensign sequence` | list the session's sequences and their steps |
| `ensign sequence run <p>/<t> [run flags]` / `publish <p>/<t>` / `do <instruction>` [`--name <text>`] | add a queued run, a publish, or a session-carried step to the open sequence; `--name` names the sequence a step starts |
| `ensign sequence retry <seq>.<step> --diagnosis <why> --state <what is left>` / `accept <seq>.<step>` / `skip <seq>.<step>` | after a run step fails, the user chooses: run it again on the same branch (any number of times), halt (`accept`), or end the step as failed and carry on (`skip`); stop mode only, since keep-going ends a failed step at once and reports at the end |
| `ensign run finish [--bridge <dir>] [--run <id>] --goal met\|not-met [<why>]` | the lead's judgment at the closing gate: `met` finishes the run as a success, `not-met` (which needs a why) as the error `goal-not-met`; refused unless the run is at the gate; lists any agents of the run still open for the lead to stop with TaskStop |
| `ensign run clear <run>` / `ensign sequence clear [<session>]` | clear a run whose files can't be read, or an ask-user run that can't resume for want of its `pipeline.json`, ending it as a failure, or set aside an unreadable sequence file as `<file>.corrupt` |
| `ensign sequence mode stop\|keep-going` / `halt [--reason <text>]` / `done <seq>.<step> [--note <text>]` / `fail <seq>.<step> --reason <text>` | set how failure is handled, stop the sequence, or end a `do` step |
| `ensign next [--run <id>]` | what to dispatch next |
| `ensign wait [--bridge <dir>] [--run <id>]` | run by a lead as a background shell command: exits once no agent the lead started is running, or the run is over, so a lead that ends its turn always holds a command of its own that wakes it (§7, SubagentStop) |
| `ensign resume --answer <text> [--budget <b>=<n>]` | continue an `ask-user` run |
| `ensign journal commit -m <msg>` / `ensign journal push` | commit and push the bridge's records |
| `ensign git-catalog squash <p>/<t> [--location <name>] -m <msg>` | collapse a task's catalog into one commit |
| `ensign style ingest <project> <path-or-url> --trust <t>` | add a style source |
| `ensign selftest` | re-check the Claude Code behaviour starship depends on, in an isolated temp config against a local scripted mock of the Messages API (no account, nothing in the real `~/.claude` touched), including that MCP tool calls carry the agent's identity, that a hook deny stops them, and that an agent's `tools:` list grants the MCP tools it names |
| `ensign hook <event>` | the hook driver |
| `ensign version` / `--version` | print the version |
| `ensign help [topic\|requests]` | what the `help` word prints; `requests` lists every request a pipeline or extension answers and the command that carries it out (§4.3) |
| `ensign writes [add --tool <name> --summary <text> [--short] [--title <text>] [--read <file> [--read-revision <id>]] \| drop <n>... \| drop --all]` | queue, or drop, connector writes that wait for the user's `go` (§5.3); `add` takes the tool input as one JSON object on stdin; the feed form names a review document |
| `ensign direct ask <folder> "<what>"` / `ensign direct close` | record a direct-edit request, or close an open edit or drop a waiting request (§7.3) |
| `ensign brief [--also <source>=<item>]...` | print the briefing instructions for the session (§5.3) |
| `ensign run-stage [--bridge <dir>] [--run <id>]` | run the plain stage that is due now, or the pre-build of a tester stage, and print its outcome (§5.2) |
| `ensign github-pr pull-request\|merge\|update <p>/<t> [--location <name>]` | the user's steps after a run passed: open the pull request, land on the default branch, or rebase a stale task branch (§3.2); `github-pr ci` and `branch` are the extension's binding handlers, run by pipelines |
| `ensign skill new <name> --description <text>` / `ensign skill discard <name>` | make a held skill, or drop its held facts (§4.4) |
| `ensign document propose <name> <text> [--evidence <text>]` | add a proposal for a declared document (§4.5) |
| `ensign style ingest … [--note <text>] [--location <name>]` / `ensign style report <project>` | `--note` is kept with the source and `--location` names the code location it is for (§9.4); `report` compares corrections with the guide (§9.6) |
| `ensign project reviewed <p>[/<t>] [--location <name>]` | record the code's current shipped settings as reviewed (§4.1) |
| `ensign run retire <run>` / `ensign run stop <run>` | end a live run of another session so its code folders are free, or end the session's own run at once (§5.4) |
| `ensign sequence release <project> <version> [--location <name>]` / `release-run <seq>.<step>` | add a release step to the open sequence, or run one |
| `ensign sequence drop <step>... [--reason <text>]` / `discard [--reason <text>]` / `--all` | drop steps, discard the open sequence, or list every sequence in the session (§7) |

---

## 15. Implementation status

Everything in §§2–14a is built, with unit tests (run in CI on Linux, Windows and macOS) and live runs against Claude Code, except where listed below. This section holds only what is not done and what is deferred.

### 15.1 Not done

- **Connector content through the built-in resource tools is not measured (§5.3).** Whether connectors serve content through `ListMcpResourcesTool` and `ReadMcpResourceTool` has not been tested; they are covered by the rules either way.
- **Harness checks not made (§5.5).** Not observed: macOS, Windows, a real model, and auto mode with the server-side review. Versions below 2.1.317 were not probed for a lower floor. Interactive `/fork` and `/branch`, 2.0.x `--continue` and interactive auto-compact were not probed, and the `-p` and interactive routes were compared only on 1.0.115.
- **Deleting a moved note from a journal-off project is not asked for (§10.2).** Nothing names or asks for the deletion of the source of a note moved out of a `journal: off` project, so it stays uncommitted until someone commits it by name.
- **Harness checks not made for §11.3's settings behaviour.** The `Grep` matcher, and any Claude Code version other than 2.1.319, are not verified.
- **`pushBridge` never merges an added-lines-only conflict for the session (§12.6).** A conflict in the rebase is aborted, nothing is pushed, and the session is told to merge the two versions. A conflict re-applying the bridge's uncommitted changes after a successful rebase does not stop the push: git leaves text files with conflict markers, binary files at the pushed version without markers, and files the pushed commits deleted are removed; the stash keeps the local changes, and the conflict is reported after the push (or alongside the push error if the push fails).
- **Windows hooks (§11.4, §12.5).** How Claude Code runs hook commands on Windows (Git Bash, PowerShell, or direct process launch) has not been run on a real Windows machine. `ensign hook <event>` is designed to work under all three, and the code and its tests pass on Windows in CI. The selftest's hooks check has not been run on a Windows machine.

### 15.2 Backlog

Deliberately deferred; not reported as open work.

- **Nested leads.** A pipeline can't put an orchestrator stage inside another; validation
  rejects it. Build it when a pipeline needs it.
