package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type terminalRecord struct {
	Agent           string
	ClaudeSessionID string
	Started         bool
}

func (s *store) terminalRecords() (map[int64]terminalRecord, error) {
	rows, err := s.db.Query("SELECT task_id, agent, COALESCE(claude_session_id, ''), started FROM task_terminals")
	if err != nil {
		return nil, fmt.Errorf("list task terminals: %w", err)
	}
	defer rows.Close()
	records := make(map[int64]terminalRecord)
	for rows.Next() {
		var id int64
		var record terminalRecord
		if err := rows.Scan(&id, &record.Agent, &record.ClaudeSessionID, &record.Started); err != nil {
			return nil, fmt.Errorf("read task terminal: %w", err)
		}
		records[id] = record
	}
	return records, rows.Err()
}

func (s *store) terminalRecord(id int64) (terminalRecord, bool, error) {
	var record terminalRecord
	err := s.db.QueryRow("SELECT agent, COALESCE(claude_session_id, ''), started FROM task_terminals WHERE task_id = ?", id).
		Scan(&record.Agent, &record.ClaudeSessionID, &record.Started)
	if errors.Is(err, sql.ErrNoRows) {
		return terminalRecord{}, false, nil
	}
	if err != nil {
		return terminalRecord{}, false, fmt.Errorf("get task terminal: %w", err)
	}
	return record, true, nil
}

func (s *store) createTerminalRecord(id int64, agent string) (terminalRecord, error) {
	record := terminalRecord{Agent: agent}
	if agent == "claude" {
		var value [16]byte
		if _, err := rand.Read(value[:]); err != nil {
			return terminalRecord{}, fmt.Errorf("create Claude session ID: %w", err)
		}
		value[6] = (value[6] & 0x0f) | 0x40
		value[8] = (value[8] & 0x3f) | 0x80
		raw := hex.EncodeToString(value[:])
		record.ClaudeSessionID = raw[:8] + "-" + raw[8:12] + "-" + raw[12:16] + "-" + raw[16:20] + "-" + raw[20:]
	}
	if _, err := s.db.Exec("INSERT INTO task_terminals (task_id, agent, claude_session_id) VALUES (?, ?, ?)", id, agent, record.ClaudeSessionID); err != nil {
		return terminalRecord{}, fmt.Errorf("save task terminal: %w", err)
	}
	return record, nil
}

func (s *store) markTerminalStarted(id int64) error {
	if _, err := s.db.Exec("UPDATE task_terminals SET started = 1 WHERE task_id = ?", id); err != nil {
		return fmt.Errorf("mark task terminal started: %w", err)
	}
	return nil
}

type terminalManager struct {
	store   *store
	mu      sync.Mutex
	bridges map[int64]*exec.Cmd
	closing bool
}

func (m *terminalManager) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closing = true
	for _, command := range m.bridges {
		_ = command.Process.Kill()
	}
}

func terminalSessionName(id int64) string { return "trackerator-" + strconv.FormatInt(id, 10) }

func terminalBasePath(id int64) string {
	return "/tasks/" + strconv.FormatInt(id, 10) + "/terminal"
}

func (m *terminalManager) socketPath(id int64) string {
	return filepath.Join(m.store.home, ".trackerator", "terminals", strconv.FormatInt(id, 10)+".sock")
}

