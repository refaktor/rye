package security

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// ErrCodeSignatureMissing is returned when a script has no final ;ryesig trailer.
var ErrCodeSignatureMissing = errors.New("code signature missing: script must end with a ';ryesig <hex>' trailer line")

// ParseCodeSignature parses a final trailer line of the form:
//
//	;ryesig <hex-encoded-ed25519-signature>
//
// The signed payload is the exact content before the single line separator that
// precedes the trailer line. No whitespace normalization is performed on the
// payload, so any change to the script bytes invalidates the signature

func ParseCodeSignature(content string) ([]byte, []byte, error) {
	const marker = ";ryesig "

	end := len(content)
	// Allow one optional newline after the trailer line, accept \n and \r\n.
	if end > 0 && content[end-1] == '\n' {
		end--
		if end > 0 && content[end-1] == '\r' {
			end--
		}
	}

	// get the ast line
	lineStart := strings.LastIndexByte(content[:end], '\n') + 1
	line := content[lineStart:end]
	// remove the optional trailing \r
	if strings.HasSuffix(line, "\r") {
		line = line[:len(line)-1]
	}
	// check for signature prefix
	if !strings.HasPrefix(line, marker) {
		return nil, nil, ErrCodeSignatureMissing
	}
	// get the signature
	sigHex := strings.TrimSpace(strings.TrimPrefix(line, marker))
	if sigHex == "" || strings.ContainsAny(sigHex, " \t\r\n") {
		return nil, nil, fmt.Errorf("invalid code signature format")
	}
	// decode string from hex
	sig, err := hex.DecodeString(sigHex)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid code signature format: %v", err)
	}
	// check if it has proper length
	if len(sig) != ed25519.SignatureSize {
		return nil, nil, fmt.Errorf("invalid code signature length: expected %d bytes, got %d", ed25519.SignatureSize, len(sig))
	}

	payloadEnd := lineStart
	if lineStart > 0 {
		payloadEnd = lineStart - 1 // exclude the '\n' ending the previous line
		if payloadEnd > 0 && content[payloadEnd-1] == '\r' {
			payloadEnd-- // exclude '\r' from a CRLF separator
		}
	}

	// return content and signature
	return []byte(content[:payloadEnd]), sig, nil
}

// FormatSignedContent signs payload with priv and appends the standard trailer.
// The payload bytes are preserved exactly as provided, no normalisation or anything like that
func FormatSignedContent(payload []byte, priv ed25519.PrivateKey) (string, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return "", fmt.Errorf("invalid private key length: expected %d bytes, got %d", ed25519.PrivateKeySize, len(priv))
	}
	sig := ed25519.Sign(priv, payload)
	return string(payload) + "\n;ryesig " + hex.EncodeToString(sig), nil
}
