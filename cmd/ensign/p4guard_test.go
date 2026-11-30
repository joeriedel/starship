// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestP4Change(t *testing.T) {
	none, remote, withSubmit := p4Perms{}, p4Perms{Remote: true}, p4Perms{Allow: []string{"submit"}}
	workspace := []string{
		"p4 sync", "p4 resolve -am a", "p4 resolved", "p4 edit a", "p4 add a", "p4 delete a", "p4 move a b", "p4 rename a b", "p4 copy a b", "p4 merge a b", "p4 integrate a b",
		"p4 reopen -c 5 a", "p4 revert a", "p4 reconcile", "p4 clean", "p4 unshelve -s 5", "p4 lock a", "p4 unlock a", "p4 flush", "p4 login", "p4 login -s", "p4 logout",
		"p4 -ztag edit a", "p4 -z tag edit a", "p4 -x list.txt add", "p4 -cx edit a", "p4 -c x -p host:1666 sync",
		"cd a && p4 edit b", "echo $(p4 add a)", "sh -c 'p4 edit a'", "env X=1 p4 edit a", "/usr/bin/p4 edit a", "p4.exe edit a", "find . -exec p4 edit {} +",
		"p4 opened", "p4 -ztag fstat a", "p4 diff", "p4 -c x change -o", "p4 client -o", "p4 status", "p4 workspaces", "p4 workspace -o", "p4 changelist -o 5", "p4 stream -o //s/main", "p4 user -o", "p4 group -o g", "p4 label -o l", "p4",
		"p4 describe -s 5", "echo \"p4 submit\"", "echo p4submit", "ls", "git log", "ensign p4 open foo.c", ".starship/bin/ensign p4 open a.c b.c",
	}
	depot := []string{
		"p4 submit", "p4 submit -c 5", "p4 populate a b", "p4 shelve -c 5", "p4 shelve -d -c 5", "p4 obliterate -y a", "p4 archive -t a", "p4 restore a", "p4 label l", "p4 labelsync -l l", "p4 tag -l l a",
		"p4 client -i", "p4 workspace -i", "p4 workspace -d x", "p4 workspace", "p4 client", "p4 change", "p4 change -i", "p4 changelist -d 5", "p4 changelist -o -i", "p4 -c x change -i",
		"p4 branch -i", "p4 stream -d s", "p4 label -i", "p4 job -i", "p4 user -d u", "p4 group -i", "p4 admin stop", "p4 protect", "p4 triggers -i", "p4 typemap -i", "p4 depot -i d", "p4 counter x 1", "p4 configure set a=b", "p4 passwd",
		"p4 frobnicate", "p4 -Zfoo submit", "p4 -ztag -c x submit", "cd a && p4 submit", "echo $(p4 shelve)", "sh -c 'p4 submit'", "env X=1 p4 submit", "/usr/bin/p4 submit", "p4.exe submit",
	}
	for _, c := range workspace {
		for name, perms := range map[string]p4Perms{"none": none, "remote": remote} {
			if what := p4Change(c, perms); what != "" {
				t.Errorf("%s: p4Change(%q) refused: %s", name, c, what)
			}
		}
	}
	for _, c := range depot {
		if p4Change(c, none) == "" {
			t.Errorf("p4Change(%q) allowed without remote", c)
		}
	}
	for _, c := range depot {
		if strings.Contains(c, "submit") {
			if p4Change(c, remote) == "" {
				t.Errorf("p4Change(%q) allowed with remote", c)
			}
			continue
		}
		if what := p4Change(c, remote); what != "" {
			t.Errorf("p4Change(%q) refused with remote: %s", c, what)
		}
	}
	// An unknown subcommand, and one behind an unknown option, is allowed with remote.
	for _, c := range []string{"p4 frobnicate", "p4 -Zfoo shelve"} {
		if what := p4Change(c, remote); what != "" {
			t.Errorf("p4Change(%q) refused with remote: %s", c, what)
		}
	}
	if p4Change("p4 submit -c 5", withSubmit) != "" || p4Change("p4 -ztag submit", withSubmit) != "" {
		t.Error("submit refused for a role that lists it")
	}
	if p4Change("p4 shelve", withSubmit) == "" || p4Change("p4 admin", withSubmit) == "" {
		t.Error("a list holding submit allowed other depot commands")
	}
	if p4Change("p4 shelve", p4Perms{Allow: []string{"shelve"}}) != "" {
		t.Error("shelve refused for a role that lists it")
	}
	if remoteChange("p4 edit a") != "" {
		t.Error("remoteChange looks at p4")
	}
	if remoteChange("git push") == "" || p4Change("git push", none) != "" {
		t.Error("the two guards leak into each other")
	}
}

