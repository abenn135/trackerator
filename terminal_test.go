package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTerminalRecordPersistsAgentAndSession(t *testing.T) {
	home := t.TempDir()
	s, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	id, err := s.add("Example", nil)
	if err != nil {
		t.Fatal(err)
	}
	record, err := s.createTerminalRecord(id, "claude")
	if err != nil {
		t.Fatal(err)
	}
	if len(record.ClaudeSessionID) != 36 || record.Started {
		t.Fatalf("new terminal record = %#v", record)
	}
	if err := s.markTerminalStarted(id); err != nil {
		t.Fatal(err)
	}
	loaded, found, err := s.terminalRecord(id)
	if err != nil || !found || !loaded.Started || loaded.Agent != "claude" || loaded.ClaudeSessionID != record.ClaudeSessionID {
		t.Fatalf("persisted terminal = %#v, found %v, error %v", loaded, found, err)
	}
	if got := agentLaunchCommand("/bin/claude", loaded, false); got != "'/bin/claude' --session-id '"+record.ClaudeSessionID+"'" {
		t.Fatalf("Claude new session command = %q", got)
	}
	if got := agentLaunchCommand("/bin/claude", loaded, true); got != "'/bin/claude' --resume '"+record.ClaudeSessionID+"'" {
		t.Fatalf("Claude resume command = %q", got)
	}
	if got := agentLaunchCommand("/bin/codex", terminalRecord{Agent: "codex"}, false); got != "'/bin/codex'" {
		t.Fatalf("Codex new session command = %q", got)
	}
	if got := agentLaunchCommand("/bin/codex", terminalRecord{Agent: "codex"}, true); got != "'/bin/codex' resume --last" {
		t.Fatalf("Codex resume command = %q", got)
	}
}

func TestClaudeResumesOnlySavedSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	s, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	m := &terminalManager{store: s}
	record := terminalRecord{Agent: "claude", ClaudeSessionID: "8519422a-9c8e-4399-b295-288936b8cc1f", Started: true}
	if m.canResume(record) {
		t.Fatal("a started Claude terminal without a saved transcript should not resume")
	}
	transcript := filepath.Join(home, ".claude", "projects", "-Users-example-tasks-1", record.ClaudeSessionID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !m.canResume(record) {
		t.Fatal("a saved Claude transcript should resume")
	}
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	if m.canResume(record) {
		t.Fatal("CLAUDE_CONFIG_DIR should replace ~/.claude")
	}
	if m.canResume(terminalRecord{Agent: "codex"}) || !m.canResume(terminalRecord{Agent: "codex", Started: true}) {
		t.Fatal("Codex should resume once its terminal has started")
	}
}

func TestWebTerminalFormRequiresToken(t *testing.T) {
	s, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if _, err := s.add("Example", nil); err != nil {
		t.Fatal(err)
	}
	a, err := newWebApp(s, "127.0.0.1:8080")
	if err != nil {
		t.Fatal(err)
	}
	cookieHeader := ""
	request := func(method, path string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		var body string
		if form != nil {
			body = form.Encode()
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "127.0.0.1:8080"
		if cookieHeader != "" {
			req.Header.Set("Cookie", cookieHeader)
		}
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		response := httptest.NewRecorder()
		a.handler().ServeHTTP(response, req)
		return response
	}
	page := request(http.MethodGet, "/tasks/1", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `action="/tasks/terminal/open" target="_blank"`) || !strings.Contains(page.Body.String(), "Open workspace terminal") || !strings.Contains(page.Body.String(), `href="/preferences"`) || strings.Contains(page.Body.String(), "<select") {
		t.Fatalf("terminal form: status %d, body %q", page.Code, page.Body.String())
	}
	response := request(http.MethodPost, "/tasks/terminal/open", url.Values{"id": {"1"}})
	if response.Code != http.StatusForbidden {
		t.Fatalf("missing form token: status %d", response.Code)
	}
	page = request(http.MethodGet, "/preferences", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `action="/preferences"`) || !strings.Contains(page.Body.String(), `value="codex" selected`) || strings.Contains(page.Body.String(), "Preferences saved.") {
		t.Fatalf("default preferences page: status %d, body %q", page.Code, page.Body.String())
	}
	response = request(http.MethodPost, "/preferences", url.Values{"agent": {"claude"}})
	if response.Code != http.StatusForbidden {
		t.Fatalf("missing preference token: status %d", response.Code)
	}
	response = request(http.MethodPost, "/preferences", url.Values{"csrf": {a.csrfToken}, "agent": {"unknown"}})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid preference: status %d", response.Code)
	}
	response = request(http.MethodPost, "/preferences", url.Values{"csrf": {a.csrfToken}, "agent": {"claude"}})
	if response.Code != http.StatusSeeOther || response.Header().Get("Location") != "/preferences?saved=1" {
		t.Fatalf("save preference: status %d, redirect %q", response.Code, response.Header().Get("Location"))
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != agentPreferenceCookie || cookies[0].Value != "claude" || cookies[0].Path != "/" || cookies[0].MaxAge <= 0 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("saved preference cookie = %#v", cookies)
	}
	cookieHeader = agentPreferenceCookie + "=claude"
	page = request(http.MethodGet, "/preferences?saved=1", nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), `value="claude" selected`) || !strings.Contains(page.Body.String(), "Preferences saved.") {
		t.Fatalf("stored preference page: status %d, body %q", page.Code, page.Body.String())
	}
}

