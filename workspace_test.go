package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceSnapshotAndRefreshPreserveAgentFiles(t *testing.T) {
	home := t.TempDir()
	s, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	root, err := s.add("Release", nil)
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.add("Review", &root)
	if err != nil {
		t.Fatal(err)
	}
	grandchild, err := s.add("Run checks", &child)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := s.add("Peer review", &root)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.setStatus(child, "started"); err != nil {
		t.Fatal(err)
	}
	if err := s.setFlag(child, flagNext, true); err != nil {
		t.Fatal(err)
	}
	start, complete := "2026-10-20", "2026-10-21"
	if err := s.setSchedule(child, &start, &complete); err != nil {
		t.Fatal(err)
	}
	if err := s.addURL(child, "https://example.com/review"); err != nil {
		t.Fatal(err)
	}
	path, err := s.prepareWorkspace(child)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(home, "tasks", "2") {
		t.Fatalf("workspace path = %q", path)
	}
	for _, name := range []string{"AGENTS.md", "TASK.md", "agents", "messages", "repos"} {
		if _, err := os.Stat(filepath.Join(path, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	snapshot, err := os.ReadFile(filepath.Join(path, "TASK.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Task #2", "#1 [todo] \"Release\"", "#2 [started] \"Review\"", "#3 [todo] \"Run checks\"", "flags: next", "start: 2026-10-20", "complete by: 2026-10-21", "https://example.com/review"} {
		if !bytes.Contains(snapshot, []byte(want)) {
			t.Fatalf("snapshot lacks %q: %s", want, snapshot)
		}
	}
	if bytes.Contains(snapshot, []byte("Peer review")) {
		t.Fatalf("snapshot unexpectedly includes peer task %d", peer)
	}
	custom := []byte("Custom instructions\n")
	if err := os.WriteFile(filepath.Join(path, "AGENTS.md"), custom, 0600); err != nil {
		t.Fatal(err)
	}
	checkpoint := filepath.Join(path, "agents", "alice", "STATE.md")
	if err := os.Mkdir(filepath.Dir(checkpoint), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(checkpoint, []byte("next step: tests"), 0600); err != nil {
		t.Fatal(err)
	}
	message := filepath.Join(path, "messages", "handoff.md")
	if err := os.WriteFile(message, []byte("please review"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.setStatus(child, "blocked"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.prepareWorkspace(child); err != nil {
		t.Fatal(err)
	}
	updated, _ := os.ReadFile(filepath.Join(path, "TASK.md"))
	if !bytes.Contains(updated, []byte("#2 [blocked]")) {
		t.Fatalf("snapshot did not refresh: %s", updated)
	}
	for filename, want := range map[string]string{"AGENTS.md": string(custom), filepath.Join("agents", "alice", "STATE.md"): "next step: tests", filepath.Join("messages", "handoff.md"): "please review"} {
		got, err := os.ReadFile(filepath.Join(path, filename))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v; want %q", filename, got, err, want)
		}
	}
	if _, err := s.prepareWorkspace(grandchild); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceWebAndCLI(t *testing.T) {
	home := t.TempDir()
	s, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if _, err := s.add("Work", nil); err != nil {
		t.Fatal(err)
	}
	a, err := newWebApp(s, "127.0.0.1:8080")
	if err != nil {
		t.Fatal(err)
	}
	post := func(values url.Values) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/tasks/workspace", strings.NewReader(values.Encode()))
		req.Host = "127.0.0.1:8080"
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		response := httptest.NewRecorder()
		a.handler().ServeHTTP(response, req)
		return response
	}
	if response := post(url.Values{"id": {"1"}}); response.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF: %d", response.Code)
	}
	if response := post(url.Values{"csrf": {a.csrfToken}, "id": {"99"}}); response.Code != http.StatusBadRequest {
		t.Fatalf("missing task: %d", response.Code)
	}
	response := post(url.Values{"csrf": {a.csrfToken}, "id": {"1"}})
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/tasks/1#task-1" {
		t.Fatalf("workspace POST: %d, %q", response.Code, response.Header().Get("Location"))
	}
	req := httptest.NewRequest(http.MethodGet, "/tasks/1", nil)
	req.Host = "127.0.0.1:8080"
	page := httptest.NewRecorder()
	a.handler().ServeHTTP(page, req)
	if !strings.Contains(page.Body.String(), "Refresh workspace") || !strings.Contains(page.Body.String(), filepath.Join(home, "tasks", "1")) || strings.Contains(page.Body.String(), "Agent Deck") {
		t.Fatalf("workspace page missing path or contains old UI: %s", page.Body.String())
	}
	var out bytes.Buffer
	if err := run([]string{"workspace", "1"}, &out, func() (string, error) { return home, nil }); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), filepath.Join(home, "tasks", "1")) {
		t.Fatalf("CLI workspace output: %q", out.String())
	}
	out.Reset()
	if err := run([]string{"help", "workspace"}, &out, func() (string, error) { return home, nil }); err != nil || !strings.Contains(out.String(), "trackerator workspace ID") {
		t.Fatalf("CLI workspace help: %q, %v", out.String(), err)
	}
}

func TestWorkspaceRejectsSymlinkedTasksDirectory(t *testing.T) {
	home := t.TempDir()
	s, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	id, err := s.add("Do not follow symlink", nil)
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(home, "tasks")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.prepareWorkspace(id); err == nil {
		t.Fatal("workspace followed a symlinked tasks directory")
	}
	if _, err := os.Stat(filepath.Join(outside, "1")); !os.IsNotExist(err) {
		t.Fatalf("unexpected outside workspace: %v", err)
	}
}

func TestWorkspaceLeavesLegacyAgentDeckDataAndFiles(t *testing.T) {
	home := t.TempDir()
	s, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	id, err := s.add("Legacy", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`CREATE TABLE task_agent_deck (task_id INTEGER PRIMARY KEY, session_title TEXT NOT NULL, workspace_path TEXT NOT NULL, tool TEXT NOT NULL, repo_url TEXT NOT NULL DEFAULT '')`)
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(home, ".trackerator", "workspaces", "task-1")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "keep.txt"), []byte("old work"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("INSERT INTO task_agent_deck VALUES (?, ?, ?, ?, ?)", id, "old session", legacy, "shell", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.prepareWorkspace(id); err != nil {
		t.Fatal(err)
	}
	var title string
	if err := s.db.QueryRow("SELECT session_title FROM task_agent_deck WHERE task_id = ?", id).Scan(&title); err != nil || title != "old session" {
		t.Fatalf("legacy record = %q, %v", title, err)
	}
	if contents, err := os.ReadFile(filepath.Join(legacy, "keep.txt")); err != nil || string(contents) != "old work" {
		t.Fatalf("legacy file = %q, %v", contents, err)
	}
}
