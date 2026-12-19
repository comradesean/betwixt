package game

import (
	"context"

	"github.com/sstreight/dso/internal/server/store"
)

// PersistedState is everything the game service needs from durable storage.
//
// It is declared here, on the consuming side, rather than in the store package,
// so the dependency points the right way: the store knows about the game, not
// the reverse. store.Store satisfies it, and a test can stand in a fake without
// opening SQLite.
//
// The split follows the data's lifetime. Anything a player would notice losing
// across a restart — blood messages, character slots, the leaderboard — is here.
// Ghosts, bloodstains and summon signs are not: they are high-volume and
// disposable, and the reference server keeps them memory-only by default too.
type PersistedState interface {
	// Blood messages.
	AddBloodMessage(ctx context.Context, m *store.BloodMessage) (uint32, error)
	RemoveBloodMessage(ctx context.Context, id uint32) error
	GetBloodMessage(ctx context.Context, id uint32) (*store.BloodMessage, bool, error)
	EvaluateBloodMessage(ctx context.Context, id uint32) (int64, bool, error)
	BloodMessagesInCells(ctx context.Context, areaID uint32, cells []uint32, limit int) ([]*store.BloodMessage, error)

	// Counters, used for death and break-in tallies.
	AddCounter(ctx context.Context, name string, delta int64) (int64, error)
	Counter(ctx context.Context, name string) (int64, error)

	// Characters.
	PlayerID(ctx context.Context, accountID string) (uint32, error)
	SaveCharacterData(ctx context.Context, playerID, characterID uint32, data []byte) error
	SaveCharacterStatus(ctx context.Context, playerID, characterID uint32, status []byte) error
	GetCharacter(ctx context.Context, playerID, characterID uint32) (*store.Character, bool, error)
	CharacterIDs(ctx context.Context, playerID uint32) ([]uint32, error)

	// Leaderboard.
	AddPowerStoneScore(ctx context.Context, playerID, characterID uint32, increment int64, data []byte) (int64, error)
	PowerStoneRankings(ctx context.Context, offset, count uint32) ([]*store.PowerStoneRanking, error)
	PowerStoneRankingFor(ctx context.Context, playerID, characterID uint32) (*store.PowerStoneRanking, bool, error)
	PowerStoneRankingCount(ctx context.Context) (uint32, error)
}

// compile-time proof that the real store satisfies the interface. If a signature
// here drifts from store.Store, this fails to compile rather than surfacing at
// the first call site.
var _ PersistedState = (*store.Store)(nil)
