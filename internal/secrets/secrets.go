package secrets

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/nacl/box"

	"takt.now/takt/internal/paths"
)

type keyFile struct {
	Public  string `json:"public"`
	Private string `json:"private"`
}

// DefaultWorkerKeyPath is worker.key in Takt's state directory.
func DefaultWorkerKeyPath() string {
	return filepath.Join(paths.StateDir(), "worker.key")
}

// EnsureWorkerKey loads or generates a NaCl X25519 keypair at keyPath (mode 0600)
// and returns the base64-encoded public key.
func EnsureWorkerKey(keyPath string) (string, error) {
	if keyPath == "" {
		keyPath = DefaultWorkerKeyPath()
	}
	if data, err := os.ReadFile(keyPath); err == nil {
		var kf keyFile
		if err := json.Unmarshal(data, &kf); err == nil && kf.Public != "" && kf.Private != "" {
			return kf.Public, nil
		}
	}
	pub, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return "", fmt.Errorf("generate worker keypair: %w", err)
	}
	kf := keyFile{
		Public:  base64.StdEncoding.EncodeToString(pub[:]),
		Private: base64.StdEncoding.EncodeToString(priv[:]),
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		return "", err
	}
	raw, _ := json.Marshal(kf)
	if err := os.WriteFile(keyPath, raw, 0o600); err != nil {
		return "", err
	}
	_ = os.Chmod(keyPath, 0o600)
	return kf.Public, nil
}

// Seal encrypts env vars to the target worker's X25519 public key using NaCl sealed box.
func Seal(pubKeyB64 string, env map[string]string) (string, error) {
	if len(env) == 0 {
		return "", nil
	}
	pubBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyB64))
	if err != nil || len(pubBytes) != 32 {
		return "", errors.New("invalid worker public key")
	}
	var pub [32]byte
	copy(pub[:], pubBytes)

	plain, err := json.Marshal(env)
	if err != nil {
		return "", err
	}
	sealed, err := box.SealAnonymous(nil, plain, &pub, rand.Reader)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Open decrypts a sealed box using the worker's private key at keyPath.
func Open(keyPath, sealedB64 string) (map[string]string, error) {
	if strings.TrimSpace(sealedB64) == "" {
		return nil, nil
	}
	if keyPath == "" {
		keyPath = DefaultWorkerKeyPath()
	}
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read worker key: %w", err)
	}
	var kf keyFile
	if err := json.Unmarshal(data, &kf); err != nil {
		return nil, fmt.Errorf("parse worker key: %w", err)
	}
	pubBytes, err := base64.StdEncoding.DecodeString(kf.Public)
	if err != nil || len(pubBytes) != 32 {
		return nil, errors.New("corrupt worker public key")
	}
	privBytes, err := base64.StdEncoding.DecodeString(kf.Private)
	if err != nil || len(privBytes) != 32 {
		return nil, errors.New("corrupt worker private key")
	}
	var pub, priv [32]byte
	copy(pub[:], pubBytes)
	copy(priv[:], privBytes)

	ciphertext, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sealedB64))
	if err != nil {
		return nil, fmt.Errorf("decode sealed secrets: %w", err)
	}
	plain, ok := box.OpenAnonymous(nil, ciphertext, &pub, &priv)
	if !ok {
		return nil, errors.New("failed to decrypt sealed secrets with worker key")
	}
	var env map[string]string
	if err := json.Unmarshal(plain, &env); err != nil {
		return nil, fmt.Errorf("parse decrypted secrets: %w", err)
	}
	return env, nil
}

// Redact matches against the original text so overlapping values cannot
// expose one another's suffixes. Avoid allocating for ordinary log lines.
func Redact(text string, values []string) string {
	return RedactTail(text, values, len(text))
}

// RedactTail masks before cutting the tail, even when a value straddles the cut.
func RedactTail(text string, values []string, limit int) string {
	var masked []bool
	for _, v := range values {
		if len(v) == 0 {
			continue
		}
		for off, end := 0, 0; off < len(text); {
			i := strings.Index(text[off:], v)
			if i < 0 {
				break
			}
			if masked == nil {
				masked = make([]bool, len(text))
			}
			start := off + i
			for i := max(start, end); i < start+len(v); i++ {
				masked[i] = true
			}
			end = start + len(v)
			off = start + 1
		}
	}
	cut := len(text) - min(len(text), max(limit, 0))
	text = text[cut:]
	if masked == nil {
		return text
	}
	masked = masked[cut:]
	var b strings.Builder
	for i, hide := range masked {
		if !hide {
			b.WriteByte(text[i])
		} else if i == 0 || !masked[i-1] {
			b.WriteString("[REDACTED]")
		}
	}
	return b.String()
}
