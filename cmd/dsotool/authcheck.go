package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/sstreight/dso/internal/client"
	"github.com/sstreight/dso/internal/crypto/keys"
)

// cmdAuthCheck drives the login and auth handshake against a running server
// using the client emulator and prints the game address, auth token, and game
// key. It is the automated DoD checkpoint every phase re-runs (see
// tasks/dsotool-authcheck-checkpoint.md).
func cmdAuthCheck(args []string) error {
	fs := flag.NewFlagSet("authcheck", flag.ExitOnError)
	loginAddr := fs.String("login-addr", "127.0.0.1:50011", "login server host:port")
	pubKeyPath := fs.String("public-key", "data/keys/server.public.pem", "server public key PEM")
	psnID := fs.String("psn-id", "0110000100000000", "identity string sent to the server")
	appVersion := fs.Uint64("app-version", 100, "app version reported to the server")
	ticket := fs.String("ticket", "dev-ticket", "platform ticket bytes")
	if err := fs.Parse(args); err != nil {
		return err
	}

	pem, err := os.ReadFile(*pubKeyPath)
	if err != nil {
		return fmt.Errorf("reading public key: %w", err)
	}
	pub, err := keys.ParsePublicPEM(pem)
	if err != nil {
		return fmt.Errorf("parsing public key: %w", err)
	}

	emu := client.New(client.Config{
		LoginAddr:  *loginAddr,
		PublicKey:  pub,
		PSNID:      *psnID,
		AppVersion: *appVersion,
		Ticket:     []byte(*ticket),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	res, err := emu.RunLoginAuth(ctx)
	if err != nil {
		return fmt.Errorf("handshake: %w", err)
	}
	fmt.Printf("OK login+auth complete\n")
	fmt.Printf("  game server: %s:%d\n", res.GameServerIP, res.GamePort)
	fmt.Printf("  auth token:  %x\n", res.AuthToken)
	fmt.Printf("  game key:    %x\n", res.GameKey)
	return nil
}
