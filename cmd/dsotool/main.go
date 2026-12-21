// Command dsotool provides development and operations helpers for the Lands
// Betwixt Reborn server: key generation, RPCS3 patch emission, the
// login/auth checkpoint driver, and capture analysis (corpus, decodecap,
// verifykey).
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/sstreight/dso/internal/crypto/keys"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = cmdKeygen(os.Args[2:])
	case "ps3-patch":
		err = cmdPS3Patch(os.Args[2:])
	case "authcheck":
		err = cmdAuthCheck(os.Args[2:])
	case "corpus":
		err = cmdCorpus(os.Args[2:])
	case "corpuscheck":
		err = cmdCorpusCheck(os.Args[2:])
	case "fieldstats":
		err = cmdFieldStats(os.Args[2:])
	case "responsesync":
		err = cmdResponseSync(os.Args[2:])
	case "decodecap":
		err = cmdDecodeCap(os.Args[2:])
	case "verifykey":
		err = cmdVerifyKey(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `dsotool <command>

Flags accept -flag value, --flag value, and --flag=value forms; run a command
with -h for its full flag list.

commands:
  keygen     --out DIR [--bits 2048] [--exponent 65537]
             Generate an RSA key pair and write server.private.pem / server.public.pem.

  ps3-patch  --key FILE --ppu-hash PPU-xxxx [--vaddr 0x17FB338] [--orig-len N] [--title BLUS41045]
             Emit an RPCS3 patch.yml that overwrites the client's login RSA public
             key with the --key public key. --vaddr defaults to the BLUS41045 login key
             at 0x17FB338; note the EBOOT also holds a second, unrelated key at
             0x189AB48 which must NOT be patched in its place.

  authcheck  [-login-addr 127.0.0.1:50011] [-public-key data/keys/server.public.pem]
             [-psn-id 0110000100000000] [-app-version 100] [-ticket dev-ticket]
             Drive the login + auth handshake against a running server and print
             the game address, auth token, and game key.

  corpus     -out DIR -session NAME -key HEX
             Decrypt a tagged capture on stdin into a per-opcode message corpus,
             reassembling fragments and inflating the compressed ones.

  corpuscheck [-dir corpus] [-bucket NAME]... [-json] [-maxfail N] [-v]
             Replay the corpus against the protobuf schemas: decode every
             payload against its bucket's schema message, re-encode, and
             compare byte-for-byte. Exits 1 on any failure. See
             docs/corpuscheck.md.

  fieldstats [-dir corpus] [-bucket NAME]... [-direction c2s|s2c]
             [-max-distinct N] [-show-identified] [-out FILE]
             Measure the value distributions of the placeholder fields
             (unknown_N, field_N, fN) across the captured messages, keyed by
             schema path. See docs/fieldstats.md.

  responsesync [-dir corpus] [-only 0xNNNN,...] [-session SUBSTR]
               [-json] [-maxfind N] [-strict] [-v]
               Validate the server-response half of the corpus: pair s2c
               messages under 0x0000_unknown with their c2s requests by
               message index, then check each response payload against its
               mapped *Response schema. See docs/responsesync.md.

  decodecap  -key HEX [-all] [-grep SUBSTR]
             Decode tagged game datagrams from stdin one at a time and print the
             reliable-UDP layer underneath each.

  verifykey  -keys FILE -datagram HEX [s2c|c2s]  or  KEYHEX DATAGRAMHEX [s2c|c2s]
             Check a candidate CWC key against a captured datagram; prints the
             plaintext of the first key that verifies.
`)
}

func cmdKeygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ExitOnError)
	out := fs.String("out", "", "output directory (required)")
	bits := fs.Int("bits", 2048, "RSA key size in bits")
	exp := fs.Int("exponent", 65537, "RSA public exponent")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return fmt.Errorf("keygen: --out DIR is required")
	}

	priv, err := keys.GenerateWithExponent(*bits, *exp)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*out+"/server.private.pem", keys.PrivatePEM(priv), 0o600); err != nil {
		return err
	}
	pubPEM := keys.PublicPEM(&priv.PublicKey)
	if err := os.WriteFile(*out+"/server.public.pem", pubPEM, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote key pair to %s (bits=%d exponent=%d)\n", *out, *bits, *exp)
	fmt.Printf("public key PEM is %d bytes\n", len(pubPEM))
	return nil
}

