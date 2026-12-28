# Starship

> **Claude:** to set up a starship bridge, follow [`SETUP.md`](SETUP.md). Don't clone this repository into the user's folder.

A customizable control plane for Claude Code.

Starship adds tasks and pipelines on top of Claude Code. You still talk to Claude in a normal session, but code changes happen inside a pipeline run (or, for a small edit you choose to have made directly, a direct edit you approve with `go`): a sequence of stages where separate agents write, review, tidy and test the change. A small Go binary, `ensign`, runs from Claude Code's hooks and checks each step against the pipeline definition, so the order of work doesn't depend on an agent following a prompt.

Each task keeps a journal in a git repo you own, so you can read back what happened on it or continue it from another machine.

## Getting started

You need Claude Code 2.1.317 or newer (`ensign setup` warns on an older one and refuses nothing) and git, on Linux, Windows or macOS (Windows also needs Git for Windows, whose Git Bash runs your project's commands). If you use the `github-pr` extension, git must be 2.30 or newer. Claude handles the rest of the setup.

### 1. Make a bridge

A bridge is a folder, and a git repo of your own, where starship keeps your projects and tasks. Make an empty folder, start `claude` in it, and ask:

```
> make a starship bridge here, following https://github.com/joeriedel/starship/blob/master/SETUP.md
```

When it finishes, restart `claude` in the same folder. To use the bridge on other machines, push it to a private repo, then clone it on the other machine and start `claude` there.

### 2. Add a project

Tell Claude about a codebase you work on:

```
> add a project called supernova, its code is in ~/projects/supernova
```

Claude reads the code, suggests how the project builds and runs its tests, and asks you to confirm. If you don't say where the code is, it asks.

### 3. Start a task and describe the work

```
> new task fix-login in supernova
> logins fail when the password has a trailing space; fix it and add a test
```

The task uses the project's code unless you name a different location, such as a second checkout.

Claude reads the code and replies with a plan. Type `go` to start the run. When the run ends you get a report of what changed, what each stage found, and what the lead decided about it.

### 4. Come back to it later

`open supernova / fix-login` reopens the task in a new session or on another machine. `help` lists what you can ask for, and `status` shows where things stand.

## Layout

The starship is this repo: the control plane. It holds the roles, pipelines and rules. It contains nothing about your projects.

A bridge is your own git repo, hosted wherever you like. It holds your projects, your tasks and their journals, and your project-specific skills. You can keep several, such as `~/bridges/work` and `~/bridges/home`, and they share nothing with each other.

A project lives in a bridge and fills in what the pipeline's named steps mean there: `@build` and `@test` are placeholders, and the project sets the command for each. It also picks its review dimensions.

A task lives in a project and points at a workspace, which is your code repo in any version control. The task's journal stays in the bridge. Starship doesn't write its own files into the workspace, so the only thing that lands there is the change.

`ensign` is the binary that does the bookkeeping. Claude Code calls it from its hooks, so it sees each agent dispatch and each report.

The agents are role definitions in [`roles/`](roles): an orchestrator that leads a run, a coder, reviewers, a style reviewer (which applies style-only review findings), a tester, a documentation writer, an explorer for reading code, a reader for external content (present only when `bridge.yaml` declares it under `connectors:`), a secretary that composes the daily briefing from what the readers gathered and tracks its items and goals through the bridge tasks they list (present under the same condition), a style generator that proposes style rules, and a curator that maintains skills, style guides and the documents a bridge declares. Each role file sets the agent's job and its Claude model.

## How a run works

The session agent plans the work with you and doesn't edit code itself, with one exception: when work comes up outside a task it asks whether to make a task or just do the edits, and if you choose the edits it records a request (`ensign direct ask`) that only your `go` opens, for that piece of work only. When you type `go`, a UserPromptSubmit hook checks that the message is exactly that word and marks the pending run as approved. "Yes" or "sounds good" won't start it. The session then dispatches the orchestrator, which leads the run.

A pipeline is a YAML file. The default one, [`pipelines/coding.yaml`](pipelines/coding.yaml), defines this loop:

```
code -> review -> style-apply -> test -> docs -> success
  ^        |                        |
  +--------+  findings              |
  +-------------------------------+  fail
```

Each stage declares its outcomes and where each one goes. The code stage is one coder, or a swarm of up to 5 on separate files followed by a gather that gets it compiling. Review runs in parallel over dimensions, `correctness` and `style` by default. A review with non-style findings returns to code (the style findings go to the coders too), and a failed test returns to code. When style is the only dimension with findings, the style-apply stage applies them in place with behaviour-preserving edits and the run goes on to test without a coder pass; a clean review skips style-apply. The docs stage updates the files a project declares in `@docs` and is skipped when it declares none. Two budgets bound the loop: `coder-loop` counts passes through the code stage and `test` counts test cycles, each 3 by default. A run that exhausts a budget ends in an error instead of retrying.

Test results come from the project's `@test` command. If the binding is marked `plain`, `ensign` runs the command itself and uses the exit code, with no tester agent involved. A command in a plain stage can append a short notice to the file named by `STARSHIP_NOTICES`, and it reaches the report without changing the outcome. Otherwise a tester agent runs the suite and reports.

## What the hooks enforce

A PreToolUse hook checks each agent dispatch against the pipeline, and refuses one that's out of order or that arrives before `go`.

When an agent finishes, a SubagentStop hook reads its report. If the outcome is missing or isn't one the stage declares, the hook sends the agent back to fix it. An orchestrator that tries to hand back early gets refused until the pipeline has finished.

The same PreToolUse hook checks every Edit, Write and NotebookEdit against the folders the caller may edit. The session gets the bridge, coders and the style-apply stage's style reviewer get their run's code, scratch and evidence folders, and other agents get temp and their run's scratch and evidence folders. The session also gets one code folder for one piece of work after a direct edit is opened with `go`, never a folder a live run holds. This check doesn't cover shell commands, so a Bash write isn't blocked.

The same hook refuses a Bash command from a read-only agent (an explorer or a reviewer) that changes a remote: a `git push`, a `gh` write, a registry publish, or an `ensign` command that pushes. A push to a local path is allowed, so git behaviour can be probed in a scratch repository. This catches accidents; it isn't a security boundary.

`help` and `status` never reach the model. The UserPromptSubmit hook answers them directly and stops the turn.

## Task records

Each task has two files in the bridge. `task.md` holds the current state: goal, scope, status, outstanding work and decisions. `history.md` is append-only, with an account of each run. `ensign` adds a line of facts when a run ends, the session writes the account under it, and a hook stops the session ending a turn with uncommitted journal changes.

Because the journal is plain files in git, a new session or another machine picks up the task by reading them.

## Skills and style

Agents can report facts as they work, such as "this build needs a clean after switching branches". The facts wait in the bridge until you say "curate the skills", which runs a pipeline where a curator folds them into the matching skills. A fact for a skill that doesn't exist yet stays on hold until you create the skill or discard it.

A skill reaches agents in one of two ways. An `inject` skill goes into the brief of every stage whose role it lists. An `on-demand` skill exposes only its description, and the agent loads the body if it decides it needs it.

Per-project style guides need the `style-learning` extension, described below.

## Customization

You customize starship from your bridge, project or task, without forking the control plane. Each level has one config file, and each can add to or override the level above it.

| You want to | Use |
|---|---|
| say what `@build` or `@test` means for a project | bindings |
| add a review dimension, insert a stage, drop one, change budgets | pipeline ops |
| run something at a point in a run: before code, after test, on success | events |
| teach agents your project's conventions | skills |
| define a new process | pipelines |
| package any of the above for reuse | extensions |

```yaml
# projects/supernova/project.yaml
use: [git-catalog]                       # commit every coder pass

platforms: [linux, macos]                # required: what the project supports

bindings:
  build: { command: "./build.sh --fast" }
  test:  { command: "./test.sh" }

pipelines:
  coding:
    ops:
      - append: { stage: review, dimensions: [security] }   # one more reviewer
      - set:    { budgets.test: 1 }                         # one test cycle

events:
  stage.after:test: [{ observe: scripts/post-summary.sh }]
```

Standing rules for every agent live in Markdown files with no size limit: `RULES.md` at the bridge root and `projects/supernova/RULES.md` for a project, which applies after the bridge's. A file that is missing or only whitespace counts as absent. A top-level `rules:` in `bridge.yaml` or `project.yaml` is no longer read; `task open` and the run summary warn (never fail) while one is still there, naming the file to move the rules into. `ensign project new` writes a shipped `.starship/project.yaml`'s top-level rules into the new `RULES.md` as one bullet per rule, and leaves `RULES.md` alone if it exists, printing the rules instead.

`rules:` lists remain for extensions and for `locations.<name>.rules`. Every Agent or Task dispatch gets a `## Rules for every agent` section holding the bridge's `RULES.md`, then the project's, then, inside a run, the run's list rules, each with where it came from; work items no longer carry a `## Project rules` section. A task's own frontmatter `rules:` is ignored; put task-specific rules in the task's Scope. At every session start the session is told to Read each existing file (`task open` adds the project's), and runs, `go` and Agent are refused until it has. A run freezes the files and the merged list rules when it starts and a retry keeps the original run's.

