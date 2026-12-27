package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// ToolManager manages MCP server configurations for Claude Code.
// It reads/writes the Claude Code settings.json to enable tool integrations.
type ToolManager struct {
	mu           sync.Mutex
	claudeHome   string // path to .claude directory
	settingsPath string
}

// mcpServerConfig represents a single MCP server entry in Claude Code settings.
type mcpServerConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// builtinTools are pre-configured MCP servers that can be enabled by name.
var builtinTools = map[string]struct {
	Description string
	Config      mcpServerConfig
}{
	"github": {
		Description: "GitHub — issues, PRs, repos, code search",
		Config: mcpServerConfig{
			Command: "gh",
			Args:    []string{"mcp"},
		},
	},
	"filesystem": {
		Description: "Filesystem — read/write files, directory listing",
		Config: mcpServerConfig{
			Command: "npx",
			Args:    []string{"-y", "@anthropic-ai/mcp-filesystem"},
		},
	},
	"fetch": {
		Description: "Fetch — HTTP requests, web scraping",
		Config: mcpServerConfig{
			Command: "npx",
			Args:    []string{"-y", "@anthropic-ai/mcp-fetch"},
		},
	},
}

func NewToolManager(claudeHome string) *ToolManager {
	return &ToolManager{
		claudeHome:   claudeHome,
		settingsPath: filepath.Join(claudeHome, "settings.json"),
	}
}

// Keep all unrelated settings and server definitions intact.
func (tm *ToolManager) readSettings() (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	root := make(map[string]json.RawMessage)
	servers := make(map[string]json.RawMessage)
	data, err := os.ReadFile(tm.settingsPath)
	if os.IsNotExist(err) {
		return root, servers, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(data, &root); err != nil || root == nil {
		return nil, nil, fmt.Errorf("invalid settings object")
	}
	if raw, ok := root["mcpServers"]; ok {
		if err := json.Unmarshal(raw, &servers); err != nil || servers == nil {
			return nil, nil, fmt.Errorf("invalid mcpServers object")
		}
	}
	for _, raw := range servers {
		if len(raw) == 0 || raw[0] != '{' {
			return nil, nil, fmt.Errorf("invalid server definition")
		}
	}
	return root, servers, nil
}

var errNotEnabled = errors.New("tool is not enabled")

func (tm *ToolManager) updateServer(name string, config *mcpServerConfig) error {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	root, servers, err := tm.readSettings()
	if err != nil {
		return err
	}
	if config == nil {
		if _, ok := servers[name]; !ok {
			return fmt.Errorf("%s: %w", name, errNotEnabled)
		}
		delete(servers, name)
	} else {
		servers[name], err = json.Marshal(config)
		if err != nil {
			return err
		}
	}
	root["mcpServers"], err = json.Marshal(servers)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return replacePrivateFile(tm.settingsPath, data)
}

func replacePrivateFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

func checkCommand(command string) error {
	if strings.ContainsRune(command, filepath.Separator) && !filepath.IsAbs(command) {
		return fmt.Errorf("use a command name or an absolute path for global tools")
	}
	if _, err := exec.LookPath(command); err != nil {
		return fmt.Errorf("command %q is unavailable in this runtime", command)
	}
	return nil
}

// EnableTool enables a built-in tool by name.
func (tm *ToolManager) EnableTool(name string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	builtin, ok := builtinTools[name]
	if !ok {
		return fmt.Errorf("unknown tool '%s'. Available: %s", name, tm.AvailableToolNames())
	}

	if err := checkCommand(builtin.Config.Command); err != nil {
		return err
	}
	return tm.updateServer(name, &builtin.Config)
}

func (tm *ToolManager) DisableTool(name string) error {
	return tm.updateServer(strings.ToLower(strings.TrimSpace(name)), nil)
}

// ListEnabled returns currently enabled MCP servers.
func (tm *ToolManager) ListEnabled() map[string]mcpServerConfig {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	_, servers, err := tm.readSettings()
	if err != nil {
		return nil
	}
	enabled := make(map[string]mcpServerConfig)
	for name, raw := range servers {
		var config mcpServerConfig
		if json.Unmarshal(raw, &config) != nil {
			// Other clients can register servers with different field types.
			config = mcpServerConfig{}
		}
		enabled[name] = config
	}
	return enabled
}

// AvailableToolNames returns a comma-separated list of built-in tool names.
func (tm *ToolManager) AvailableToolNames() string {
	names := make([]string, 0, len(builtinTools))
	for name, tool := range builtinTools {
		if checkCommand(tool.Config.Command) == nil {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

func toolStatus(command string, registered bool) string {
	if registered && command == "" {
		return "registered:"
	}
	if checkCommand(command) != nil {
		if registered {
			return "enabled, command unavailable:"
		}
		return "unavailable:"
	}
	if registered {
		return "✅"
	}
	return "  "
}

// FormatToolList returns a formatted string of available and enabled tools.
func (tm *ToolManager) FormatToolList() string {
	enabled := tm.ListEnabled()
	if enabled == nil {
		return "Cannot read tool settings."
	}
	var sb strings.Builder

	sb.WriteString("Available tools:\n")
	for name, tool := range builtinTools {
		config, registered := enabled[name]
		if !registered {
			config = tool.Config
		}
		status := toolStatus(config.Command, registered)
		fmt.Fprintf(&sb, "%s %s — %s\n", status, name, tool.Description)
	}

	// Show any custom MCP servers.
	for name, config := range enabled {
		if _, isBuiltin := builtinTools[name]; !isBuiltin {
			fmt.Fprintf(&sb, "%s %s (custom)\n", toolStatus(config.Command, true), name)
		}
	}

	sb.WriteString("\nUse /tool enable <name> or /tool disable <name>")
	return sb.String()
}

// AddCustomTool adds a custom MCP server configuration.
func (tm *ToolManager) AddCustomTool(name, command string, args []string) error {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return fmt.Errorf("tool name is required")
	}

	return tm.updateServer(name, &mcpServerConfig{Command: command, Args: args})
}