func (m *terminalManager) open(id int64, agent string) error {
	if agent != "codex" && agent != "claude" {
		return fmt.Errorf("choose Codex or Claude Code")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, err := exec.LookPath("tmux"); err != nil {
		return fmt.Errorf("tmux is required to open a workspace terminal: %w", err)
	}
	if _, err := exec.LookPath("ttyd"); err != nil {
		return fmt.Errorf("ttyd is required to open a workspace terminal (install it with brew install ttyd): %w", err)
	}
	agentPath, err := exec.LookPath(agent)
	if err != nil {
		return fmt.Errorf("%s is required to open this workspace terminal: %w", agent, err)
	}
	workspace, err := m.store.prepareWorkspace(id)
	if err != nil {
		return err
	}
	if agent == "claude" {
		if err := createClaudeWorkspaceInstructions(workspace); err != nil {
			return err
		}
	}
	record, exists, err := m.store.terminalRecord(id)
	if err != nil {
		return err
	}
	if exists && record.Agent != agent {
		return fmt.Errorf("task %d already uses %s; its agent cannot be changed while preserving its session", id, record.Agent)
	}
	if !exists {
		record, err = m.store.createTerminalRecord(id, agent)
		if err != nil {
			return err
		}
	}
	running, err := tmuxSessionExists(terminalSessionName(id))
	if err != nil {
		return err
	}
	if !running {
		if err := startTaskTmux(id, workspace, agentPath, record); err != nil {
			return err
		}
	}
	if err := m.store.markTerminalStarted(id); err != nil {
		return err
	}
	return m.ensureBridge(id)
}

func tmuxSessionExists(name string) (bool, error) {
	output, err := exec.Command("tmux", "has-session", "-t", "="+name).CombinedOutput()
	if err == nil {
		return true, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("check tmux session: %w: %s", err, strings.TrimSpace(string(output)))
}

func liveTerminalSessions() map[string]bool {
	output, err := exec.Command("tmux", "list-sessions", "-F", "#{session_name}").Output()
	if err != nil {
		return nil
	}
	live := make(map[string]bool)
	for _, name := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if name != "" {
			live[name] = true
		}
	}
	return live
}

func runTmux(args ...string) error {
	output, err := exec.Command("tmux", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("tmux %s: %w: %s", args[0], err, strings.TrimSpace(string(output)))
	}
	return nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func agentLaunchCommand(agentPath string, record terminalRecord) string {
	command := shellQuote(agentPath)
	if record.Agent == "codex" && record.Started {
		return command + " resume --last"
	}
	if record.Agent == "claude" {
		if record.Started {
			return command + " --resume " + shellQuote(record.ClaudeSessionID)
		}
		return command + " --session-id " + shellQuote(record.ClaudeSessionID)
	}
	return command
}

func startTaskTmux(id int64, workspace, agentPath string, record terminalRecord) error {
	name := terminalSessionName(id)
	if err := runTmux("new-session", "-d", "-s", name, "-n", "agent", "-c", workspace); err != nil {
		return err
	}
	started := false
	defer func() {
		if !started {
			_ = runTmux("kill-session", "-t", "="+name)
		}
	}()
	if err := runTmux("split-window", "-v", "-d", "-p", "30", "-t", name+":0.0", "-c", workspace); err != nil {
		return err
	}
	if err := runTmux("select-pane", "-t", name+":0.0"); err != nil {
		return err
	}
	if err := runTmux("send-keys", "-t", name+":0.0", "-l", agentLaunchCommand(agentPath, record)); err != nil {
		return err
	}
	if err := runTmux("send-keys", "-t", name+":0.0", "Enter"); err != nil {
		return err
	}
	started = true
	return nil
}

func (m *terminalManager) ensureBridge(id int64) error {
	path := m.socketPath(id)
	if conn, err := net.DialTimeout("unix", path, 100*time.Millisecond); err == nil {
		conn.Close()
		return nil
	}
	if err := ensureWorkspaceDirectory(filepath.Dir(path)); err != nil {
		return fmt.Errorf("create terminal socket directory: %w", err)
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("terminal socket path is occupied: %s", path)
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove stale terminal socket: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect terminal socket: %w", err)
	}
	logPath := filepath.Join(filepath.Dir(path), strconv.FormatInt(id, 10)+".log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("open terminal log: %w", err)
	}
	command := exec.Command("ttyd", "-i", path, "-W", "-O", "-b", terminalBasePath(id), "tmux", "attach-session", "-t", "="+terminalSessionName(id))
	command.Stdout = logFile
	command.Stderr = logFile
	if err := command.Start(); err != nil {
		logFile.Close()
		return fmt.Errorf("start ttyd: %w", err)
	}
	logFile.Close()
	if m.bridges == nil {
		m.bridges = make(map[int64]*exec.Cmd)
	}
	m.bridges[id] = command
	go func() {
		err := command.Wait()
		m.mu.Lock()
		if err != nil && !m.closing {
			log.Printf("trackerator: ttyd for task %d exited: %v (see %s)", id, err, logPath)
		}
		if m.bridges[id] == command {
			delete(m.bridges, id)
		}
		m.mu.Unlock()
	}()
	for range 40 {
		if conn, err := net.DialTimeout("unix", path, 50*time.Millisecond); err == nil {
			conn.Close()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = command.Process.Kill()
	return fmt.Errorf("ttyd did not start for task %d; see %s", id, logPath)
}

func (m *terminalManager) proxy(w http.ResponseWriter, r *http.Request, id int64) {
	if _, exists, err := m.store.terminalRecord(id); err != nil {
		http.Error(w, "could not load task terminal", http.StatusInternalServerError)
		return
	} else if !exists {
		http.NotFound(w, r)
		return
	}
	path := m.socketPath(id)
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: "terminal"})
	proxy.Transport = &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", path)
	}}
	proxy.ErrorHandler = func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "terminal is unavailable; reopen it from the task page", http.StatusBadGateway)
	}
	proxy.ServeHTTP(w, r)
}
