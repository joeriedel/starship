// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

var itemKeys = []string{"id", "title", "goal", "status", "due", "sources", "tasks", "log"}

// archivedItem is one item of an archive's block as written, with the archive file it belongs in.
type archivedItem struct {
	id, target string
	raw        []string
}

// lastLogDate is the date of an item's last log entry, or "" when it has no readable one.
func lastLogDate(m map[string]*yaml.Node) string {
	log := m["log"]
	if log == nil || log.Kind != yaml.SequenceNode || len(log.Content) == 0 {
		return ""
	}
	last := log.Content[len(log.Content)-1]
	if last.Kind != yaml.MappingNode {
		return ""
	}
	for i := 0; i+1 < len(last.Content); i += 2 {
		if last.Content[i].Value == "date" {
			if d := strings.TrimSpace(last.Content[i+1].Value); validDate(d) {
				return d
			}
		}
	}
	return ""
}

// leadingSpace is the indentation of a line.
func leadingSpace(l string) string { return l[:len(l)-len(strings.TrimLeft(l, " \t"))] }

// readArchiveItems splits the old items-archive.md into its items, each as the lines it was written in with its indentation removed, and the non-blank lines outside the block.
func readArchiveItems(path string) (items []archivedItem, outside []string, err error) {
	fb, _, err := secretaryBlock(path, itemsFence)
	if err != nil {
		return nil, nil, err
	}
	entries, starts, err := blockEntries(path, fb, itemsFence, itemKeys)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	lines := strings.Split(string(data), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r")
	}
	for i, l := range lines {
		if (i < fb.first || i > fb.last) && strings.TrimSpace(l) != "" {
			outside = append(outside, l)
		}
	}
	for i, m := range entries {
		from, to := starts[i]-1, fb.last
		if i+1 < len(entries) {
			to = starts[i+1] - 1
		}
		if i == 0 {
			for _, l := range lines[fb.first+1 : from] {
				if strings.TrimSpace(l) != "" {
					outside = append(outside, l)
				}
			}
		}
		if from >= to || !strings.HasPrefix(strings.TrimSpace(lines[from]), "-") {
			return nil, nil, blockProblem{path, starts[i]}.errorf("each item must start on its own line with a dash")
		}
		for to > from && strings.TrimSpace(lines[to-1]) == "" {
			to--
		}
		indent := leadingSpace(lines[from])
		raw := make([]string, 0, to-from)
		for _, l := range lines[from:to] {
			raw = append(raw, strings.TrimPrefix(l, indent))
		}
		id, err := textField(path, m, "id", starts[i], true)
		if err != nil {
			return nil, nil, err
		}
		target := "undated"
		if d := lastLogDate(m); d != "" {
			target = d[:7]
		}
		items = append(items, archivedItem{id: id, target: target, raw: raw})
	}
	return items, outside, nil
}

// addToArchiveFile adds items, and for undated.md the text outside the old block, to the starship-items block of path, creating the file when it is missing. An item whose id is already there, and text already there, are not added again.
func addToArchiveFile(bridge, path string, items []archivedItem, outside []string) error {
	var lines []string
	var have map[string]bool
	indent := ""
	var fb fencedBlock
	data, err := os.ReadFile(path)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if exists {
		found := false
		if fb, found, err = secretaryBlock(path, itemsFence); err != nil || !found {
			return err
		}
		entries, starts, err := blockEntries(path, fb, itemsFence, itemKeys)
		if err != nil {
			return err
		}
		have = map[string]bool{}
		for i, m := range entries {
			if n := m["id"]; n != nil {
				have[strings.TrimSpace(n.Value)] = true
			}
			if i == 0 {
				indent = leadingSpace(strings.TrimRight(strings.Split(string(data), "\n")[starts[0]-1], "\r"))
			}
		}
		lines = strings.Split(string(data), "\n")
	} else {
		have = map[string]bool{}
	}
	var added []string
	for _, it := range items {
		if have[it.id] {
			continue
		}
		have[it.id] = true
		for _, l := range it.raw {
			if l == "" {
				added = append(added, l)
			} else {
				added = append(added, indent+l)
			}
		}
	}
	var text []string
	if len(outside) > 0 && !strings.Contains(string(data), strings.Join(outside, "\n")) {
		text = append(append(text, outside...), "")
	}
	var out []string
	if exists {
		out = append(out, lines[:fb.first]...)
		out = append(out, text...)
		out = append(out, lines[fb.first:fb.last]...)
		out = append(out, added...)
		out = append(out, lines[fb.last:]...)
	} else {
		out = append(out, text...)
		out = append(out, "```"+itemsFence)
		out = append(out, added...)
		out = append(out, "```", "")
	}
	// The result must still be one valid block that holds every item.
	check, err := fencedBlocks(out, itemsFence)
	if err != nil || len(check) != 1 {
		return fmt.Errorf("%s: could not add the items to its %s block", path, itemsFence)
	}
	entries, _, err := blockEntries(path, check[0], itemsFence, itemKeys)
	if err != nil {
		return err
	}
	if len(entries) != len(have) {
		return fmt.Errorf("%s: could not add the items to its %s block", path, itemsFence)
	}
	return writeFileAtomic(bridge, path, []byte(strings.Join(out, "\n")))
}

// migrateItemsArchive converts notes/secretary/items-archive.md into one notes/secretary/items-archive/<YYYY-MM>.md file per month of each item's last log entry. Items with no readable last log date, and the text outside the old block, go to undated.md. An item whose id is already in its file is skipped, and the old file is removed only once every item is written, so a rerun after an interruption finishes without duplicates. A file that does not parse is kept and its problem returned. It says what it did, or "" when there was nothing to convert.
func migrateItemsArchive(bridge string) (string, error) {
	oldPath := filepath.Join(secretaryDir(bridge), "items-archive.md")
	if _, err := os.Stat(oldPath); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("converting the secretary's archive: %v", err)
	}
	items, outside, err := readArchiveItems(oldPath)
	if err != nil {
		return "", fmt.Errorf("converting the secretary's archive: %v; the old file is left in place", err)
	}
	dir := filepath.Join(secretaryDir(bridge), "items-archive")
	var order []string
	byTarget := map[string][]archivedItem{}
	for _, it := range items {
		if _, ok := byTarget[it.target]; !ok {
			order = append(order, it.target)
		}
		byTarget[it.target] = append(byTarget[it.target], it)
	}
	if len(outside) > 0 && byTarget["undated"] == nil {
		order = append(order, "undated")
	}
	for _, name := range order {
		var text []string
		if name == "undated" {
			text = outside
		}
		path := filepath.Join(dir, name+".md")
		if err := addToArchiveFile(bridge, path, byTarget[name], text); err != nil {
			return "", fmt.Errorf("converting %s: %v; the old file is left in place", oldPath, err)
		}
	}
	if err := os.Remove(oldPath); err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("converting %s: removing it: %v; its items are already in %s, so run the conversion again", oldPath, err, dir)
	}
	return fmt.Sprintf("starship: converted the secretary's notes/secretary/items-archive.md into one file per month under notes/secretary/items-archive/ (%d item(s), %d file(s)).", len(items), len(order)), nil
}
