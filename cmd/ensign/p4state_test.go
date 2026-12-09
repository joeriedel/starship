// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// p4World is the supernova fixture with a Perforce task, p4 standing in as the test binary's fake.
func p4World(t *testing.T, vcs string) *world {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old := p4Program
	p4Program = exe
	t.Cleanup(func() { p4Program = old })
	t.Setenv("STARSHIP_TEST_FAKE_CMD", "p4")
	w := newWorld(t)
	task := filepath.Join(w.bridge, "projects/supernova/tasks/auth-refactor/task.md")
	data, _ := os.ReadFile(task)
	if vcs != "" {
		write(t, task, strings.Replace(string(data), "pipeline: coding\n", "pipeline: coding\nvcs: "+vcs+"\n", 1))
	}
	w.enter()
	return w
}

// binding adds a binding to the project's bindings block.
func (w *world) binding(line string) {
	w.t.Helper()
	p := filepath.Join(w.bridge, "projects/supernova/project.yaml")
	data, _ := os.ReadFile(p)
	write(w.t, p, strings.Replace(string(data), "bindings:\n", "bindings:\n  "+line+"\n", 1))
}

func (w *world) openVcsLine() string {
	w.t.Helper()
	var out bytes.Buffer
	if err := cmdTask([]string{"open", "supernova/auth-refactor"}, &out); err != nil {
		w.t.Fatal(err)
	}
	for _, l := range strings.Split(out.String(), "\n") {
		if rest, ok := strings.CutPrefix(l, "vcs        "); ok {
			return rest
		}
	}
	w.t.Fatalf("no vcs line:\n%s", out.String())
	return ""
}

// runStart starts a run and the lead, returning why the lead was refused.
func (w *world) runStart() (string, string) {
	w.t.Helper()
	w.run("supernova/auth-refactor")
	w.approve()
	return w.spawn("", "", "orchestrator")
}

