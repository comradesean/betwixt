package game

import "fmt"

// Opcode is a game-service message opcode: the number the client carries in
// the message-layer header of every request, and the key of the routing
// registry (newRoutes in boot.go).
//
// The wire format is uint32 — rudp.Message.Type — and this package is full of
// other uint32s (player ids, area ids, sequence numbers), so bare uint32
// could not tell an opcode from anything else. Typing the constants, the
// registry keys and the dispatch signatures turns a misrouted opcode into a
// compile error instead of a message that silently goes nowhere. The uint32
// world ends at the one cast in drain (game.go), where a decoded rudp message
// becomes an Opcode; everything past that line is typed.
//
// Push opcodes are a different namespace and stay untyped: the server-to-
// client PushMessageId values (managementtext.go, regulationpush.go) and the
// push-id bases (breakin.go, visitor.go, quickmatch.go) ride inside protobuf
// payloads and are never registry keys, and the bases feed int arithmetic
// that a typed opcode would break.
type Opcode uint32

// String formats an opcode the way the logs have always shown it: the
// %#04x hex drain used to spell out by hand at every log site. The conversion
// to uint32 is load-bearing — %x on an Opcode would call this method and
// recurse.
func (o Opcode) String() string {
	return fmt.Sprintf("%#04x", uint32(o))
}
