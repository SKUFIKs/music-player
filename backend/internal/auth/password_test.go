package auth

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func TestArgon2HasherHashAndVerify(t *testing.T) {
	params := fastTestArgon2Params()
	hasher := newArgon2Hasher(params)
	const password = "correct horse battery staple"

	encoded, err := hasher.Hash(password)
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}

	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" {
		t.Fatalf("Hash() = %q, want a six-section PHC string", encoded)
	}
	if parts[1] != "argon2id" {
		t.Errorf("algorithm = %q, want argon2id", parts[1])
	}
	if parts[2] != "v=19" {
		t.Errorf("version = %q, want v=19", parts[2])
	}
	if parts[3] != "m=64,t=1,p=1" {
		t.Errorf("parameters = %q, want m=64,t=1,p=1", parts[3])
	}

	salt, err := base64.RawStdEncoding.Strict().DecodeString(parts[4])
	if err != nil {
		t.Fatalf("decode salt: %v", err)
	}
	if len(salt) != int(params.saltLength) {
		t.Errorf("salt length = %d, want %d", len(salt), params.saltLength)
	}

	key, err := base64.RawStdEncoding.Strict().DecodeString(parts[5])
	if err != nil {
		t.Fatalf("decode key: %v", err)
	}
	if len(key) != int(params.keyLength) {
		t.Errorf("key length = %d, want %d", len(key), params.keyLength)
	}
	if strings.Contains(encoded, password) {
		t.Fatal("encoded hash contains the plaintext password")
	}

	ok, err := hasher.Verify(password, encoded)
	if err != nil {
		t.Fatalf("Verify(correct password) error = %v", err)
	}
	if !ok {
		t.Fatal("Verify(correct password) = false, want true")
	}

	ok, err = hasher.Verify("wrong password", encoded)
	if ok {
		t.Fatal("Verify(wrong password) = true, want false")
	}
	if !errors.Is(err, errPasswordMismatch) {
		t.Fatalf("Verify(wrong password) error = %v, want errPasswordMismatch", err)
	}
}

func TestArgon2HasherUsesFreshSalt(t *testing.T) {
	hasher := newArgon2Hasher(fastTestArgon2Params())
	const password = "same-password"

	first, err := hasher.Hash(password)
	if err != nil {
		t.Fatalf("first Hash() error = %v", err)
	}
	second, err := hasher.Hash(password)
	if err != nil {
		t.Fatalf("second Hash() error = %v", err)
	}

	if first == second {
		t.Fatal("two hashes of the same password are identical; salt was reused")
	}
	for _, encoded := range []string{first, second} {
		ok, err := hasher.Verify(password, encoded)
		if err != nil || !ok {
			t.Errorf("Verify(%q) = (%v, %v), want (true, nil)", encoded, ok, err)
		}
	}
}

func TestArgon2HasherUsesEncodedParameters(t *testing.T) {
	hasher := newArgon2Hasher(argon2Params{
		memory:      128,
		iterations:  2,
		parallelism: 1,
		saltLength:  20,
		keyLength:   24,
	})

	encoded, err := hasher.Hash("")
	if err != nil {
		t.Fatalf("Hash(empty password) error = %v", err)
	}
	if !strings.Contains(encoded, "$m=128,t=2,p=1$") {
		t.Fatalf("Hash() = %q, want encoded custom parameters", encoded)
	}

	ok, err := hasher.Verify("", encoded)
	if err != nil || !ok {
		t.Fatalf("Verify(empty password) = (%v, %v), want (true, nil)", ok, err)
	}
}

