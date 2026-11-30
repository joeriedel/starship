// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const archiveItemI1 = `- id: I1
  title: Ship the launch plan
  status: done
  sources:
    - https://example.com/a
  log:
    - date: "2026-09-01"
      change: opened
      source: https://example.com/a
    - date: "2026-10-05"
      change: done
      source: https://example.com/a
`

const archiveItemI2 = `- id: I2
  title: Crew roster, no log
  status: dropped
  sources:
    - https://example.com/b
`

const archiveItemI3 = `- id: I3
  title: Check the hull
  status: done
  sources:
    - https://example.com/c
  log:
    - date: "2026-10-20"
      change: done
      source: https://example.com/c
`

func archivePath(w *world, rel ...string) string {
	return filepath.Join(append([]string{w.bridge, "notes", "secretary"}, rel...)...)
}

// archiveIDs reads the item ids of a starship-items file, failing the test when it does not parse.
func archiveIDs(t *testing.T, path string) []string {
	t.Helper()
	fb, found, err := secretaryBlock(path, itemsFence)
	if err != nil || !found {
		t.Fatalf("%s: found %v, err %v", path, found, err)
	}
	entries, _, err := blockEntries(path, fb, itemsFence, itemKeys)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range entries {
		ids = append(ids, m["id"].Value)
	}
	return ids
}

func TestMigrateItemsArchiveSplitsByLastLogMonth(t *testing.T) {
	w := sourcesWorld(t, sourcesYAML)
	write(t, archivePath(w, "items-archive.md"), "# Archive\n\nKept for the crew.\n\n```starship-items\n"+archiveItemI1+archiveItemI2+archiveItemI3+"```\n\nTrailing note.\n")
	note, err := migrateItemsArchive(w.bridge)
	if err != nil || !strings.Contains(note, "3 item") {
		t.Fatalf("note %q, err %v", note, err)
	}
	if ids := archiveIDs(t, archivePath(w, "items-archive", "2026-10.md")); strings.Join(ids, ",") != "I1,I3" {
		t.Errorf("2026-10 ids %v", ids)
	}
	if got := readState(t, w, "notes/secretary/items-archive/2026-10.md"); got != "```starship-items\n"+archiveItemI1+archiveItemI3+"```\n" {
		t.Errorf("2026-10:\n%s", got)
	}
	undated := readState(t, w, "notes/secretary/items-archive/undated.md")
	if ids := archiveIDs(t, archivePath(w, "items-archive", "undated.md")); strings.Join(ids, ",") != "I2" {
		t.Errorf("undated ids %v", ids)
	}
	for _, want := range []string{"# Archive", "Kept for the crew.", "Trailing note.", archiveItemI2} {
		if !strings.Contains(undated, want) {
			t.Errorf("undated lacks %q:\n%s", want, undated)
		}
	}
	if _, err := os.Stat(archivePath(w, "items-archive.md")); !os.IsNotExist(err) {
		t.Errorf("old archive remains: %v", err)
	}
	if note, err := migrateItemsArchive(w.bridge); note != "" || err != nil {
		t.Errorf("second run: %q, %v", note, err)
	}
}

func TestMigrateItemsArchiveSkipsIdsAlreadyThereAndFinishesARerun(t *testing.T) {
	w := sourcesWorld(t, sourcesYAML)
	existing := strings.Replace(archiveItemI1, "Ship the launch plan", "Existing title", 1)
	write(t, archivePath(w, "items-archive", "2026-10.md"), "```starship-items\n"+existing+"```\n")
	write(t, archivePath(w, "items-archive.md"), "Note.\n\n```starship-items\n"+archiveItemI1+archiveItemI3+archiveItemI2+"```\n")
	// A first run that stopped after writing undated.md leaves its text and item behind.
	write(t, archivePath(w, "items-archive", "undated.md"), "Note.\n\n```starship-items\n"+archiveItemI2+"```\n")
	if _, err := migrateItemsArchive(w.bridge); err != nil {
		t.Fatal(err)
	}
	got := readState(t, w, "notes/secretary/items-archive/2026-10.md")
	if got != "```starship-items\n"+existing+archiveItemI3+"```\n" {
		t.Errorf("2026-10:\n%s", got)
	}
	if got := readState(t, w, "notes/secretary/items-archive/undated.md"); got != "Note.\n\n```starship-items\n"+archiveItemI2+"```\n" {
		t.Errorf("undated:\n%s", got)
	}
	if _, err := os.Stat(archivePath(w, "items-archive.md")); !os.IsNotExist(err) {
		t.Errorf("old archive remains: %v", err)
	}
}

func TestMigrateItemsArchiveKeepsAFileThatDoesNotParse(t *testing.T) {
	w := sourcesWorld(t, sourcesYAML)
	bad := "```starship-items\n" + archiveItemI3 + "- id: I4\n  bogus: x\n```\n"
	write(t, archivePath(w, "items-archive.md"), bad)
	note, err := migrateItemsArchive(w.bridge)
	if err == nil || !strings.Contains(err.Error(), "items-archive.md") || note != "" {
		t.Fatalf("note %q, err %v", note, err)
	}
	if got := readState(t, w, "notes/secretary/items-archive.md"); got != bad {
		t.Errorf("old archive changed:\n%s", got)
	}
	if _, err := os.Stat(archivePath(w, "items-archive")); !os.IsNotExist(err) {
		t.Errorf("a file was written: %v", err)
	}
}

func TestMigrateItemsArchiveNothingToDo(t *testing.T) {
	w := sourcesWorld(t, sourcesYAML)
	if note, err := migrateItemsArchive(w.bridge); note != "" || err != nil {
		t.Fatalf("no archive: %q, %v", note, err)
	}
}

func TestSessionStartConvertsItemsArchive(t *testing.T) {
	w := sourcesWorld(t, sourcesYAML)
	write(t, archivePath(w, "items-archive.md"), "```starship-items\n"+archiveItemI1+"```\n")
	if ctx := sessionContext(w, "startup"); !strings.Contains(ctx, "converted the secretary's") {
		t.Errorf("session start does not report the conversion:\n%s", ctx)
	}
	if ids := archiveIDs(t, archivePath(w, "items-archive", "2026-10.md")); strings.Join(ids, ",") != "I1" {
		t.Errorf("ids %v", ids)
	}
	write(t, archivePath(w, "items-archive.md"), "```starship-items\n- id: I9\n  nope: 1\n```\n")
	if ctx := sessionContext(w, "startup"); !strings.Contains(ctx, "items-archive.md") {
		t.Errorf("session start does not report the error:\n%s", ctx)
	}
}
