package game

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/sstreight/dso/internal/proto/ds2pb"
)

// An invasion of an offline host is rejected at once, and the rejection alias
// comes from the invader's recorded orb. That record must be this attempt's:
// with a stale one, a blue orb attempt after a red one is answered on 0x03BA
// instead of its own mode's alias, which its client does not act on.
func TestOfflineBreakInRejectionUsesThisAttemptsOrb(t *testing.T) {
	svc, log, _, invader := signTestService(t)
	invader.rememberBreakInType(ds2pb.BreakInType_BreakInType_RedEyeOrb)

	raw, err := proto.Marshal(&ds2pb.RequestBreakInTarget{
		OnlineAreaId: proto.Uint32(1),
		CellId:       proto.Uint32(1),
		PlayerId:     proto.Uint32(999999), // no session holds this id
		Type:         ds2pb.BreakInType_BreakInType_BlueEyeOrb.Enum(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.handleBreakInTarget(log, invader, raw); err != nil {
		t.Fatal(err)
	}

	if invader.breakInType != ds2pb.BreakInType_BreakInType_BlueEyeOrb {
		t.Fatalf("recorded orb = %v, want BlueEyeOrb: the offline rejection "+
			"was built from the previous attempt's mode", invader.breakInType)
	}
}
