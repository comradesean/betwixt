// Package login implements the Frpg2 login service (TCP). It answers a single
// message type, RequestQueryLoginServerInfo, directing the client to the auth
// server. The whole stream is RSA-encrypted with the server key pair.
package login

import (
	"context"
	"crypto/rsa"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/sstreight/dso/internal/config"
	"github.com/sstreight/dso/internal/crypto/frpgcipher"
	"github.com/sstreight/dso/internal/frpg/message"
	"github.com/sstreight/dso/internal/netdebug"
	"github.com/sstreight/dso/internal/proto/sharedpb"
	"github.com/sstreight/dso/internal/server/core"
)

// clientTimeout bounds how long a login connection may stay idle.
const clientTimeout = 120 * time.Second

// Service is the login TCP service.
type Service struct {
	cfg config.Config
	log *slog.Logger
	key *rsa.PrivateKey
}

// New creates a login service. key is the server RSA private key the login
// stream is encrypted with; the service reads its settings from cfg.
func New(cfg config.Config, log *slog.Logger, key *rsa.PrivateKey) *Service {
	return &Service{cfg: cfg, log: log, key: key}
}

// Name implements core.Service.
func (s *Service) Name() string { return "login" }

// Serve listens and accepts connections until ctx is cancelled.
func (s *Service) Serve(ctx context.Context) error {
	addr := fmt.Sprintf("%s:%d", s.cfg.BindAddress, s.cfg.LoginPort)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	s.log.Info("login service listening", "addr", addr)

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept: %w", err)
		}
		go s.handle(ctx, conn)
	}
}

func (s *Service) handle(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	log := s.log.With("service", "login", "peer", conn.RemoteAddr().String())
	log.Info("login connection opened")

	if s.cfg.DebugRaw {
		conn = netdebug.Wrap(conn, log)
	}

	stream := message.NewStream(conn)
	enc, dec := frpgcipher.NewRSAServer(s.key)
	stream.SetCiphers(enc, dec)

	for {
		if ctx.Err() != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(clientTimeout))

		msg, err := stream.Recv()
		if err != nil {
			// An ordinary hang-up is routine; a decrypt or framing failure is
			// not and must not be hidden behind debug logging.
			if core.IsBenignDisconnect(err) {
				log.Debug("connection closed", "err", err)
			} else {
				log.Warn("login stream failed", "err", err)
			}
			return
		}
		if msg.Type != message.RequestQueryLoginServerInfo {
			log.Warn("unexpected message type on login stream", "type", msg.Type.String())
			return
		}

		var req sharedpb.RequestQueryLoginServerInfo
		if err := proto.Unmarshal(msg.Payload, &req); err != nil {
			log.Warn("failed to parse RequestQueryLoginServerInfo", "err", err)
			return
		}

		serverIP := s.cfg.AdvertiseAddress
		if peer, ok := peerAddr(conn); ok {
			serverIP = s.cfg.AdvertisedAddressFor(peer)
		}

		// The PS3 client parses this message with all-varint fields and no
		// string; see encodeServerInfoPS3 for the evidence. PC keeps the
		// schema's string form.
		var body []byte
		if s.cfg.Platform == config.PlatformPS3 {
			body, err = encodeServerInfoPS3(serverIP, uint16(s.cfg.AuthPort))
		} else {
			resp := &sharedpb.RequestQueryLoginServerInfoResponse{
				ServerIp: proto.String(serverIP),
				Port:     proto.Int64(int64(s.cfg.AuthPort)),
			}
			body, err = proto.Marshal(resp)
		}
		if err != nil {
			log.Error("failed to build login response", "err", err)
			return
		}
		if err := stream.Send(message.Message{Type: message.Reply, Index: msg.Index, Payload: body}); err != nil {
			log.Warn("failed to send login response", "err", err)
			return
		}
		log.Info("directed client to auth server",
			"psn_id", req.GetPsnId(), "app_version", req.GetAppVersion(),
			"auth_ip", serverIP, "auth_port", s.cfg.AuthPort)
	}
}

// peerAddr extracts the remote IP as a netip.Addr.
func peerAddr(conn net.Conn) (netip.Addr, bool) {
	tcp, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return netip.Addr{}, false
	}
	a, ok := netip.AddrFromSlice(tcp.IP)
	if !ok {
		return netip.Addr{}, false
	}
	return a.Unmap(), true
}
