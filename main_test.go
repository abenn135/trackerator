package main

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCLIStoresAndQueriesTasks(t *testing.T) {
	home := t.TempDir()
	runCommand := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(args, &out, func() (string, error) { return home, nil }); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	if got := runCommand("add", "Plan release"); got != "Created task 1: Plan release\n" {
		t.Fatalf("add output = %q", got)
	}
	if got := runCommand("subtask", "add", "1", "Review changes"); got != "Created subtask 2 under task 1: Review changes\n" {
		t.Fatalf("subtask output = %q", got)
	}
	if got := runCommand("list"); got != "1  [todo]  Plan release\n2  [todo]  (under 1)  Review changes\n" {
		t.Fatalf("list output = %q", got)
	}
	if got := runCommand("search", "REVIEW"); got != "2  [todo]  (under 1)  Review changes\n" {
		t.Fatalf("search output = %q", got)
	}
	if got := runCommand("show", "1"); !strings.Contains(got, "Status: todo\n") || !strings.Contains(got, "Subtasks:\n  2  [todo]  Review changes\n") {
		t.Fatalf("show output = %q", got)
	}
	if got := runCommand("show", "2"); !strings.Contains(got, "Parent: 1\n") {
		t.Fatalf("subtask output = %q", got)
	}

	path := filepath.Join(home, ".trackerator", "trackerator.db")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("database at %s: %v", path, err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("database permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestHelpTopics(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"help"}, "trackerator help [COMMAND]"},
		{[]string{"help", "add"}, "Create a top-level task"},
		{[]string{"help", "subtask"}, "PARENT_ID is the numeric ID"},
		{[]string{"help", "subtask", "add"}, "Usage: trackerator subtask add PARENT_ID TITLE"},
		{[]string{"help", "start"}, "status to started"},
		{[]string{"help", "block"}, "status to blocked"},
		{[]string{"help", "complete"}, "status to done"},
		{[]string{"help", "done"}, "Alias for \"complete\""},
		{[]string{"help", "serve"}, "local web interface"},
		{[]string{"help", "schedule"}, "YYYY-MM-DD"},
		{[]string{"help", "flag"}, "Flags are separate from status"},
		{[]string{"help", "flag", "add"}, "trackerator flag add ID next"},
		{[]string{"help", "url"}, "one or more HTTP(S) URLs"},
		{[]string{"help", "url", "add"}, "trackerator url add ID URL"},
		{[]string{"help", "list"}, "List all tasks in ID order"},
		{[]string{"help", "show"}, "including completed subtasks"},
		{[]string{"help", "search"}, "ignoring letter case"},
		{[]string{"help", "help"}, "Show the command overview"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			var out bytes.Buffer
			err := run(tt.args, &out, func() (string, error) {
				return "", errors.New("help should not access the home directory")
			})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), tt.want) {
				t.Fatalf("help output %q does not contain %q", out.String(), tt.want)
			}
		})
	}

	var out bytes.Buffer
	err := run([]string{"help", "missing"}, &out, func() (string, error) { return "", nil })
	if err == nil || !strings.Contains(err.Error(), "unknown help topic") {
		t.Fatalf("unknown topic error = %v", err)
	}
}

