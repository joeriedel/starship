// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// mailLineFields reads what a conversion needs from a mail-record line without requiring the rest of it to parse: the message id when the line starts like a mail record, and the received date when it is valid.
func mailLineFields(line string) (id, day string) {
	f := strings.SplitN(line, " | ", 7)
	if len(f) < 3 || mailSourceRe.FindStringSubmatch(f[0]) == nil || strings.TrimSpace(f[2]) == "" {
		return "", ""
	}
	if len(f) >= 4 && validDate(f[3]) {
		return f[2], f[3]
	}
	return f[2], ""
}

// sameMailRecord reports whether an existing line of a day file stands for the same message as a line being converted: the same message id, or the same whole line when the converted line has no id.
func sameMailRecord(existing, line, id string) bool {
	if id == "" {
		return existing == line
	}
	eid, _ := mailLineFields(existing)
	return eid == id
}

var mailMonthFileRe = regexp.MustCompile(`^\d{4}-\d{2}\.md$`)

// migrateMailRead converts the reader's older mail records into one reader/mail-read/<source>/<YYYY-MM-DD>.md file per received day: the oldest layout, one reader/mail-read/<source>.md file per source, and the month files reader/mail-read/<source>/<YYYY-MM>.md. Each line goes by its own received date, and lines with no readable received date go to undated.md. A line whose message id is already in its day file is skipped, and an old file is removed only once all its lines are written, so a rerun after an interruption finishes without duplicates. Other files in a source folder are left alone. It says what it did, or "" when there was nothing to convert.
func migrateMailRead(bridge string) (string, error) {
	dir := filepath.Join(bridge, "reader", "mail-read")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", fmt.Errorf("converting the reader's mail records: %v", err)
	}
	var sources, months []string
	for _, e := range entries {
		switch {
		case e.IsDir():
			subs, err := os.ReadDir(filepath.Join(dir, e.Name()))
			if err != nil {
				return "", fmt.Errorf("converting the reader's mail records: %v", err)
			}
			for _, sub := range subs {
				if mailMonthFileRe.MatchString(sub.Name()) && sub.Type().IsRegular() {
					done, err := convertMailFile(bridge, filepath.Join(dir, e.Name(), sub.Name()), filepath.Join(dir, e.Name()))
					if err != nil {
						return "", err
					}
					if done {
						months = append(months, e.Name()+"/"+sub.Name())
					}
				}
			}
		case strings.HasSuffix(e.Name(), ".md") && e.Type().IsRegular():
			done, err := migrateMailSource(bridge, dir, e.Name())
			if err != nil {
				return "", err
			}
			if done {
				sources = append(sources, strings.TrimSuffix(e.Name(), ".md"))
			}
		}
	}
	if len(sources) == 0 && len(months) == 0 {
		return "", nil
	}
	return fmt.Sprintf("starship: converted the reader's mail records into one file per received day under reader/mail-read/<source>/ (%d source file(s), %d month file(s)).", len(sources), len(months)), nil
}

// migrateMailSource converts one old source file in dir into day files in dir/<source>. An old file that is already gone was converted by a concurrent run, so it is skipped and reports false.
func migrateMailSource(bridge, dir, name string) (bool, error) {
	return convertMailFile(bridge, filepath.Join(dir, name), filepath.Join(dir, strings.TrimSuffix(name, ".md")))
}

// convertMailFile moves the lines of oldPath into the day files of targetDir, then removes oldPath. An old file that is already gone reports false.
func convertMailFile(bridge, oldPath, targetDir string) (bool, error) {
	data, err := os.ReadFile(oldPath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("converting %s: %v; the old file is left in place", oldPath, err)
	}
	files := map[string][]string{}
	var order []string
	for _, line := range splitStateLines(data) {
		id, day := mailLineFields(line)
		name := "undated"
		if day != "" {
			name = day
		}
		path := filepath.Join(targetDir, name+".md")
		lines, ok := files[path]
		if !ok {
			existing, err := os.ReadFile(path)
			if err != nil && !os.IsNotExist(err) {
				return false, fmt.Errorf("converting %s: %v; the old file is left in place", oldPath, err)
			}
			lines = splitStateLines(existing)
			order = append(order, path)
		}
		if !slices.ContainsFunc(lines, func(l string) bool { return sameMailRecord(l, line, id) }) {
			lines = append(lines, line)
		}
		files[path] = lines
	}
	for _, path := range order {
		if err := writeFileAtomic(bridge, path, []byte(strings.Join(files[path], "\n")+"\n")); err != nil {
			return false, fmt.Errorf("converting %s: writing %s: %v; the old file is left in place", oldPath, path, err)
		}
	}
	if err := os.Remove(oldPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("converting %s: removing it: %v; its lines are already in %s, so run the conversion again", oldPath, err, targetDir)
	}
	return true, nil
}

// migrateRecords runs every record conversion: the reader's mail records and the secretary's archive. It returns the notes of what it did and the errors of what failed.
func migrateRecords(bridge string) (string, error) {
	mailNote, mailErr := migrateMailRead(bridge)
	archiveNote, archiveErr := migrateItemsArchive(bridge)
	note := strings.TrimSpace(mailNote + "\n" + archiveNote)
	return note, errors.Join(mailErr, archiveErr)
}

// readerMailRefusal converts the records before a reader is dispatched, and refuses the dispatch only when the mail records fail to convert; the reader never reads the archive, whose errors are reported elsewhere.
func readerMailRefusal(bridge string, in *HookInput) string {
	if sub, _ := in.ToolInput["subagent_type"].(string); sub != "reader" {
		return ""
	}
	migrateItemsArchive(bridge)
	if _, err := migrateMailRead(bridge); err != nil {
		return "the reader's mail records are in an old layout and could not be converted: " + err.Error()
	}
	return ""
}
