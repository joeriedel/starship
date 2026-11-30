// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"slices"
	"strings"
)

// p4Perms is what a role may do with p4 beyond the workspace commands every role may run: Remote is its `may.remote`, Allow its `may.p4` list.
type p4Perms struct {
	Remote bool
	Allow  []string
}

func (c *Capabilities) p4Perms() p4Perms {
	if c == nil {
		return p4Perms{}
	}
	return p4Perms{Remote: c.Remote, Allow: c.P4}
}

// p4Change returns the command in cmd that is a p4 command the role may not run, in a form fit for a denial, or "" when there is none. It reads commands the way remoteChange does. It is a guard against accidents by an agent, not a security boundary: scripts, aliases and variables holding a command are not looked into.
func p4Change(cmd string, perms p4Perms) string {
	if !strings.Contains(strings.ToLower(cmd), "p4") {
		return ""
	}
	return scanShell(cmd, 0, scanMode{p4: true, p4Perms: perms})
}

// p4ValueOptions are the global options p4 takes a value for, as the next word or attached to the option.
const p4ValueOptions = "cCdHLpPQruvxzbE"

// p4FlagOptions are the global options p4 takes no value for.
var p4FlagOptions = []string{"-I", "-s", "-q", "-G", "-V", "-h", "-Ztag"}

// p4ReadOnly are the p4 commands that only report.
var p4ReadOnly = []string{"info", "fstat", "opened", "changes", "changelists", "describe", "diff", "diff2", "files", "filelog", "print", "where", "have", "annotate", "dirs", "sizes", "grep", "help", "depots", "users", "clients", "workspaces", "status", "labels", "branches", "streams", "jobs", "integrated", "interchanges", "fixes", "keys", "verify", "groups", "owners", "istat", "streamlog"}

// p4Workspace are the p4 commands that act on the agent's own workspace and the files it has opened, or on its own login: any role with Bash may run them. unshelve only reads a shelf into the workspace; lock and unlock hold or release a lock on an opened file; flush only updates the server's record of what the workspace has, and set only the local p4 settings.
var p4Workspace = []string{"sync", "resolve", "resolved", "edit", "add", "delete", "move", "rename", "copy", "merge", "integrate", "reopen", "revert", "reconcile", "clean", "unshelve", "lock", "unlock", "flush", "login", "logout", "set"}

// p4SpecCommands are the p4 commands that read a spec with -o and create, change or delete it with -i or -d.
var p4SpecCommands = []string{"client", "workspace", "change", "changelist", "branch", "stream", "label", "job", "user", "group"}

// p4DepotCommands are the p4 commands that change the depot or what other users see, or administer the server: a role needs `may.remote`, or the command in its `may.p4` list, to run them, and submit needs the list whatever its `may.remote`. Besides the spec commands (with -i or -d) they are submit, populate (copies into the depot), shelve (puts files on the server for others), obliterate, archive, restore, label and labelsync and tag (labels), fix (links a job to a changelist), push and pull and fetch and replicate (move depot data between servers), unload and reload (move a client or label off the server), property and key (server values), and the administration commands admin, protect, triggers, typemap, depot, counter, configure, passwd. A command on none of the lists is unknown and counts as one of them.
var p4DepotCommands = []string{"submit", "populate", "shelve", "obliterate", "archive", "restore", "label", "labelsync", "tag", "fix", "push", "pull", "fetch", "replicate", "unload", "reload", "property", "key", "admin", "protect", "triggers", "typemap", "depot", "counter", "configure", "passwd", "client", "workspace", "change", "changelist", "branch", "stream", "job", "user", "group"}

// p4Refuses reports whether a p4 command line (the words after p4) is one the role may not run. Global options before the subcommand are skipped: those in p4ValueOptions take a value, the rest take none. A bare option letter that p4 may know as a flag or a value-taking option (an unknown one) is handled as git's is: the word after it is tried as the subcommand and, if the role may not run it, refused, so that a change behind a global option a later p4 adds is still caught. A bare p4 is allowed; it only prints help.
func p4Refuses(args []string, perms p4Perms) bool {
	i := 0
	for i < len(args) && strings.HasPrefix(args[i], "-") && args[i] != "-" {
		w := args[i]
		switch {
		case len(w) == 2 && strings.Contains(p4ValueOptions, w[1:]):
			i++
		case len(w) > 2 && strings.Contains(p4ValueOptions, w[1:2]):
		case slices.Contains(p4FlagOptions, w):
		default:
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				if p4SubcommandRefuses(args[i+1], args[i+2:], perms) {
					return true
				}
				i++
			}
		}
		i++
	}
	if i >= len(args) {
		return false
	}
	return p4SubcommandRefuses(args[i], args[i+1:], perms)
}

// p4SubcommandRefuses reports whether the role may not run the p4 subcommand sub with the words rest after it. A command on the role's may.p4 list is allowed. Read-only and workspace commands are allowed (every spec command with -o and without -i or -d among them). Any other command, an unknown one included, needs may.remote, except that submit never does.
func p4SubcommandRefuses(sub string, rest []string, perms p4Perms) bool {
	switch {
	case slices.Contains(perms.Allow, sub):
		return false
	case slices.Contains(p4SpecCommands, sub):
		if slices.Contains(rest, "-o") && !slices.Contains(rest, "-i") && !slices.Contains(rest, "-d") {
			return false
		}
	case slices.Contains(p4ReadOnly, sub), slices.Contains(p4Workspace, sub):
		return false
	}
	return sub == "submit" || !perms.Remote
}