func TestP4State(t *testing.T) {
	const vcs = "{ kind: p4, client: supernova-ws, changelist: '101' }"
	t.Run("clean", func(t *testing.T) {
		w := p4World(t, "{ kind: p4, client: supernova-ws }")
		if got := w.openVcsLine(); got != "p4, client supernova-ws, no other pending changelists" {
			t.Errorf("got %q", got)
		}
		t.Setenv("STARSHIP_TEST_P4_PENDING", "4242")
		lead, why := w.runStart()
		if lead == "" {
			t.Fatalf("refused: %s", why)
		}
		if got := w.state().VcsState; got != "p4, client supernova-ws, task changelist 4242 (0 opened files), no other pending changelists; changelist 4242 was created for the task and recorded in task.md" {
			t.Errorf("run state %q", got)
		}
	})
	t.Run("task changelist and others", func(t *testing.T) {
		t.Setenv("STARSHIP_TEST_P4_PENDING", "101 102")
		t.Setenv("STARSHIP_TEST_P4_OPENED", "101 101 102 default")
		w := p4World(t, vcs)
		want := "p4, client supernova-ws, task changelist 101 (2 opened files), other changelists: 102 (1 opened files), default (1 opened files)"
		if got := w.openVcsLine(); got != want {
			t.Errorf("got %q", got)
		}
		if lead, why := w.runStart(); lead == "" {
			t.Fatalf("other changelists must not refuse: %s", why)
		}
		if got := w.state().VcsState; got != want {
			t.Errorf("run state %q", got)
		}
	})
	t.Run("task changelist missing", func(t *testing.T) {
		w := p4World(t, vcs)
		if got := w.openVcsLine(); !strings.Contains(got, "task changelist 101 is not among the client's pending changelists") {
			t.Errorf("got %q", got)
		}
		if lead, why := w.runStart(); lead == "" {
			t.Fatalf("refused: %s", why)
		}
	})
	t.Run("state override", func(t *testing.T) {
		t.Setenv("STARSHIP_TEST_P4_PENDING", "101")
		w := p4World(t, vcs)
		w.binding("state: { command: \"echo supernova stands ready\" }")
		if got := w.openVcsLine(); got != "supernova stands ready" {
			t.Errorf("got %q", got)
		}
		if lead, why := w.runStart(); lead == "" {
			t.Fatalf("refused: %s", why)
		}
		if got := w.state().VcsState; got != "supernova stands ready" {
			t.Errorf("run state %q", got)
		}
	})
	t.Run("failing state override", func(t *testing.T) {
		w := p4World(t, vcs)
		w.binding("state: { command: \"echo boom; exit 1\" }")
		if got := w.openVcsLine(); !strings.Contains(got, "@state failed") || !strings.Contains(got, "boom") {
			t.Errorf("got %q", got)
		}
	})
	problems := map[string]struct{ vcs, env, val, want string }{
		"missing client": {"{ kind: p4 }", "", "", "p4: the workspace "},
		"p4 missing":     {"{ kind: p4, client: supernova-ws }", "", "", "p4: not found on PATH"},
		"not logged in":  {"{ kind: p4, client: supernova-ws }", "STARSHIP_TEST_P4_LOGIN", "fail", "run p4 login (p4 login -s: Perforce password (P4PASSWD) invalid or unset.)"},
		"unknown client": {"{ kind: p4, client: supernova-ws }", "STARSHIP_TEST_P4_CLIENT", "unknown", "p4: client supernova-ws is unknown to the server"},
	}
	for name, c := range problems {
		t.Run(name, func(t *testing.T) {
			if c.env != "" {
				t.Setenv(c.env, c.val)
			}
			w := p4World(t, c.vcs)
			if name == "p4 missing" {
				p4Program = filepath.Join(t.TempDir(), "no-such-p4")
			}
			if got := w.openVcsLine(); !strings.Contains(got, c.want) {
				t.Errorf("task open: got %q, want %q", got, c.want)
			}
			lead, why := w.runStart()
			if lead != "" || !strings.Contains(why, "could not start") {
				t.Fatalf("run start was not refused: %q %q", lead, why)
			}
			if st := w.state(); st.Status != "error" || !strings.Contains(st.Reason, c.want) {
				t.Errorf("status %s reason %s", st.Status, st.Reason)
			}
		})
	}
}

func TestP4StateProjectEnv(t *testing.T) {
	const vcs = "{ kind: p4, client: supernova-ws }"
	const clean = "p4, client supernova-ws, no other pending changelists"
	t.Run("set variable", func(t *testing.T) {
		t.Setenv("STARSHIP_TEST_P4_NEED", "SUPERNOVA_P4PORT")
		t.Setenv("SUPERNOVA_P4PORT", "")
		w := p4World(t, vcs)
		if got := w.openVcsLine(); !strings.Contains(got, "SUPERNOVA_P4PORT is not set") {
			t.Fatalf("without the env: %q", got)
		}
		m := loadMachine(w.bridge)
		m.Env = map[string]ProjectEnv{"supernova": {Set: map[string]string{"SUPERNOVA_P4PORT": "ssl:supernova:1666"}}}
		if err := saveMachine(w.bridge, m); err != nil {
			t.Fatal(err)
		}
		if got := w.openVcsLine(); got != clean {
			t.Errorf("task open: %q", got)
		}
		t.Setenv("STARSHIP_TEST_P4_PENDING", "4242")
		if lead, why := w.runStart(); lead == "" {
			t.Fatalf("run start refused: %s", why)
		}
		if got := w.state().VcsState; got != "p4, client supernova-ws, task changelist 4242 (0 opened files), no other pending changelists; changelist 4242 was created for the task and recorded in task.md" {
			t.Errorf("run state %q", got)
		}
	})
	t.Run("path folder", func(t *testing.T) {
		if hostOS == "windows" {
			t.Skip("the fake p4 is not an .exe copy here")
		}
		w := p4World(t, vcs)
		exe, _ := os.Executable()
		data, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		write(t, filepath.Join(dir, "p4"), string(data))
		if err := os.Chmod(filepath.Join(dir, "p4"), 0o755); err != nil {
			t.Fatal(err)
		}
		p4Program = "p4"
		t.Setenv("PATH", t.TempDir())
		if got := w.openVcsLine(); got != "p4: not found on PATH" {
			t.Fatalf("without the env: %q", got)
		}
		m := loadMachine(w.bridge)
		m.Env = map[string]ProjectEnv{"supernova": {Path: []string{dir}}}
		if err := saveMachine(w.bridge, m); err != nil {
			t.Fatal(err)
		}
		if got := w.openVcsLine(); got != clean {
			t.Errorf("task open: %q", got)
		}
	})
	t.Run("task state binding", func(t *testing.T) {
		w := p4World(t, vcs)
		task := filepath.Join(w.bridge, "projects/supernova/tasks/auth-refactor/task.md")
		data, _ := os.ReadFile(task)
		write(t, task, strings.Replace(string(data), "pipeline: coding\n", "pipeline: coding\nbindings:\n  state: { command: \"echo supernova task state\" }\n", 1))
		if got := w.openVcsLine(); got != "supernova task state" {
			t.Errorf("task open: %q", got)
		}
		if lead, why := w.runStart(); lead == "" {
			t.Fatalf("refused: %s", why)
		}
		if got := w.state().VcsState; got != "supernova task state; changelist 4242 was created for the task and recorded in task.md" {
			t.Errorf("run state %q", got)
		}
	})
}

