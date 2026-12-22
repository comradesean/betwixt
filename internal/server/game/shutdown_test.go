package game

import (
	"log/slog"
	"testing"

	"github.com/sstreight/dso/internal/frpg/rudp"
)

// TestShutdownResetsEverySession: on shutdown each client is sent an RST
// before the socket closes, and no session is left. The session keys exist
// only in memory, so after a restart the server could not tell the client
// anything; without this it keeps sending into "unknown or expired auth token".
func TestShutdownResetsEverySession(t *testing.T) {
	svc, _, _, _ := signTestService(t)
	svc.sessions = map[string]*clientSession{}

	sent := map[string][][]byte{}
	for _, peer := range []string{"10.0.0.1:1", "10.0.0.2:2"} {
		peer := peer
		sess := rudp.NewServerSession(func(b []byte, _ bool) error {
			sent[peer] = append(sent[peer], append([]byte(nil), b...))
			return nil
		})
		svc.sessions[peer] = &clientSession{
			log:  slog.New(slog.DiscardHandler),
			sess: sess,
			conn: rudp.NewMessageConn(sess),
		}
	}

	svc.resetAllSessions()

	if len(svc.sessions) != 0 {
		t.Errorf("%d sessions left after shutdown", len(svc.sessions))
	}
	// The opcode is byte 5 of the 7-byte reliable-UDP header.
	for _, peer := range []string{"10.0.0.1:1", "10.0.0.2:2"} {
		got := sent[peer]
		if len(got) != 1 || len(got[0]) < 7 || got[0][5] != byte(rudp.OpRST) {
			t.Errorf("%s: sent %x, want one RST", peer, got)
		}
	}
}
