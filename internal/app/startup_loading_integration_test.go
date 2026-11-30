package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"denova/config"
	"denova/internal/project"
)

func TestStartupSkipsArchivedWorkspaceAndAllowsBookSelection(t *testing.T) {
	root, workspace := t.TempDir(), t.TempDir()
	registry := project.NewRegistry(root)
	book, err := registry.TouchBook(workspace)
	if err != nil {
		t.Fatal(err)
	}
	archived, err := registry.Archive(book.ID)
	if err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{DenovaDir: root, Workspace: workspace, OpenAIModel: "test-model"}
	application, err := New(context.Background(), cfg)
	if err != nil {
		t.Fatalf("archived startup workspace prevented startup: %v", err)
	}
	t.Cleanup(application.Close)
	if application.HasWorkspace() || cfg.Workspace != "" {
		t.Fatalf("archived workspace remained active: %q", cfg.Workspace)
	}
	record, err := registry.Get(book.ID)
	if err != nil || record.ArchivedAt == nil || !record.ArchivedAt.Equal(*archived.ArchivedAt) || record.StoreDirName != book.StoreDirName {
		t.Fatalf("startup changed the archived project: %#v, %v", record, err)
	}
	if _, err := application.SwitchWorkspace(context.Background(), t.TempDir()); err != nil || !application.HasWorkspace() {
		t.Fatalf("select another book after startup: %v", err)
	}
}

func TestStartupDoesNotPrepareUnusedProjectContentOrStore(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "projects", "Unused")
	if err := os.MkdirAll(filepath.Join(workspace, "history"), 0o700); err != nil {
		t.Fatal(err)
	}
	// This unrelated file would fail a recursive portability check.
	if err := os.WriteFile(filepath.Join(workspace, "history", "CON.txt"), []byte("retained"), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := project.NewRegistry(root)
	record, err := registry.Add(workspace, project.TypeBook, "Unused")
	if err != nil {
		t.Fatal(err)
	}
	layout, err := registry.Layout(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(layout.StoreRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	receipt := filepath.Join(layout.StoreRoot, "migration.json")
	if err := os.WriteFile(receipt, []byte("unreadable migration receipt"), 0o600); err != nil {
		t.Fatal(err)
	}
	application, err := New(context.Background(), &config.Config{DenovaDir: root, OpenAIModel: "test-model"})
	if err != nil {
		t.Fatalf("unused Project blocked startup: %v", err)
	}
	application.Close()
	if raw, err := os.ReadFile(receipt); err != nil || string(raw) != "unreadable migration receipt" {
		t.Fatalf("startup modified unused Project Store: %q %v", raw, err)
	}
	if _, _, err := registry.Resolve(record.ID, true); err == nil {
		t.Fatal("using the Project did not validate its migration receipt")
	}
}