func cmdPS3Patch(args []string) error {
	fs := flag.NewFlagSet("ps3-patch", flag.ExitOnError)
	keyFile := fs.String("key", "", "server public key PEM file (required)")
	ppu := fs.String("ppu-hash", "PPU-XXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXXX", "RPCS3 PPU hash the patch is scoped to")
	// Default to the login key. BLUS41045 embeds two distinct 2048-bit e=3
	// PEMs and only this one is used for the login handshake; the other, at
	// 0x189AB48, is not, and patching it instead yields a client that
	// connects but whose RSA block never decrypts.
	vaddrStr := fs.String("vaddr", defaultLoginKeyVaddr, "virtual address of the login key field to overwrite")
	title := fs.String("title", "BLUS41045", "title ID the patch is scoped to")
	origLenFlag := fs.Int("orig-len", 0, "size of the original key field in the EBOOT (0 = the --key PEM's size)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyFile == "" {
		return fmt.Errorf("ps3-patch: --key FILE is required")
	}
	// Keep the hex-string parse: --vaddr accepts bare hex without the 0x prefix,
	// which flag's base-0 integer parsing would reject.
	vaddr, err := strconv.ParseUint(strings.TrimPrefix(*vaddrStr, "0x"), 16, 64)
	if err != nil {
		return fmt.Errorf("ps3-patch: bad --vaddr: %w", err)
	}

	pubPEM, err := os.ReadFile(*keyFile)
	if err != nil {
		return err
	}
	// Validate it parses as a PKCS#1 public key.
	if _, err := keys.ParsePublicPEM(pubPEM); err != nil {
		return err
	}

	origLen := *origLenFlag
	if origLen == 0 {
		// Unset: the original field is as large as the --key PEM.
		origLen = len(pubPEM)
	}
	if len(pubPEM) > origLen {
		return fmt.Errorf("ps3-patch: our key PEM (%d bytes) is larger than the original (%d); regenerate with --exponent 3", len(pubPEM), origLen)
	}

	// RPCS3 has no "bytes" patch type: "byte" writes a single byte, so a hex
	// blob never applies. A PEM is ASCII, so "utf8" is the right type — it
	// memcpys the string as-is. ("cutf8" would append a NUL and overrun the
	// fixed-width field.) Newlines are escaped for YAML's double-quoted style.
	yamlStr := yamlQuote(pubPEM)

	fmt.Printf(`Version: 1.2

%s:
  "Lands Betwixt Reborn login key redirect":
    Games:
      "DARK SOULS II":
        %s: [ All ]
    Author: "Lands Betwixt Reborn"
    Patch Version: "1.0"
    Notes: |
      Replaces the login server RSA public key at 0x%X with the Lands Betwixt Reborn server's
      public key so the client's login/auth handshake targets this server.
      Our PEM is %d bytes; original field is %d bytes.
    Patch:
      - [ utf8, 0x%X, %s ]
`, *ppu, *title, vaddr, len(pubPEM), origLen, vaddr, yamlStr)
	return nil
}

// defaultLoginKeyVaddr is the virtual address of the BLUS41045 login RSA key.
const defaultLoginKeyVaddr = "0x17FB338"

// yamlQuote renders b as a YAML double-quoted scalar, escaping the characters
// that style defines. The PEM is ASCII, so only newlines, quotes and backslashes
// can occur in practice.
func yamlQuote(b []byte) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, c := range b {
		switch c {
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		case '"':
			sb.WriteString(`\"`)
		case '\\':
			sb.WriteString(`\\`)
		default:
			sb.WriteByte(c)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}
