package game

import "github.com/sstreight/dso/internal/server/authtoken"

// TokenRegistry is the slice of the auth-token registry the game service uses:
// resolving a token to the CWC key that protects the session it was issued for.
//
// The registry also hands tokens out and reaps them, but neither half belongs
// here — issuing is the auth service's job and reaping is its own. Declaring
// only the lookup keeps the game service from depending on a type it does not
// control, and lets a test resolve tokens without a live registry.
type TokenRegistry interface {
	// Lookup returns the CWC key for tok. It also refreshes the token's expiry,
	// which is deliberate: a session that is still being played should keep its
	// token alive rather than expire mid-game.
	Lookup(tok authtoken.Token) ([]byte, bool)
}

// compile-time proof that the real registry satisfies the interface.
var _ TokenRegistry = (*authtoken.Registry)(nil)