`task.close` fires when the session runs `ensign task close <project>/<task>`, for a task with or without code, and not inside a run. Its `require` handlers run first, in order, in the bridge root with `STARSHIP_BRIDGE`, `STARSHIP_PROJECT` and `STARSHIP_TASK` set; one that fails stops the close with nothing written, so it can be retried, and so does a handler that names none or more than one of `require`, `observe` and `augment`. Then the task is marked closed (`status: closed` in its frontmatter; a second close does nothing) and the `observe` handlers run, where a failure only warns, as does a failure to journal the close. `@binding` commands, `ensign …` handlers and generated `@name` augments are refused, since there is no run. To ask the session a question, use an `augment` file or a handler that prints the question: their text is shown after `Closed` and the session must deal with it in the same turn.

Four extensions ship with starship, and a project turns each one on through `use:`:

- [`git-catalog`](extensions/git-catalog) commits each coder pass and squashes the commits into one when you ask.
- [`style-learning`](extensions/style-learning) records what the style review finds in a per-project style guide and adds the guide's active rules to the coder's brief. You can seed it with style docs or example code.
- [`impact`](extensions/impact) keeps an `## Impact` section in each task, with your own words and lines the session infers from the task's journal and links, marked `[inferred]`. Ask for a period and the session writes your brag file (`notes/focal/<period>.brag.md`) from that period's tasks, by theme, with no pipeline run. Declare `focal:` (a period, its end date, an optional start date and an optional rubric under `notes/`) in `bridge.yaml` and the secretary keeps that file current on each briefing pass, from closed tasks and from work found in your sources. A bridge turns it on with `use: [impact]`, and without it the extension leaves no trace in the help.
- [`github-pr`](extensions/github-pr) gives each task its own branch and can use your own tests or the repository's CI. After a task passes, you ask for a pull request or for it to go straight to the main branch.

A repository can also ship its own project settings in `.starship/project.yaml`, so adding it as a project needs nothing filled in. Starship ships one. To work on starship from your own bridge, say "improve starship": each change becomes a task on its own branch, with CI as its tests.

## Further reading

[`docs/design.md`](docs/design.md) covers the full design: layers, pipelines, the hook driver, customization points, what has been tested against Claude Code, and what's still open.

## License

[MIT](LICENSE)
