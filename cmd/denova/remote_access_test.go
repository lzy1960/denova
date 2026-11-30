package main

import (
	"os"
	"strings"
	"testing"

	"denova/config"
)

func TestConfigureRemoteLoginAcrossRestarts(t *testing.T) {
	t.Setenv("DENOVA_DIR", t.TempDir())
	cfg := config.Load()
	if err := configureRemoteLogin(cfg, "reader", ""); err == nil {
		t.Fatal("expected a missing password to fail")
	}
	if err := configureRemoteLogin(cfg, "reader", "first-password"); err != nil {
		t.Fatal(err)
	}
	restored := config.Load()
	if !restored.AllowLANAccess || restored.RemoteAccessUsername != "reader" || !config.CheckRemoteAccessPassword(restored.RemoteAccessPasswordHash, "first-password") {
		t.Fatal("remote login was not restored")
	}
	if err := configureRemoteLogin(restored, "reader", "first-password"); err != nil || restored.RemoteAccessPasswordHash != cfg.RemoteAccessPasswordHash {
		t.Fatalf("unchanged credentials must preserve sessions: %v", err)
	}
	if err := configureRemoteLogin(restored, "reader", "second-password"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(config.UserConfigPath(cfg.DataDir()))
	if err != nil || strings.Contains(string(data), "second-password") || !config.CheckRemoteAccessPassword(config.Load().RemoteAccessPasswordHash, "second-password") {
		t.Fatalf("password rotation must persist only the new hash: %v", err)
	}
}
