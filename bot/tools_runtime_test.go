package main

import (
	"encoding/json"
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
	if err := os.WriteFile(tools.settingsPath, []byte(`{"mcpServers":{"fetch":{"command":"npx"},"memory":{"command":"npx"},"filesystem":{"command":"/bin/sh"}}}`), 0600); err != nil {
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
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := replacePrivateFile(sub, nil); err == nil {
		t.Fatal("unexpected directory replacement")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatal("unexpected temporary files")
	}
}

func TestSettingsPreserveOtherKeys(t *testing.T) {
	tm := NewToolManager(t.TempDir())
	seed := `{"permissions":{"mode":"custom"},"mcpServers":{"existing":{"type":"http","url":"https://example.org"}}}`
	if err := os.WriteFile(tm.settingsPath, []byte(seed), 0600); err != nil {
		t.Fatal(err)
	}
	if err := tm.AddCustomTool("local", "/bin/sh", nil); err != nil {
		t.Fatal(err)
	}
	if err := tm.DisableTool("local"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(tm.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil || !strings.Contains(string(root["permissions"]), "custom") || !strings.Contains(string(root["mcpServers"]), "https://example.org") || strings.Contains(string(root["mcpServers"]), "local") {
		t.Fatal("unrelated settings changed")
	}
	for _, invalid := range []string{"null", "{", `{"mcpServers":null}`, `{"mcpServers":[]}`} {
		if err := os.WriteFile(tm.settingsPath, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if tm.AddCustomTool("local", "/bin/sh", nil) == nil {
			t.Fatal("accepted invalid settings")
		}
		if got, err := os.ReadFile(tm.settingsPath); err != nil || string(got) != invalid {
			t.Fatal("overwrote invalid settings")
		}
	}
}

func TestRemovePreservesManifestOnSettingsFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	tm := NewToolManager(dir)
	store := NewPluginStore(filepath.Join(dir, "plugins"), tm)
	if err := store.InstallCustom("entry", "/bin/sh", nil, ""); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"{", `{"mcpServers":{"foo":null}}`, `{"mcpServers":{"foo":42}}`} {
		if err := os.WriteFile(tm.settingsPath, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if tm.FormatToolList() != "Cannot read tool settings." {
			t.Fatal("invalid entry not reported")
		}
		if store.Remove("entry") == nil || len(store.List()) != 1 {
			t.Fatal("lost manifest on settings failure")
		}
	}
	if err := os.WriteFile(tm.settingsPath, []byte(`{"mcpServers":{"existing":{"type":"http","url":"https://example.org"},"foreign":{"command":123}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.Remove("entry"); err != nil {
		t.Fatal(err)
	}
	got := tm.FormatToolList()
	if !strings.Contains(got, "registered: existing (custom)") || !strings.Contains(got, "registered: foreign (custom)") || !strings.Contains(got, "unavailable: fetch") {
		t.Fatal(got)
	}
}
