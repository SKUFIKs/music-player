package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

var (
	errInvalidPasswordHash = errors.New("invalid password hash")
	errPasswordMismatch    = errors.New("password does not match")
)

const (
	defaultArgon2Memory     uint32 = 64 * 1024
	defaultArgon2Iterations uint32 = 3
	defaultArgon2Parallel   uint8  = 2
	defaultArgon2SaltLength uint32 = 16
	defaultArgon2KeyLength  uint32 = 32

	maxArgon2MemoryKiB  uint32 = 256 * 1024
	maxArgon2Iterations uint32 = 10
	maxArgon2Parallel   uint8  = 8
	maxArgon2Work       uint64 = 512 * 1024
	minArgon2SaltLength        = 8
	maxArgon2SaltLength        = 64
	minArgon2KeyLength         = 16
	maxArgon2KeyLength         = 64
)

var phcBase64 = base64.RawStdEncoding.Strict()

type argon2Params struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
	saltLength  uint32
	keyLength   uint32
}

type argon2Hasher struct {
	params argon2Params
	random io.Reader
}

func defaultArgon2Params() argon2Params {
	return argon2Params{
		memory:      defaultArgon2Memory,
		iterations:  defaultArgon2Iterations,
		parallelism: defaultArgon2Parallel,
		saltLength:  defaultArgon2SaltLength,
		keyLength:   defaultArgon2KeyLength,
	}
}

func newArgon2Hasher(params argon2Params) *argon2Hasher {
	return &argon2Hasher{
		params: params,
		random: rand.Reader,
	}
}

// Hash derives an Argon2id key with a fresh random salt and encodes it using
// the PHC string format.
func (h *argon2Hasher) Hash(password string) (string, error) {
	if h == nil {
		return "", errors.New("password hasher is not configured")
	}

	salt, err := readRandom(h.random, int(h.params.saltLength))
	if err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}

	key := argon2.IDKey(
		[]byte(password),
		salt,
		h.params.iterations,
		h.params.memory,
		h.params.parallelism,
		h.params.keyLength,
	)

	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		h.params.memory,
		h.params.iterations,
		h.params.parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	), nil
}

// Verify checks password against a PHC-encoded Argon2id hash in constant time.
func (h *argon2Hasher) Verify(password, encodedHash string) (bool, error) {
	parsed, err := parseArgon2Hash(encodedHash)
	if err != nil {
		return false, err
	}

	derived := argon2.IDKey(
		[]byte(password),
		parsed.salt,
		parsed.iterations,
		parsed.memory,
		parsed.parallelism,
		uint32(len(parsed.key)),
	)
	if subtle.ConstantTimeCompare(derived, parsed.key) != 1 {
		return false, errPasswordMismatch
	}
	return true, nil
}

type parsedArgon2Hash struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
	salt        []byte
	key         []byte
}

func parseArgon2Hash(encoded string) (parsedArgon2Hash, error) {
	fail := func(format string, args ...any) (parsedArgon2Hash, error) {
		return parsedArgon2Hash{}, fmt.Errorf("%w: %s", errInvalidPasswordHash, fmt.Sprintf(format, args...))
	}

	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" {
		return fail("expected PHC string with six sections")
	}
	if parts[1] != "argon2id" {
		return fail("unsupported algorithm %q", parts[1])
	}
	expectedVersion := fmt.Sprintf("v=%d", argon2.Version)
	if parts[2] != expectedVersion {
		return fail("unsupported version %q", parts[2])
	}

	memory, iterations, parallelism, err := parseArgon2Params(parts[3])
	if err != nil {
		return fail("%v", err)
	}
	if memory < 8*uint32(parallelism) {
		return fail("memory must be at least 8 KiB per thread")
	}
	if memory > maxArgon2MemoryKiB {
		return fail("memory parameter exceeds limit")
	}
	if iterations > maxArgon2Iterations {
		return fail("iterations parameter exceeds limit")
	}
	if parallelism > maxArgon2Parallel {
		return fail("parallelism parameter exceeds limit")
	}
	if uint64(memory)*uint64(iterations) > maxArgon2Work {
		return fail("work factor exceeds limit")
	}

	salt, err := phcBase64.DecodeString(parts[4])
	if err != nil {
		return fail("invalid salt encoding")
	}
	if len(salt) < minArgon2SaltLength || len(salt) > maxArgon2SaltLength {
		return fail("salt length must be between %d and %d bytes", minArgon2SaltLength, maxArgon2SaltLength)
	}

	key, err := phcBase64.DecodeString(parts[5])
	if err != nil {
		return fail("invalid key encoding")
	}
	if len(key) < minArgon2KeyLength || len(key) > maxArgon2KeyLength {
		return fail("key length must be between %d and %d bytes", minArgon2KeyLength, maxArgon2KeyLength)
	}

	return parsedArgon2Hash{
		memory:      memory,
		iterations:  iterations,
		parallelism: parallelism,
		salt:        salt,
		key:         key,
	}, nil
}

func parseArgon2Params(raw string) (uint32, uint32, uint8, error) {
	segments := strings.Split(raw, ",")
	if len(segments) != 3 {
		return 0, 0, 0, errors.New("parameter section must contain m, t and p")
	}

	var (
		memory      uint32
		iterations  uint32
		parallelism uint8
		seen        [3]bool
	)

	for _, segment := range segments {
		name, value, ok := strings.Cut(segment, "=")
		if !ok || value == "" {
			return 0, 0, 0, fmt.Errorf("malformed parameter %q", segment)
		}

		switch name {
		case "m":
			if seen[0] {
				return 0, 0, 0, errors.New("duplicate memory parameter")
			}
			seen[0] = true
			parsed, err := strconv.ParseUint(value, 10, 32)
			if err != nil {
				return 0, 0, 0, errors.New("invalid memory parameter")
			}
			memory = uint32(parsed)
		case "t":
			if seen[1] {
				return 0, 0, 0, errors.New("duplicate iterations parameter")
			}
			seen[1] = true
			parsed, err := strconv.ParseUint(value, 10, 32)
			if err != nil {
				return 0, 0, 0, errors.New("invalid iterations parameter")
			}
			iterations = uint32(parsed)
		case "p":
			if seen[2] {
				return 0, 0, 0, errors.New("duplicate parallelism parameter")
			}
			seen[2] = true
			parsed, err := strconv.ParseUint(value, 10, 8)
			if err != nil {
				return 0, 0, 0, errors.New("invalid parallelism parameter")
			}
			parallelism = uint8(parsed)
		default:
			return 0, 0, 0, fmt.Errorf("unknown parameter %q", name)
		}
	}

	if !seen[0] || !seen[1] || !seen[2] {
		return 0, 0, 0, errors.New("missing required parameter")
	}
	if memory == 0 || iterations == 0 || parallelism == 0 {
		return 0, 0, 0, errors.New("parameters must be positive")
	}
	return memory, iterations, parallelism, nil
}
