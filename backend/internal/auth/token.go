package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"math/big"
	"strings"
)

// AgentTokenPrefix starts every agent token ("ctm_<random>").
const AgentTokenPrefix = "ctm_"

const (
	agentTokenRandomLen = 40 // base62 characters (~238 bits)
	tokenDisplayLen     = 6  // random characters kept in the display prefix
)

const base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// AgentToken is a freshly generated agent token. Store Hash and Prefix; show
// Plaintext to the user exactly once.
type AgentToken struct {
	Plaintext string // ctm_...
	Hash      []byte // SHA-256 of Plaintext (agent_tokens.token_hash)
	Prefix    string // display prefix, e.g. "ctm_AbC123" (agent_tokens.token_prefix)
}

// NewAgentToken generates a random agent token.
func NewAgentToken() (AgentToken, error) {
	var sb strings.Builder
	sb.WriteString(AgentTokenPrefix)
	max := big.NewInt(int64(len(base62)))
	for range agentTokenRandomLen {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return AgentToken{}, err
		}
		sb.WriteByte(base62[n.Int64()])
	}
	plain := sb.String()
	return AgentToken{
		Plaintext: plain,
		Hash:      HashToken(plain),
		Prefix:    plain[:len(AgentTokenPrefix)+tokenDisplayLen],
	}, nil
}

// HashToken is the SHA-256 digest stored for session and agent tokens.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// newSessionToken returns a random cookie value and its hash.
func newSessionToken() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token), nil
}