func TestTaskURLsThroughCLI(t *testing.T) {
	home := t.TempDir()
	runCommand := func(args ...string) (string, error) {
		t.Helper()
		var out bytes.Buffer
		err := run(args, &out, func() (string, error) { return home, nil })
		return out.String(), err
	}
	for _, args := range [][]string{{"add", "Parent"}, {"subtask", "add", "1", "Child"}} {
		if _, err := runCommand(args...); err != nil {
			t.Fatal(err)
		}
	}
	first := "https://example.com/review?a=1&b=2"
	second := "http://example.org/docs"
	for _, args := range [][]string{{"url", "add", "1", first}, {"url", "add", "1", second}, {"url", "add", "2", first}} {
		if _, err := runCommand(args...); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := runCommand("url", "list", "1"); err != nil || got != first+"\n"+second+"\n" {
		t.Fatalf("URL list = %q, error %v", got, err)
	}
	if got, err := runCommand("show", "2"); err != nil || !strings.Contains(got, "URLs:\n  "+first+"\n") {
		t.Fatalf("subtask URLs in show = %q, error %v", got, err)
	}
	for _, args := range [][]string{
		{"url", "add", "1", first},
		{"url", "add", "1", "javascript:alert(1)"},
		{"url", "add", "1", "https://user:pass@example.com"},
		{"url", "add", "999", first},
	} {
		if _, err := runCommand(args...); err == nil {
			t.Fatalf("expected error for %v", args)
		}
	}
	if _, err := runCommand("url", "remove", "1", first); err != nil {
		t.Fatal(err)
	}
	if got, err := runCommand("url", "list", "1"); err != nil || got != second+"\n" {
		t.Fatalf("URLs after removal = %q, error %v", got, err)
	}
	if got, err := runCommand("url", "list", "2"); err != nil || got != first+"\n" {
		t.Fatalf("subtask URLs after parent removal = %q, error %v", got, err)
	}
	if _, err := runCommand("url", "remove", "1", first); err == nil {
		t.Fatal("expected error removing an absent URL")
	}
}

func TestStatusesAndCompletedList(t *testing.T) {
	home := t.TempDir()
	runCommand := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(args, &out, func() (string, error) { return home, nil }); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	runCommand("add", "Parent")
	runCommand("subtask", "add", "1", "Child")
	if got := runCommand("start", "1"); got != "Task 1 is now started.\n" {
		t.Fatalf("start output = %q", got)
	}
	if got := runCommand("block", "2"); got != "Task 2 is now blocked.\n" {
		t.Fatalf("block output = %q", got)
	}
	if got := runCommand("list"); got != "1  [started]  Parent\n2  [blocked]  (under 1)  Child\n" {
		t.Fatalf("list output = %q", got)
	}
	if got := runCommand("complete", "2"); got != "Task 2 is now done.\n" {
		t.Fatalf("complete output = %q", got)
	}
	if got := runCommand("list"); got != "1  [started]  Parent\n" {
		t.Fatalf("list after completing child = %q", got)
	}
	if got := runCommand("list", "-a"); got != "1  [started]  Parent\n2  [done]  (under 1)  Child\n" {
		t.Fatalf("list -a output = %q", got)
	}
	if got := runCommand("show", "1"); !strings.Contains(got, "2  [done]  Child") {
		t.Fatalf("show completed child = %q", got)
	}
	if got := runCommand("search", "Child"); !strings.Contains(got, "2  [done]") {
		t.Fatalf("search completed child = %q", got)
	}
	runCommand("complete", "1")
	if got := runCommand("list"); got != "No tasks found.\n" {
		t.Fatalf("list after completing all = %q", got)
	}
	runCommand("start", "2")
	if got := runCommand("list"); got != "2  [started]  (under 1)  Child\n" {
		t.Fatalf("list after restarting child = %q", got)
	}
	if got := runCommand("done", "2"); got != "Task 2 is now done.\n" {
		t.Fatalf("done alias output = %q", got)
	}
	if got := runCommand("list"); got != "No tasks found.\n" {
		t.Fatalf("list after done alias = %q", got)
	}
	if got := runCommand("list", "-a"); !strings.Contains(got, "2  [done]  (under 1)  Child") {
		t.Fatalf("list -a after done alias = %q", got)
	}

	var out bytes.Buffer
	err := run([]string{"block", "999"}, &out, func() (string, error) { return home, nil })
	if err == nil || !strings.Contains(err.Error(), "task 999 not found") {
		t.Fatalf("missing task error = %v", err)
	}
}

func TestExistingDatabaseGetsTodoStatus(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".trackerator")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "trackerator.db"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE tasks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		parent_id INTEGER REFERENCES tasks(id),
		title TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO tasks (title) VALUES ('Existing task')"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := run([]string{"list"}, &out, func() (string, error) { return home, nil }); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "1  [todo]  Existing task\n" {
		t.Fatalf("migrated task = %q", got)
	}
	out.Reset()
	if err := run([]string{"schedule", "1", "--start", "2026-01-02"}, &out, func() (string, error) { return home, nil }); err != nil {
		t.Fatalf("schedule migrated task: %v", err)
	}
	out.Reset()
	if err := run([]string{"url", "add", "1", "https://example.com/legacy"}, &out, func() (string, error) { return home, nil }); err != nil {
		t.Fatalf("add URL to migrated task: %v", err)
	}
	out.Reset()
	if err := run([]string{"flag", "add", "1", "next"}, &out, func() (string, error) { return home, nil }); err != nil {
		t.Fatalf("flag migrated task: %v", err)
	}
}