func TestArgon2HasherDefaultParameters(t *testing.T) {
	hasher := newArgon2Hasher(defaultArgon2Params())
	encoded, err := hasher.Hash("s3cret-password")
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Fatalf("Hash() = %q, want default Argon2id parameters", encoded)
	}

	ok, err := hasher.Verify("s3cret-password", encoded)
	if err != nil || !ok {
		t.Fatalf("Verify(correct password) = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = hasher.Verify("wrong", encoded)
	if ok || !errors.Is(err, errPasswordMismatch) {
		t.Fatalf("Verify(wrong password) = (%v, %v), want (false, errPasswordMismatch)", ok, err)
	}
}

func TestArgon2HasherHashRandomError(t *testing.T) {
	hasher := newArgon2Hasher(fastTestArgon2Params())
	hasher.random = failingReader{err: errRandomSource}

	encoded, err := hasher.Hash("password")
	if err == nil {
		t.Fatal("Hash() error = nil, want random source error")
	}
	if !errors.Is(err, errRandomSource) {
		t.Fatalf("Hash() error = %v, want wrapped errRandomSource", err)
	}
	if encoded != "" {
		t.Errorf("Hash() = %q on error, want empty string", encoded)
	}
}

func TestArgon2HasherRejectsMalformedHashes(t *testing.T) {
	hasher := newArgon2Hasher(fastTestArgon2Params())
	valid := mustHashPassword(t, hasher, "password")

	replace := func(index int, value string) string {
		parts := strings.Split(valid, "$")
		parts[index] = value
		return strings.Join(parts, "$")
	}
	shortSalt := base64.RawStdEncoding.EncodeToString(make([]byte, minArgon2SaltLength-1))
	longSalt := base64.RawStdEncoding.EncodeToString(make([]byte, maxArgon2SaltLength+1))
	shortKey := base64.RawStdEncoding.EncodeToString(make([]byte, minArgon2KeyLength-1))
	longKey := base64.RawStdEncoding.EncodeToString(make([]byte, maxArgon2KeyLength+1))

	tests := []struct {
		name string
		hash string
	}{
		{name: "empty", hash: ""},
		{name: "not PHC", hash: "plain-text-password"},
		{name: "too few sections", hash: "$argon2id$v=19$m=64,t=1,p=1$c2FsdA"},
		{name: "too many sections", hash: valid + "$extra"},
		{name: "leading data", hash: "x" + valid},
		{name: "wrong algorithm", hash: replace(1, "argon2i")},
		{name: "wrong version", hash: replace(2, "v=18")},
		{name: "missing version prefix", hash: replace(2, "19")},
		{name: "wrong parameter count", hash: replace(3, "m=64,t=1")},
		{name: "duplicate memory", hash: replace(3, "m=64,m=64,t=1")},
		{name: "missing parallelism", hash: replace(3, "m=64,t=1")},
		{name: "unknown parameter", hash: replace(3, "m=64,t=1,p=1,x=1")},
		{name: "malformed parameter", hash: replace(3, "m64,t=1,p=1")},
		{name: "empty value", hash: replace(3, "m=,t=1,p=1")},
		{name: "non numeric memory", hash: replace(3, "m=many,t=1,p=1")},
		{name: "zero memory", hash: replace(3, "m=0,t=1,p=1")},
		{name: "zero iterations", hash: replace(3, "m=64,t=0,p=1")},
		{name: "zero parallelism", hash: replace(3, "m=64,t=1,p=0")},
		{name: "memory below minimum for threads", hash: replace(3, "m=4,t=1,p=2")},
		{name: "memory over limit", hash: replace(3, "m=262145,t=1,p=1")},
		{name: "iterations over limit", hash: replace(3, "m=64,t=11,p=1")},
		{name: "parallelism over limit", hash: replace(3, "m=64,t=1,p=9")},
		{name: "parallelism overflow", hash: replace(3, "m=64,t=1,p=256")},
		{name: "work factor over limit", hash: replace(3, "m=262144,t=3,p=1")},
		{name: "invalid salt base64", hash: replace(4, "***")},
		{name: "empty salt", hash: replace(4, "")},
		{name: "padded salt", hash: replace(4, strings.Split(valid, "$")[4]+"=")},
		{name: "salt too short", hash: replace(4, shortSalt)},
		{name: "salt too long", hash: replace(4, longSalt)},
		{name: "invalid key base64", hash: replace(5, "***")},
		{name: "empty key", hash: replace(5, "")},
		{name: "key too short", hash: replace(5, shortKey)},
		{name: "key too long", hash: replace(5, longKey)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ok, err := hasher.Verify("password", tt.hash)
			if ok {
				t.Fatal("Verify() = true, want false")
			}
			if !errors.Is(err, errInvalidPasswordHash) {
				t.Fatalf("Verify() error = %v, want errInvalidPasswordHash", err)
			}
		})
	}
}
