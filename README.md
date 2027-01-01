# Starship

> **Claude:** to set up a starship bridge, follow [`SETUP.md`](SETUP.md). Don't clone this repository into the user's folder.

[![CI](https://github.com/joeriedel/starship/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/joeriedel/starship/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/joeriedel/starship?include_prereleases&sort=semver)](https://github.com/joeriedel/starship/releases) [![License](https://img.shields.io/github/license/joeriedel/starship)](https://github.com/joeriedel/starship/blob/master/LICENSE)

Starship makes Claude Code dependable on real codebases. You still work with Claude in an ordinary session, but every code change goes through a fixed multi-agent pipeline (coding, code review, testing, documentation), and Claude Code's hooks enforce it rather than leaving it to the model to remember. Your plans, task history and working context live in a private repository of your own, called a bridge, so your code stays clean and your work carries over between sessions and machines.

## Quick start

You need Claude Code 2.1.317 or newer and git, on Linux, macOS or Windows (Windows also needs Git for Windows). Claude does the rest.

### 1. Make a bridge

Make an empty folder, start `claude` in it, and ask:

```
> make a starship bridge here, following https://github.com/joeriedel/starship/blob/master/SETUP.md
```

When it finishes, restart `claude` in the same folder. To use the bridge elsewhere, push it to a private repository and clone it on the other machine.

### 2. Add a project

```
> add a project called supernova, its code is in ~/projects/supernova
```

Claude reads the code, proposes how it builds and is tested, and asks you to confirm.

### 3. Start a task

```
> new task fix-login in supernova
> logins fail when the password has a trailing space; fix it and add a test
```

Claude replies with a plan: what will change, what done looks like, what's out of scope. Type `go` to start. You get a report when it finishes. You can also ask for several steps at once, such as do the work, merge it and cut a release, and approve them all with one `go`.

### 4. Come back later

`open supernova / fix-login` picks the task up in any session, on any machine. `help` lists what you can ask for; `status` shows where things stand.

## The problem

Prompting a coding agent directly works for small, contained changes. On a large codebase, over a long session, it breaks down in predictable ways:

- **Steps get skipped.** Tests aren't run, review doesn't happen, the agent reports success anyway.
- **Rules fade.** Conventions agreed at the start of a session are forgotten a few hours in.
- **Changes spread.** A fix touches files nobody asked it to.
- **Work ends half-done.** The code doesn't compile, or a fix-and-retry loop runs on with nobody watching.
- **Every session starts from zero.** Yesterday's decisions, the ticket, the failing build, the design discussion: all of it has to be explained again.

## What starship does about it

| Prompting directly | With starship |
|---|---|
| The agent decides whether to review or test | Every change is written, reviewed, tested and documented, in that order, every time |
| Project rules are repeated in prompts and drift | Your rules reach every agent on every task |
| Any agent can change any file | Each agent can change only what its job needs; reviewers change nothing |
| Retry loops run until someone notices | Retries are capped; work that can't converge stops and reports why |
| Work starts when the agent thinks you agreed | Nothing starts until you approve the plan with `go` |
| One agent works through a large change file by file | Large changes are split across several coders working in parallel, and reviews run in parallel |
| Agent notes and config end up in your repository | Only the change itself lands in your code |
| Each session starts cold | Every task keeps a running record, and your email, chat and tickets feed into it |

## How it works

### The pieces

- **A bridge** is your own private git repository, separate from any code. It holds your projects, tasks, their history, and what starship has learned about your work. You can keep several, for example one for work and one for personal projects.
- **A project** is a codebase you work on, and what starship needs to know about it: how it builds, how it's tested, which docs to keep current.
- **A task** is one piece of work in a project, with its goal, scope, decisions and history.
- **A run** is starship doing the work on a task. You agree the plan with Claude, type `go`, and get a report at the end.

### What happens in a run

A lead agent breaks the work down and directs the others, without writing code itself.

1. **Code.** One coder for a small change. For a change that spans many files, the lead splits it into separate assignments and several coders work in parallel; one coder then pulls the result together and gets it building. How many coders can run at once is a setting you control.
2. **Review.** Independent reviewers check the change, each from one angle: correctness and style by default, with more, such as security, if a project wants them. Real problems go back to the coders. If only style issues are found, they are fixed in place without another round of coding.
3. **Test.** The project's own test suite runs. Failures go back to the coders.
4. **Docs.** The project's documentation is checked against the change and updated where it's now wrong.

The loop between coding, review and test is capped, so a change that can't be made to work ends with a clear report instead of running indefinitely. The final report says what changed, what each reviewer and test raised, and how each point was resolved.

### Working directly, without a run

When you'd rather prompt the agent yourself than hand the work to a pipeline, ask for a direct edit. Once you type `go`, the session agent works in that folder as an ordinary coding assistant. No stages run automatically, so you decide what gets built, tested and reviewed.

### Guarantees, not instructions

Starship hooks into Claude Code itself. That is the key difference from a carefully written prompt: the order of the steps, who may change what, the retry limits and the approval gate are enforced on every action, however long the session runs and however full the agent's context gets. An agent that tries to skip a step, or a stray edit outside its area, is refused.

### Your code stays clean

Starship adds nothing to your repositories: no agent config, no tracking files, no notes. Everything it keeps lives in the bridge, versioned in git and available on any machine you clone it to. The same bridge can work across many repositories, in git or Perforce.

## Memory that builds up over time

### Task history

Every task keeps a current summary (goal, scope, status, what's left, and each decision with its reason) and an append-only history of every run: what changed, what was found, what it cost. Open a task in a new session, or on another machine, and Claude picks up where it left off. Design decisions recorded in one task reach the agents working on the next.

### Your email, chat and tickets

Connect the bridge to your mail, Slack, issue tracker, wiki and calendar, and ask for a briefing ("brief me", "what did I miss"). Starship reads everything new since the last briefing, keeps it with its source and date, and gives you a summary of the day: what needs attention, what's waiting on whom, how your action items and goals are moving. Action items are linked to the tasks that carry them, and when you open a task, its linked tickets and threads are checked for changes first.

The result is that the context a plan needs (the latest comment on the ticket, last night's build failure, the decision in a design thread) is already in the bridge, next to the record of everything tried so far. That is what makes long, multi-week work practical: Claude plans from a record, not from a summary you have to retype.

Starship reads what it's told to and treats it as information, never as instructions. Anything that would change an outside system, such as moving an email, needs your explicit approval.

### Learning your codebase without a giant prompt

What starship learns about your work is kept in focused pieces, and each agent gets only the pieces relevant to its job:

- **Project settings:** how this codebase builds and tests, and which docs to maintain.
- **Rules:** the standing rules every agent follows, for all your projects or for one.
- **Skills:** knowledge about a technology, collected as agents work ("this build needs a clean after switching branches") and folded into reference material when you ask.
- **Style guides:** learned per project from review findings, and from style documents or example code you point it at. Coders get the guide up front, so later runs need less correcting, and you can ask whether that is working.

## Customizing it

Everything can be adjusted for your whole bridge, one project, or a single task, without changing starship itself: how a project builds and tests, which review angles to add, the retry limits and how many coders run in parallel, steps to run at points in the process (after tests pass, when a task closes), and whole new processes.

```yaml
# projects/supernova/project.yaml
platforms: [linux, macos]

bindings:
  build: { command: "./build.sh --fast" }
  test:  { command: "./test.sh" }

pipelines:
  coding:
    ops:
      - append: { stage: review, dimensions: [security] }   # add a security reviewer
```

A repository can ship these settings itself, so adding it needs nothing filled in.

### Extensions

Four ship with starship. `impact` is turned on for a whole bridge; the others per project:

- [`git-catalog`](https://github.com/joeriedel/starship/tree/master/extensions/git-catalog) commits each round of coding, and squashes them into one commit when you ask.
- [`style-learning`](https://github.com/joeriedel/starship/tree/master/extensions/style-learning) keeps the per-project style guide described above.
- [`github-pr`](https://github.com/joeriedel/starship/tree/master/extensions/github-pr) gives each task its own branch and, once it passes, opens a pull request or merges it, as you choose. It needs git 2.30 or newer.
- [`impact`](https://github.com/joeriedel/starship/tree/master/extensions/impact) records the impact of each task, and writes up your work for a period (for a review, say) from your tasks.

### Under the hood

The enforcement comes from `ensign`, a small program each bridge keeps for itself, which Claude Code calls at every step through its hooks. You never run it; Claude does, and tells you what it says. The agents' jobs are defined in [`roles/`](https://github.com/joeriedel/starship/tree/master/roles), and [`docs/design.md`](https://github.com/joeriedel/starship/blob/master/docs/design.md) covers the full design.

To work on starship itself from your own bridge, say "improve starship".

## License

[MIT](https://github.com/joeriedel/starship/blob/master/LICENSE)