func TestStatusDatabaseGainsScheduleColumns(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".trackerator")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(dir, "trackerator.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE tasks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		parent_id INTEGER REFERENCES tasks(id),
		title TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'todo',
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO tasks (title, status) VALUES ('Existing blocked task', 'blocked')"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	task, err := s.get(1)
	if err != nil || task.Status != "blocked" || task.StartDate.Valid || task.CompletionDate.Valid {
		t.Fatalf("migrated task = %#v, error %v", task, err)
	}
	start := "2026-10-01"
	if err := s.setSchedule(1, &start, nil); err != nil {
		t.Fatal(err)
	}
}

func TestScheduleDatesAndDueList(t *testing.T) {
	home := t.TempDir()
	runCommand := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(args, &out, func() (string, error) { return home, nil }); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	now := time.Now().In(time.Local)
	today := now.Format(dateLayout)
	yesterday := now.AddDate(0, 0, -1).Format(dateLayout)
	tomorrow := now.AddDate(0, 0, 1).Format(dateLayout)
	runCommand("add", "Parent")
	runCommand("subtask", "add", "1", "Child")
	runCommand("schedule", "1", "--start", yesterday, "--complete", today)
	runCommand("schedule", "2", "--start", today, "--complete", tomorrow)
	list := runCommand("list")
	for _, want := range []string{
		"Due now:",
		"Start due: #1 Parent (" + yesterday + ")",
		"Completion due: #1 Parent (" + today + ")",
		"Start due: #2 Child (" + today + ")",
		"[START DUE: " + yesterday + "]",
		"[COMPLETE DUE: " + today + "]",
		"[complete: " + tomorrow + "]",
	} {
		if !strings.Contains(list, want) {
			t.Fatalf("list %q does not contain %q", list, want)
		}
	}
	if strings.Contains(list, "Completion due: #2") {
		t.Fatalf("future completion marked due: %q", list)
	}
	runCommand("start", "1")
	if got := runCommand("list"); strings.Contains(got, "Start due: #1") || !strings.Contains(got, "Completion due: #1") {
		t.Fatalf("started task due rules: %q", got)
	}
	runCommand("done", "1")
	if got := runCommand("list", "-a"); strings.Contains(got, "due: #1") || !strings.Contains(got, "[start: "+yesterday+"]") {
		t.Fatalf("completed task due rules: %q", got)
	}
	runCommand("schedule", "2", "--start", "none")
	if got := runCommand("show", "2"); strings.Contains(got, "Scheduled start:") || !strings.Contains(got, "Scheduled completion: "+tomorrow) {
		t.Fatalf("omitted completion date not preserved: %q", got)
	}
	runCommand("schedule", "2", "--complete", "none")
	if got := runCommand("show", "2"); strings.Contains(got, "Scheduled start:") || strings.Contains(got, "Scheduled completion:") {
		t.Fatalf("cleared schedule still visible: %q", got)
	}

	var out bytes.Buffer
	for _, args := range [][]string{
		{"schedule", "2", "--start", "2026-02-30"},
		{"schedule", "2", "--start", tomorrow, "--complete", yesterday},
	} {
		if err := run(args, &out, func() (string, error) { return home, nil }); err == nil {
			t.Fatalf("expected invalid schedule error for %v", args)
		}
	}
}

