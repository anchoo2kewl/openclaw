package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolRuntime(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	tools := NewToolManager(dir)
	store := NewPluginStore(filepath.Join(dir, "plugins"), tools)
	for _, err := range []error{tools.EnableTool("fetch"), store.Install("memory"), store.InstallCustom("custom", "npx", nil, "")} {
		if err == nil || !strings.Contains(err.Error(), "unavailable") {
			t.Fatalf("expected unavailable command, got %v", err)
		}
	}
	if len(store.List()) != 0 || len(tools.ListEnabled()) != 0 || tools.AvailableToolNames() != "" || !strings.Contains(FormatCatalog(), "requires npx") || !strings.Contains(tools.FormatToolList(), "unavailable") {
		t.Fatal("missing commands must not register or appear available")
	}
	if err := os.WriteFile(filepath.Join(dir, "localtool"), []byte("#!/bin/sh\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if store.InstallCustom("../outside", "localtool", nil, "") == nil {
		t.Fatal("accepted path outside plugin directory")
	}
	if err := store.InstallCustom("custom", "localtool", nil, ""); err != nil {
		t.Fatal(err)
	}
	if tools.ListEnabled()["custom"].Command != "localtool" || len(store.List()) != 1 {
		t.Fatal("missing local tool")
	}
	if store.Remove("../outside") == nil {
		t.Fatal("accepted removal outside plugin directory")
	}
	tools.settingsPath = dir
	if store.InstallCustom("another", "localtool", nil, "") == nil || len(store.List()) != 1 {
		t.Fatal("failed registration left a manifest")
	}
	if store.InstallCustom("custom", "localtool", nil, "new") == nil || store.List()[0].Description != "" {
		t.Fatal("failed update lost existing manifest")
	}
}

func TestRegisteredCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	tools := NewToolManager(dir)
	if err := tools.saveSettings(claudeSettings{MCPServers: map[string]mcpServerConfig{
		"fetch": {Command: "npx"}, "memory": {Command: "npx"}, "filesystem": {Command: "/bin/sh"},
	}}); err != nil {
		t.Fatal(err)
	}
	got := tools.FormatToolList()
	for _, status := range []string{"enabled, command unavailable: fetch", "enabled, command unavailable: memory (custom)", "✅ filesystem"} {
		if !strings.Contains(got, status) {
			t.Fatalf("missing %q in %s", status, got)
		}
	}
	store := NewPluginStore(filepath.Join(dir, "plugins"), tools)
	if err := store.InstallCustom("relative", "./server", nil, ""); err == nil || !strings.Contains(err.Error(), "absolute path") {
		t.Fatal(err)
	}
	if err := store.InstallCustom("absolute", "/bin/sh", nil, ""); err != nil {
		t.Fatal(err)
	}
}

func TestReplacePrivateFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	original, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	if err := replacePrivateFile(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 3)
	if _, err := original.Read(buf); err != nil || string(buf) != "old" {
		t.Fatal("old file was truncated")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "new" {
		t.Fatal("replacement missing")
	}
	if err := replacePrivateFile(dir, nil); err == nil {
		t.Fatal("unexpected directory replacement")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal("unexpected temporary files")
	}
}
