package modules

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

type Manager struct {
	modulesDir    string
	pushProcesses map[string]*exec.Cmd
	mu            sync.Mutex
}

func NewManager(modulesDir string) *Manager {
	return &Manager{
		modulesDir:    modulesDir,
		pushProcesses: make(map[string]*exec.Cmd),
	}
}

// ListModules returns the names of all executable files in the modules directory.
func (m *Manager) ListModules() ([]string, error) {
	entries, err := os.ReadDir(m.modulesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() || e.Name() == ".gitkeep" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.Mode()&0111 != 0 {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// ExecPull runs a module command string and returns its stdout output.
// The command string is split into program + args. The program is resolved
// relative to modulesDir if not an absolute path.
func (m *Manager) ExecPull(ctx context.Context, command string) (string, error) {
	parts := strings.Fields(command)
	if len(parts) == 0 {
		return "", fmt.Errorf("empty command")
	}

	program := parts[0]
	if !filepath.IsAbs(program) {
		program = filepath.Join(m.modulesDir, program)
	}

	var args []string
	if len(parts) > 1 {
		args = parts[1:]
	}

	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = m.modulesDir

	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if stderr.Len() > 0 {
			log.Printf("[module] %s stderr: %s", parts[0], stderr.String())
		}
		return "", fmt.Errorf("module %s failed: %w", parts[0], err)
	}

	if stderr.Len() > 0 {
		log.Printf("[module] %s stderr: %s", parts[0], stderr.String())
	}

	return stdout.String(), nil
}

// StartPush starts a long-running push module as a child process.
func (m *Manager) StartPush(name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, running := m.pushProcesses[name]; running {
		return fmt.Errorf("push module %s already running", name)
	}

	program := name
	if !filepath.IsAbs(program) {
		program = filepath.Join(m.modulesDir, program)
	}

	cmd := exec.Command(program)
	cmd.Dir = m.modulesDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting push module %s: %w", name, err)
	}

	m.pushProcesses[name] = cmd
	log.Printf("[modules] started push module: %s (pid %d)", name, cmd.Process.Pid)

	// Monitor in background
	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		delete(m.pushProcesses, name)
		m.mu.Unlock()
		if err != nil {
			log.Printf("[modules] push module %s exited: %v", name, err)
		} else {
			log.Printf("[modules] push module %s exited cleanly", name)
		}
	}()

	return nil
}

// StopAll kills all running push module processes.
func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()

	for name, cmd := range m.pushProcesses {
		if cmd.Process != nil {
			log.Printf("[modules] stopping push module: %s", name)
			cmd.Process.Kill()
		}
	}
	m.pushProcesses = make(map[string]*exec.Cmd)
}