func TestTaskFlagsThroughCLI(t *testing.T) {
	home := t.TempDir()
	runCommand := func(args ...string) (string, error) {
		t.Helper()
		var out bytes.Buffer
		err := run(args, &out, func() (string, error) { return home, nil })
		return out.String(), err
	}
	for _, args := range [][]string{{"add", "Parent"}, {"subtask", "add", "1", "Child"}} {
		if _, err := runCommand(args...); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := runCommand("flag", "list", "2"); err != nil || got != "No flags for task 2.\n" {
		t.Fatalf("empty flags = %q, error %v", got, err)
	}
	for range 2 {
		if got, err := runCommand("flag", "add", "2", "next"); err != nil || got != "Set next-to-do flag for task 2.\n" {
			t.Fatalf("set flag = %q, error %v", got, err)
		}
	}
	if got, err := runCommand("flag", "list", "2"); err != nil || got != "next\n" {
		t.Fatalf("flags = %q, error %v", got, err)
	}
	if got, err := runCommand("show", "2"); err != nil || !strings.Contains(got, "Flags: next\n") {
		t.Fatalf("show flags = %q, error %v", got, err)
	}
	if got, err := runCommand("list"); err != nil || !strings.Contains(got, "Next to do:\n  #2 Child\n") || !strings.Contains(got, "2  [todo]  (under 1)  Child  [NEXT TO DO]") {
		t.Fatalf("flagged list = %q, error %v", got, err)
	}
	s, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if err := s.setFlag(2, "waiting_on_review", true); err != nil {
		t.Fatal(err)
	}
	if _, err := runCommand("complete", "2"); err != nil {
		t.Fatal(err)
	}
	if got, err := runCommand("list", "-a"); err != nil || strings.Contains(got, "Next to do:") || !strings.Contains(got, "2  [done]  (under 1)  Child") || strings.Contains(got, "[NEXT TO DO]") {
		t.Fatalf("completed flagged list = %q, error %v", got, err)
	}
	if got, err := runCommand("flag", "list", "2"); err != nil || got != "waiting_on_review\n" {
		t.Fatalf("flags after completion = %q, error %v", got, err)
	}
	if _, err := runCommand("start", "2"); err != nil {
		t.Fatal(err)
	}
	if got, err := runCommand("list"); err != nil || strings.Contains(got, "Next to do:") {
		t.Fatalf("reopened task still flagged next to do = %q, error %v", got, err)
	}
	if _, err := runCommand("flag", "add", "2", "next"); err != nil {
		t.Fatal(err)
	}
	if got, err := runCommand("flag", "remove", "2", "next"); err != nil || got != "Cleared next-to-do flag for task 2.\n" {
		t.Fatalf("clear flag = %q, error %v", got, err)
	}
	if got, err := runCommand("list"); err != nil || strings.Contains(got, "Next to do:") || strings.Contains(got, "[NEXT TO DO]") {
		t.Fatalf("cleared flag list = %q, error %v", got, err)
	}
	if _, err := runCommand("flag", "add", "2", "unknown"); err == nil || !strings.Contains(err.Error(), "unknown flag") {
		t.Fatalf("unsupported flag error = %v", err)
	}
	if _, err := runCommand("flag", "add", "999", "next"); err == nil || !strings.Contains(err.Error(), "task 999 not found") {
		t.Fatalf("missing task error = %v", err)
	}

	child, err := s.get(2)
	if err != nil || !child.hasFlag("waiting_on_review") || child.hasFlag(flagNext) {
		t.Fatalf("extensible stored flags = %#v, error %v", child.Flags, err)
	}
}

func TestSubtaskNeedsExistingParent(t *testing.T) {
	home := t.TempDir()
	var out bytes.Buffer
	err := run([]string{"subtask", "add", "42", "Orphan"}, &out, func() (string, error) { return home, nil })
	if err == nil || !strings.Contains(err.Error(), "task 42 not found") {
		t.Fatalf("error = %v", err)
	}
	if err := run([]string{"show", "0"}, &out, func() (string, error) { return home, nil }); err == nil {
		t.Fatal("expected invalid ID error")
	}
}

func TestServeRejectsInvalidPortBeforeOpeningDatabase(t *testing.T) {
	var out bytes.Buffer
	err := run([]string{"serve", "-port", "0"}, &out, func() (string, error) {
		return "", errors.New("should not access home")
	})
	if err == nil || !strings.Contains(err.Error(), "invalid port") {
		t.Fatalf("invalid port error = %v", err)
	}
}
