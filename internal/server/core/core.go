// Package core holds the server lifecycle: it loads the RSA key and builds the
// other artifacts more than one service needs, then runs the registered
// services until the context is cancelled or one fails fatally.
package core

import (
	"context"
	"crypto/rsa"
	"fmt"
	"log/slog"
	"sync"

	"github.com/sstreight/dso/internal/config"
	"github.com/sstreight/dso/internal/crypto/keys"
	"github.com/sstreight/dso/internal/identity"
	"github.com/sstreight/dso/internal/server/authtoken"
)

// Service is a long-running server component (login, auth, game).
type Service interface {
	Name() string
	// Serve runs until ctx is cancelled (returning nil) or a fatal error occurs.
	Serve(ctx context.Context) error
}

// Server holds the artifacts built at boot that more than one service needs,
// and orchestrates the service lifecycle. The composition root
// (cmd/dsoserver) reads Key, Tokens and Auth to wire each service's own
// dependencies; the services themselves never see a Server.
type Server struct {
	// Key encrypts the login and auth handshakes.
	Key *rsa.PrivateKey

	// Tokens maps a game-server auth token to its CWC key; written by the auth
	// service, read by the game service.
	Tokens *authtoken.Registry
	// Auth validates platform tickets.
	Auth identity.Validator

	// log is the process logger, injected at construction and used for the
	// lifecycle lines Run emits around shutdown.
	log *slog.Logger

	services []Service
}

// New constructs a server, loading or generating the RSA key pair and selecting
// the ticket validator from configuration.
func New(cfg config.Config, log *slog.Logger) (*Server, error) {
	key, err := keys.LoadOrGenerate(cfg.PrivateKeyPath(), cfg.PublicKeyPath(), 2048)
	if err != nil {
		return nil, fmt.Errorf("core: load key: %w", err)
	}
	validator, err := newValidator(cfg.AuthModeValue)
	if err != nil {
		return nil, err
	}
	return &Server{
		Key:    key,
		Tokens: authtoken.NewRegistry(),
		Auth:   validator,
		log:    log,
	}, nil
}

// newValidator selects a ticket validator. Only the no-op validator is wired up
// for now; psn/steam are future work.
func newValidator(mode config.AuthMode) (identity.Validator, error) {
	switch mode {
	case config.AuthNoop, "":
		return identity.Noop{}, nil
	default:
		return nil, fmt.Errorf("core: auth mode %q not implemented yet", mode)
	}
}

// AddService registers a service to be run by Run.
func (s *Server) AddService(svc Service) { s.services = append(s.services, svc) }

// Run starts all registered services and blocks until ctx is cancelled or any
// service returns a non-nil error. On the first fatal error it cancels the rest
// and returns that error.
func (s *Server) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup
	errCh := make(chan error, len(s.services))

	for _, svc := range s.services {
		wg.Add(1)
		go func(svc Service) {
			defer wg.Done()
			if err := svc.Serve(ctx); err != nil {
				errCh <- fmt.Errorf("%s: %w", svc.Name(), err)
				cancel()
			}
		}(svc)
	}

	<-ctx.Done()
	s.log.Info("server shutting down")
	cancel()
	wg.Wait()
	close(errCh)

	// Return the first fatal error, if any (context cancellation is not an error).
	var firstErr error
	for err := range errCh {
		if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		s.log.Error("server stopped with a fatal service error", "err", firstErr)
	} else {
		s.log.Info("server shutdown complete")
	}
	return firstErr
}
