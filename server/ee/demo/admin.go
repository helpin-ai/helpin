//go:build ee

package demo

import (
	"context"
	"errors"

	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
)

// ErrDemoNotFound reports a demo ID that doesn't exist.
var ErrDemoNotFound = errors.New("demo not found")

// AdminView is a demo as the admin console shows it: the build plus the home
// workspace that asked for it.
type AdminView struct {
	*View
	HomeWorkspaceID string `json:"home_workspace_id"`
}

// AdminList returns demos from every home workspace, newest first.
func (s *Service) AdminList(ctx context.Context, status string, after *eerepository.AdminCursor, limit int) ([]AdminView, error) {
	demos, err := s.deps.Store.ListAll(ctx, status, after, limit)
	if err != nil {
		return nil, err
	}
	views := make([]AdminView, 0, len(demos))
	for i := range demos {
		views = append(views, AdminView{View: demoView(&demos[i]), HomeWorkspaceID: demos[i].HomeWorkspaceID})
	}
	return views, nil
}

// AdminGet returns one demo by ID from any home workspace.
func (s *Service) AdminGet(ctx context.Context, demoID string) (*AdminView, error) {
	demo, err := s.deps.Store.GetAnyByID(ctx, demoID)
	if err != nil {
		return nil, err
	}
	if demo == nil {
		return nil, ErrDemoNotFound
	}
	return &AdminView{View: demoView(demo), HomeWorkspaceID: demo.HomeWorkspaceID}, nil
}

// AdminRefresh queues a finished demo to run again, exactly as refresh_demo
// does for its home workspace.
func (s *Service) AdminRefresh(ctx context.Context, demoID string) (*AdminView, error) {
	demo, err := s.deps.Store.GetAnyByID(ctx, demoID)
	if err != nil {
		return nil, err
	}
	if demo == nil {
		return nil, ErrDemoNotFound
	}
	view, err := s.Refresh(ctx, demo.HomeWorkspaceID, demo.ID, CreateInput{})
	if err != nil {
		return nil, err
	}
	return &AdminView{View: view, HomeWorkspaceID: demo.HomeWorkspaceID}, nil
}
