package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"denova/config"
	agentchat "denova/internal/agents/chat"
	agentconversation "denova/internal/agents/conversation"
	"denova/internal/agents/session"
	appconversation "denova/internal/app/conversation"
	appsettings "denova/internal/app/settings"
	"denova/internal/book"
	"denova/internal/interactive"
	projectdomain "denova/internal/project"
	workspacechange "denova/internal/workspace/change"
)

type ProjectType = projectdomain.Type
type ProjectLayout = projectdomain.Layout

const ProjectTypeBook = projectdomain.TypeBook

type runtimeState struct {
	projectID        string
	projectStoreRoot string
	workspace        string
	bookState        *book.State
	bookService      *book.Service
	interactive      *interactive.Store
	sessionStore     *session.Store
	session          *session.Session
	versionService   *book.VersionService
}

func (a *App) restoreStartupWorkspace(ctx context.Context) error {
	workspace := a.cfg.Workspace
	if workspace == "" && a.cfg.ResumeLastWorkspace {
		workspace = a.projectRegistry.CurrentBookPath()
	}
	if workspace == "" {
		slog.InfoContext(ctx, "[app] No workspace or previously opened book at startup; waiting for frontend selection")
		return nil
	}
	record, err := a.projectRegistry.EnsureBook(workspace)
	if errors.Is(err, projectdomain.ErrArchived) {
		// A configured startup path may outlive the user's decision to archive it.
		a.cfg.Workspace = ""
		slog.WarnContext(ctx, "skipping archived startup workspace", "workspace", workspace, "reason", err)
		return nil
	}
	if err != nil {
		return err
	}
	layout, err := a.projectRegistry.EnsureStore(record)
	if err != nil {
		return err
	}
	runtime, err := buildRuntimeExclusively(ctx, a.cfg, layout)
	if err != nil {
		return err
	}
	a.cfg.Workspace = runtime.workspace
	_, _ = a.projectRegistry.TouchBook(runtime.workspace)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.replaceWorkspaceScopeLocked(runtime.workspace); err != nil {
		return err
	}
	a.applyRuntime(runtime)
	return nil
}

// buildRuntimeExclusively initializes a runtime while holding the same
// per-workspace mutation boundary used by editors and agents. This matters for
// inactive automation targets too: selecting that workspace cannot rebuild
// session/story projections concurrently with a background write.
func buildRuntimeExclusively(ctx context.Context, cfg *config.Config, layout ProjectLayout) (*runtimeState, error) {
	workspace := layout.ContentRoot
	changes, err := workspacechange.ForWorkspaceAt(workspace, layout.StoreRoot)
	if err != nil {
		return nil, err
	}
	var runtime *runtimeState
	err = changes.WithExclusiveWorkspace(ctx, func() error {
		var buildErr error
		runtime, buildErr = buildRuntime(ctx, cfg, layout)
		return buildErr
	})
	return runtime, err
}

func buildRuntime(ctx context.Context, cfg *config.Config, layout ProjectLayout) (*runtimeState, error) {
	workspace := layout.ContentRoot
	absWorkspace, err := filepath.Abs(workspace)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace path: %w", err)
	}
	canonicalWorkspace, err := filepath.EvalSymlinks(absWorkspace)
	if err != nil {
		return nil, fmt.Errorf("resolve canonical workspace path: %w", err)
	}
	info, err := os.Stat(canonicalWorkspace)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("workspace directory does not exist: %s", canonicalWorkspace)
	}
	absWorkspace = filepath.Clean(canonicalWorkspace)

	state := book.NewState(absWorkspace)
	if err := state.InitWorkspace(); err != nil {
		return nil, fmt.Errorf("initialize workspace: %w", err)
	}
	store, err := session.NewStore(layout.SessionsDir())
	if err != nil {
		return nil, fmt.Errorf("create session store: %w", err)
	}
	keepStore := false
	defer func() {
		if !keepStore {
			_ = store.Close()
		}
	}()
	runtimeCfg := *cfg
	runtimeCfg.Workspace = absWorkspace
	runtimeCfg.ProjectID = layout.ProjectID
	runtimeCfg.ProjectStoreDir = layout.StoreRoot
	if layered, loadErr := config.LoadLayeredWithStartupConfigAt(runtimeCfg.DataDir(), absWorkspace, layout.ConfigPath()); loadErr == nil {
		appsettings.ApplyLayered(&runtimeCfg, layered)
	} else {
		return nil, fmt.Errorf("load project settings: %w", loadErr)
	}
	sess, err := activeUserSessionOrCreate(store, &runtimeCfg)
	if err != nil {
		return nil, fmt.Errorf("create conversation session: %w", err)
	}
	interactiveStore := interactive.NewStoreWithNovaDir(absWorkspace, runtimeCfg.DataDir())
	runtime := &runtimeState{
		projectID:        layout.ProjectID,
		projectStoreRoot: layout.StoreRoot,
		workspace:        absWorkspace,
		bookState:        state,
		bookService:      book.NewService(absWorkspace),
		interactive:      interactiveStore,
		sessionStore:     store,
		session:          sess,
		versionService:   book.NewVersionService(absWorkspace, layout.VersionRepositoryDir()),
	}
	keepStore = true
	return runtime, nil
}

func projectSessionConversation(runtime ideChatRuntime, request agentchat.ChatRequest) *agentconversation.SessionConversation {
	return appconversation.ProjectConversation(sharedConversationRuntime(runtime), request)
}

func (a *App) resolveProject(id string, requireAvailable bool) (projectdomain.Record, projectdomain.Layout, error) {
	if a == nil || a.projectRegistry == nil {
		return projectdomain.Record{}, projectdomain.Layout{}, fmt.Errorf("project registry is unavailable")
	}
	return a.projectRegistry.Resolve(id, requireAvailable)
}

func (a *App) resolveProjectByWorkspace(workspace string) (projectdomain.Record, projectdomain.Layout, error) {
	if a == nil || a.projectRegistry == nil {
		return projectdomain.Record{}, projectdomain.Layout{}, fmt.Errorf("project registry is unavailable")
	}
	return a.projectRegistry.ResolveByPath(workspace, true)
}

func (a *App) projectLayoutForWorkspace(workspace string) (projectdomain.Layout, error) {
	_, layout, err := a.resolveProjectByWorkspace(workspace)
	return layout, err
}