func TestP4GuardHook(t *testing.T) {
	bash := func(w *world, agent, agentType, cmd string) bool {
		t.Helper()
		in := map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
		if agent != "" {
			in["agent_id"], in["agent_type"] = agent, agentType
		}
		res, code := w.hook("PreToolUse", in)
		if code != 0 {
			t.Fatalf("PreToolUse exited %d: %v", code, res)
		}
		return dig(res, "hookSpecificOutput", "permissionDecision") == "deny"
	}
	depot := []string{"p4 shelve -c 5", "p4 -c x change -i", "p4 populate a b", "p4 submit -c 5"}
	workspace := []string{"p4 edit a", "p4 reopen -c 5 a", "p4 revert a", "p4 opened", "p4 -ztag fstat a", "p4 diff", "ensign p4 open foo.c"}

	t.Run("p4", func(t *testing.T) {
		w := p4World(t, "{ kind: p4, client: supernova-ws, changelist: '101' }")
		installShippedRoles(t, w.bridge)
		lead, coder, _ := p4Coder(t, w)
		for _, c := range append(depot, workspace...) {
			if bash(w, "", "", c) {
				t.Errorf("session's %q denied", c)
			}
		}
		for _, c := range workspace {
			if bash(w, coder, "coder", c) {
				t.Errorf("coder's %q denied", c)
			}
			if bash(w, lead, "orchestrator", c) {
				t.Errorf("lead's %q denied", c)
			}
		}
		for _, c := range depot {
			if !bash(w, coder, "coder", c) {
				t.Errorf("coder's %q allowed", c)
			}
			wantLead := strings.Contains(c, "submit")
			if bash(w, lead, "orchestrator", c) != wantLead {
				t.Errorf("lead's %q: denied = %v, want %v", c, !wantLead, wantLead)
			}
		}
		_, why := w.capCall(coder, "coder", "Bash", map[string]any{"command": "p4 shelve -c 5"})
		if !strings.Contains(why, "can't change the depot or server") || !strings.Contains(why, "`p4 shelve -c 5`") || strings.Contains(why, "read-only") || !strings.Contains(why, "ensign p4 open") {
			t.Errorf("denial: %q", why)
		}
	})

	t.Run("extension role lists submit", func(t *testing.T) {
		w := p4World(t, "{ kind: p4, client: supernova-ws, changelist: '101' }")
		installShippedRoles(t, w.bridge)
		_, coder, _ := p4Coder(t, w)
		if !bash(w, coder, "coder", "p4 submit -c 5") {
			t.Error("shipped coder's submit allowed")
		}
		write(t, filepath.Join(w.bridge, ".claude", "agents", "coder.md"), strings.Replace(readFile(t, repoRoot(t), "roles", "coder.md"), "may:\n", "may:\n  p4: [submit]\n", 1))
		if bash(w, coder, "coder", "p4 submit -c 5") {
			t.Error("replacing coder's submit denied")
		}
		if !bash(w, coder, "coder", "p4 shelve -c 5") {
			t.Error("replacing coder's shelve allowed")
		}
		write(t, filepath.Join(w.bridge, ".claude", "agents", "supernova-releaser.md"), roleFile("supernova-releaser", "\n", "tools: Bash", "may:", "  tools: [Bash]", "  p4: [submit]"))
		// The lead may dispatch a role outside the pipeline without a hook decision, so the new role's agent is given the coder's transcript, which carries the run.
		rel := "agent99"
		write(t, agentTranscript(w.session, rel), readFile(t, agentTranscript(w.session, coder)))
		if bash(w, rel, "supernova-releaser", "p4 submit") || !bash(w, rel, "supernova-releaser", "p4 shelve") {
			t.Error("new role with the list: submit must be allowed and shelve refused")
		}
	})

	t.Run("untagged agent", func(t *testing.T) {
		w := p4World(t, "{ kind: p4, client: supernova-ws, changelist: '101' }")
		installShippedRoles(t, w.bridge)
		p4Coder(t, w)
		// The lead dispatches a free role without a hook decision, so the agent has no transcript and no run tag.
		for _, c := range []string{"p4 shelve -c 5", "p4 submit"} {
			if !bash(w, "agent98", "explorer", c) {
				t.Errorf("untagged explorer's %q allowed", c)
			}
		}
		if bash(w, "agent98", "explorer", "p4 edit a") {
			t.Error("untagged explorer's p4 edit denied")
		}
	})

	t.Run("git", func(t *testing.T) {
		g := newWorld(t)
		glead, why := g.runStart()
		if glead == "" {
			t.Fatalf("run start refused: %s", why)
		}
		gcoder, why := g.spawn(glead, "orchestrator", "coder")
		if gcoder == "" {
			t.Fatalf("coder refused: %s", why)
		}
		for _, c := range append(depot, workspace...) {
			if bash(g, gcoder, "coder", c) {
				t.Errorf("git task: coder's %q denied", c)
			}
		}
	})
}
