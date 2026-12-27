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