func TestRunP4StateNoTask(t *testing.T) {
	r := &RunFiles{Snap: &Snapshot{Bridge: t.TempDir()}}
	got, err := runP4State(r)
	if got != "" || err != nil {
		t.Errorf("runP4State with no task = %q, %v", got, err)
	}
}

// projectVcs adds a vcs: line to supernova's project.yaml.
func (w *world) projectVcs(line string) {
	w.t.Helper()
	p := filepath.Join(w.bridge, "projects/supernova/project.yaml")
	data, _ := os.ReadFile(p)
	write(w.t, p, string(data)+"\n"+line+"\n")
}

func TestP4ProjectKind(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake p4 is a Unix test binary")
	}
	t.Run("task with no vcs block is p4", func(t *testing.T) {
		w := p4World(t, "")
		w.projectVcs("vcs: { kind: p4 }")
		ws, _ := workspaceFor(w.bridge, "supernova", "auth-refactor")
		log := filepath.Join(t.TempDir(), "p4.log")
		t.Setenv("STARSHIP_TEST_P4_LOG", log)
		t.Setenv("STARSHIP_TEST_P4_INFO_CLIENT", "supernova-ws")
		t.Setenv("STARSHIP_TEST_P4_INFO_ROOT", filepath.Dir(ws))
		if got := w.openVcsLine(); got != "p4, client supernova-ws, no other pending changelists" {
			t.Errorf("task open: %q", got)
		}
		if lead, why := w.runStart(); lead == "" {
			t.Fatalf("refused: %s", why)
		}
		if got := w.state().VcsState; !strings.HasPrefix(got, "p4, client supernova-ws") || !strings.Contains(got, "changelist 4242 was created") {
			t.Errorf("run state %q", got)
		}
		data, _ := os.ReadFile(log)
		if !strings.Contains(string(data), "info\n") || !strings.Contains(string(data), "clients -e supernova-ws") {
			t.Errorf("p4 calls:\n%s", data)
		}
		task, _ := os.ReadFile(filepath.Join(w.bridge, "projects/supernova/tasks/auth-refactor/task.md"))
		if !strings.Contains(string(task), "vcs:\n  changelist: 4242\n") || strings.Contains(string(task), "client") || strings.Contains(string(task), "kind") {
			t.Errorf("task.md:\n%s", task)
		}
	})
	t.Run("task kind overrides", func(t *testing.T) {
		w := p4World(t, "{ kind: git }")
		w.projectVcs("vcs: { kind: p4 }")
		if got := w.openVcsLine(); strings.HasPrefix(got, "p4") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("task client skips the lookup", func(t *testing.T) {
		w := p4World(t, "{ client: supernova-ws }")
		w.projectVcs("vcs: { kind: p4 }")
		log := filepath.Join(t.TempDir(), "p4.log")
		t.Setenv("STARSHIP_TEST_P4_LOG", log)
		if got := w.openVcsLine(); got != "p4, client supernova-ws, no other pending changelists" {
			t.Errorf("got %q", got)
		}
		if data, _ := os.ReadFile(log); strings.Contains(string(data), "info") {
			t.Errorf("p4 calls:\n%s", data)
		}
	})
	t.Run("lookup problems", func(t *testing.T) {
		const hintText = "set P4CLIENT or P4CONFIG"
		for name, c := range map[string]struct {
			env     map[string]string
			want    string
			hint    bool
			missing bool
		}{
			"fails":      {map[string]string{"STARSHIP_TEST_P4_INFO": "fail"}, "info: fake p4: info failed", false, false},
			"no client":  {nil, "names no Perforce client; set P4CLIENT or P4CONFIG", true, false},
			"unknown":    {map[string]string{"STARSHIP_TEST_P4_INFO_CLIENT": "supernova-ws", "STARSHIP_TEST_P4_INFO_ROOT": "/", "STARSHIP_TEST_P4_CLIENT": "unknown"}, "client supernova-ws, found from the workspace", true, false},
			"other root": {map[string]string{"STARSHIP_TEST_P4_INFO_CLIENT": "supernova-ws", "STARSHIP_TEST_P4_INFO_ROOT": "/supernova-elsewhere"}, "is outside the root /supernova-elsewhere of client supernova-ws", true, false},
			"p4 missing": {nil, "p4: not found on PATH", false, true},
		} {
			t.Run(name, func(t *testing.T) {
				for k, v := range c.env {
					t.Setenv(k, v)
				}
				w := p4World(t, "")
				w.projectVcs("vcs: { kind: p4 }")
				if c.missing {
					old := p4Program
					p4Program = "supernova-no-such-p4"
					t.Cleanup(func() { p4Program = old })
				}
				got := w.openVcsLine()
				if !strings.Contains(got, c.want) || strings.Contains(got, "\n") || strings.Contains(got, hintText) != c.hint {
					t.Errorf("task open: %q, want %q, hint %v", got, c.want, c.hint)
				}
				if lead, why := w.runStart(); lead != "" || !strings.Contains(why, "could not start") {
					t.Fatalf("run start was not refused: %q %q", lead, why)
				}
				if st := w.state(); st.Status != "error" || !strings.Contains(st.Reason, c.want) || strings.Contains(st.Reason, hintText) != c.hint {
					t.Errorf("status %s reason %s, want %q, hint %v", st.Status, st.Reason, c.want, c.hint)
				}
			})
		}
	})
}

func TestP4RootHolds(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"foo/app", "foobar"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	foo := filepath.Join(dir, "foo")
	for name, c := range map[string]struct {
		root, ws string
		want     bool
	}{
		"inside":     {foo, filepath.Join(foo, "app"), true},
		"same":       {foo, foo, true},
		"prefix":     {foo, filepath.Join(dir, "foobar"), false},
		"trailing /": {foo + "/", filepath.Join(foo, "app"), true},
		"no root":    {"", foo, false},
	} {
		if got := p4RootHolds(c.root, c.ws, runtime.GOOS); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	for goos, c := range map[string]struct{ root, ws string }{
		"windows": {`C:\Foo`, `c:\foo\app`},
		"darwin":  {"/Foo", "/foo/app"},
	} {
		if !pathWithin(foldPath(c.ws, goos), c.root, goos) {
			t.Errorf("%s: %s not in %s", goos, c.ws, c.root)
		}
	}
}