func TestTaskTerminalIntegration(t *testing.T) {
	if os.Getenv("TRACKERATOR_TERMINAL_INTEGRATION") != "1" {
		t.Skip("set TRACKERATOR_TERMINAL_INTEGRATION=1 to test tmux and ttyd")
	}
	for _, name := range []string{"tmux", "ttyd"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("%s is not installed", name)
		}
	}
	tmuxDir, err := os.MkdirTemp("/private/tmp", "trktr-tmux-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmuxDir) })
	t.Setenv("TMUX_TMPDIR", tmuxDir)
	bin := t.TempDir()
	agent := filepath.Join(bin, "codex")
	if err := os.WriteFile(agent, []byte("#!/bin/sh\necho TRACKERATOR_AGENT_$1\nsleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho TRACKERATOR_CLAUDE_$1_$2\nsleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home, err := os.MkdirTemp("/private/tmp", "trktr-home-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	// Run from a directory that no longer exists. If a tmux server inherited this
	// as its working directory, it would start every new pane here, regardless of
	// the directory that -c names.
	deleted := t.TempDir()
	t.Chdir(deleted)
	if err := os.Remove(deleted); err != nil {
		t.Fatal(err)
	}
	s, err := openStore(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	id, err := s.add("Example", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := &terminalManager{store: s}
	t.Cleanup(m.close)
	t.Cleanup(func() { _ = runTmux("kill-session", "-t", "="+terminalSessionName(id)) })
	if err := m.open(id, "codex"); err != nil {
		t.Fatal(err)
	}
	assertPaneText := func(taskID int64, want string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			output, _ := tmuxCommand("capture-pane", "-p", "-t", terminalSessionName(taskID)+":0.0").Output()
			if strings.Contains(string(output), want) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("agent pane did not show %q", want)
	}
	assertPaneText(id, "TRACKERATOR_AGENT_")
	panes, err := tmuxCommand("list-panes", "-t", terminalSessionName(id)+":0", "-F", "#{pane_index}").Output()
	if err != nil || strings.TrimSpace(string(panes)) != "0\n1" {
		t.Fatalf("tmux panes = %q, error %v", panes, err)
	}
	bottomPath, err := tmuxCommand("display-message", "-p", "-t", terminalSessionName(id)+":0.1", "#{pane_current_path}").Output()
	if err != nil || strings.TrimSpace(string(bottomPath)) != m.store.workspacePath(id) {
		t.Fatalf("shell pane path = %q, error %v", bottomPath, err)
	}
	if err := runTmux("kill-session", "-t", "="+terminalSessionName(id)); err != nil {
		t.Fatal(err)
	}
	if err := m.open(id, "claude"); err != nil {
		t.Fatal(err)
	}
	assertPaneText(id, "TRACKERATOR_AGENT_resume")

	server := httptest.NewUnstartedServer(nil)
	a, err := newWebApp(s, server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = a.handler()
	server.Start()
	defer server.Close()
	response, err := http.Get(server.URL + terminalBasePath(id) + "/")
	if err != nil {
		t.Fatal(err)
	}
	page, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || !strings.Contains(string(page), "ttyd") {
		t.Fatalf("proxied terminal: status %d, body %q, error %v", response.StatusCode, page, err)
	}
	websocketStatus := func(origin string) int {
		t.Helper()
		conn, err := net.Dial("tcp", server.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := fmt.Fprintf(conn, "GET %s/ws HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Protocol: tty\r\n\r\n", terminalBasePath(id), server.Listener.Addr().String(), origin); err != nil {
			t.Fatal(err)
		}
		response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return response.StatusCode
	}
	if got := websocketStatus("https://example.com"); got == http.StatusSwitchingProtocols {
		t.Fatalf("cross-origin terminal websocket was accepted")
	}
	if got := websocketStatus(server.URL); got != http.StatusSwitchingProtocols {
		t.Fatalf("same-origin terminal websocket: status %d", got)
	}
	claudeID, err := s.add("Claude task", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runTmux("kill-session", "-t", "="+terminalSessionName(claudeID)) })
	if err := m.open(claudeID, "claude"); err != nil {
		t.Fatal(err)
	}
	record, found, err := s.terminalRecord(claudeID)
	if err != nil || !found {
		t.Fatalf("Claude terminal record = %#v, found %v, error %v", record, found, err)
	}
	assertPaneText(claudeID, "TRACKERATOR_CLAUDE_--session-id_"+record.ClaudeSessionID)
	if _, err := os.Stat(filepath.Join(s.workspacePath(claudeID), "CLAUDE.md")); err != nil {
		t.Fatalf("Claude workspace instructions: %v", err)
	}
	reopenClaude := func() {
		t.Helper()
		if err := runTmux("kill-session", "-t", "="+terminalSessionName(claudeID)); err != nil {
			t.Fatal(err)
		}
		if err := m.open(claudeID, "claude"); err != nil {
			t.Fatal(err)
		}
	}
	// The fake Claude saves no transcript, so there is nothing to resume yet.
	reopenClaude()
	assertPaneText(claudeID, "TRACKERATOR_CLAUDE_--session-id_"+record.ClaudeSessionID)
	transcript := filepath.Join(home, ".claude", "projects", "workspace", record.ClaudeSessionID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reopenClaude()
	assertPaneText(claudeID, "TRACKERATOR_CLAUDE_--resume_"+record.ClaudeSessionID)
}
