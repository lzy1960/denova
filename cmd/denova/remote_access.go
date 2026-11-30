package main

import (
	"errors"
	"log/slog"
	"strings"

	"denova/config"
)

// configureRemoteLogin runs with the data directory lock, before opening the
// listener. Reuse the saved bcrypt hash so restarts preserve browser sessions.
func configureRemoteLogin(cfg *config.Config, username, password string) error {
	username = strings.TrimSpace(username)
	if username == "" {
		return config.ErrRemoteAccessUsernameRequired
	}
	if password == "" {
		return config.ErrRemoteAccessPasswordRequired
	}
	if strings.TrimSpace(password) != password {
		return errors.New("remote access password must not start or end with whitespace")
	}
	hash := cfg.RemoteAccessPasswordHash
	if !config.CheckRemoteAccessPassword(hash, password) {
		var err error
		hash, err = config.HashRemoteAccessPassword(password)
		if err != nil {
			return err
		}
	} else if cfg.AllowLANAccess && cfg.RemoteAccessUsername == username {
		return nil
	}
	enabled := true
	_, err := config.MutateSettingsFile(config.UserConfigPath(cfg.DataDir()), "", func(s config.Settings) (config.Settings, error) {
		s.AllowLANAccess = &enabled
		s.RemoteAccessUsername = username
		s.RemoteAccessPasswordHash = hash
		return s, nil
	})
	if err != nil {
		return err
	}
	cfg.AllowLANAccess = true
	cfg.RemoteAccessUsername = username
	cfg.RemoteAccessPasswordHash = hash
	slog.Info("remote_login_configured")
	return nil
}
