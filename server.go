// Package wukongim exposes a reusable, pinned WuKongIM runtime as an embeddable Go module.
package wkim

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/godeps/wkim/internal/app"
	"github.com/godeps/wkim/internal/config"
	"github.com/godeps/wkim/pkg/dataformat"
)

// Server is the lifecycle of an embedded IM node.
type Server struct{ runtime *app.App }

// GatewayPolicy supplies the embedding application's message and authentication rules.
type GatewayPolicy = app.AssistantGateway

// Start loads the private configuration and preserves the original embedding API.
func Start(ctx context.Context, path string) (*Server, error) {
	return StartWithGateway(ctx, path, GatewayPolicy{})
}

// StartWithGateway applies the embedding application's rules to message traffic.
func StartWithGateway(ctx context.Context, path string, policy GatewayPolicy) (*Server, error) {
	cfg, err := config.Load(config.Options{Args: []string{"-config", path}, Environ: []string{"LANG=C"}})
	if err != nil {
		return nil, err
	}
	build := dataformat.Build{Program: "wukongim", Version: "v3.1.0", Commit: "4b68a2092ee347ab24a0df7ba5557e2e7d78dd7f", BuildSource: "source"}
	node, err := app.NewWithContext(ctx, cfg, app.WithBuildIdentity(build), app.WithAssistantGateway(policy))
	if err != nil {
		return nil, err
	}
	if err = node.Start(ctx); err != nil {
		stopped, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return nil, errors.Join(err, node.Stop(stopped))
	}
	return &Server{runtime: node}, nil
}

// ListenerAddr returns the bound network address of a running gateway listener.
func (s *Server) ListenerAddr(name string) string { return s.runtime.GatewayListenerAddr(name) }

func (s *Server) PrivateAPIHandler() http.Handler { return s.runtime.PrivateAPIHandler() }

// Stop drains the node and releases all storage handles before returning.
func (s *Server) Stop(ctx context.Context) error { return s.runtime.Stop(ctx) }
