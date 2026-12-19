package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

func HashSystemPrompt(prompt string) string {

	normalized := strings.TrimSpace(prompt)

	hash := sha256.Sum256(
		[]byte(normalized),
	)

	return hex.EncodeToString(hash[:])
}
