package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

const (
	refreshTokenEntropyBytes = 32
	inviteCodeEntropyBytes   = 16
	inviteCodePrefix         = "INV-"
)

type accessTokenClaims struct {
	Role string `json:"role"`
	jwt.RegisteredClaims
}

func issueAccessToken(
	secret []byte,
	userID uuid.UUID,
	role domain.Role,
	now time.Time,
	ttl time.Duration,
) (string, error) {
	if len(secret) == 0 {
		return "", errors.New("access token secret is not configured")
	}
	if userID == uuid.Nil {
		return "", errors.New("access token user id is required")
	}
	if !role.Valid() {
		return "", fmt.Errorf("access token role %q is invalid", role)
	}
	if ttl <= 0 {
		return "", errors.New("access token ttl must be positive")
	}

	now = now.UTC()
	claims := accessTokenClaims{
		Role: string(role),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}

	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
	if err != nil {
		return "", fmt.Errorf("sign access token: %w", err)
	}
	return signed, nil
}

func parseAccessToken(secret []byte, raw string, now time.Time) (Principal, error) {
	if len(secret) == 0 || strings.TrimSpace(raw) == "" {
		return Principal{}, fmt.Errorf("%w: token is empty", ErrInvalidAccessToken)
	}

	claims := new(accessTokenClaims)
	token, err := jwt.ParseWithClaims(
		raw,
		claims,
		func(token *jwt.Token) (any, error) {
			if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, fmt.Errorf("%w: unexpected signing method %q", ErrInvalidAccessToken, token.Method.Alg())
			}
			return secret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithTimeFunc(func() time.Time { return now.UTC() }),
	)
	if err != nil {
		return Principal{}, fmt.Errorf("%w: %v", ErrInvalidAccessToken, err)
	}
	if token == nil || !token.Valid {
		return Principal{}, fmt.Errorf("%w: token is not valid", ErrInvalidAccessToken)
	}

	userID, err := uuid.Parse(claims.Subject)
	if err != nil || userID == uuid.Nil {
		return Principal{}, fmt.Errorf("%w: invalid subject", ErrInvalidAccessToken)
	}

	role := domain.Role(claims.Role)
	if !role.Valid() {
		return Principal{}, fmt.Errorf("%w: invalid role", ErrInvalidAccessToken)
	}

	return Principal{UserID: userID, Role: role}, nil
}

func generateOpaqueToken(r io.Reader, size int) (string, error) {
	randomBytes, err := readRandom(r, size)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(randomBytes), nil
}

func hashRefreshToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func generateInviteCode(r io.Reader) (string, error) {
	randomBytes, err := readRandom(r, inviteCodeEntropyBytes)
	if err != nil {
		return "", err
	}
	return inviteCodePrefix + hex.EncodeToString(randomBytes), nil
}

// NormalizeInviteCode removes whitespace/invisible formatting characters that
// commonly arrive when a code is copied from a chat or admin panel, and
// canonicalizes the fixed-size hex format to "INV-" plus lowercase hex.
// Legacy mixed-case codes are preserved after trimming.
func NormalizeInviteCode(raw string) string {
	var cleaned strings.Builder
	cleaned.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Cc, r) {
			continue
		}
		cleaned.WriteRune(inviteConfusableASCII(r))
	}
	code := cleaned.String()
	const hexInviteLength = len(inviteCodePrefix) + inviteCodeEntropyBytes*2
	if len(code) != hexInviteLength ||
		!strings.EqualFold(code[:len(inviteCodePrefix)], inviteCodePrefix) {
		return code
	}
	suffix := code[len(inviteCodePrefix):]
	canonicalSuffix, ok := canonicalHexInviteSuffix(suffix)
	if !ok {
		return code
	}
	return inviteCodePrefix + canonicalSuffix
}

func canonicalHexInviteSuffix(value string) (string, bool) {
	var builder strings.Builder
	builder.Grow(len(value))
	for _, r := range value {
		switch r {
		case 'O', 'o':
			r = '0'
		case 'I', 'i', 'l', 'L':
			r = '1'
		}
		if r >= 'A' && r <= 'F' {
			r += 'a' - 'A'
		}
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return "", false
		}
		builder.WriteRune(r)
	}
	return builder.String(), true
}

func inviteConfusableASCII(r rune) rune {
	switch r {
	case '\u0410', '\u0430': // А/а
		return 'A'
	case '\u0412', '\u0432': // В/в
		return 'B'
	case '\u0421', '\u0441': // С/с
		return 'C'
	case '\u0415', '\u0435': // Е/е
		return 'E'
	case '\u041a', '\u043a': // К/к
		return 'K'
	case '\u041c', '\u043c': // М/м
		return 'M'
	case '\u041d', '\u043d': // Н/н
		return 'H'
	case '\u041e', '\u043e': // О/о
		return 'O'
	case '\u0420', '\u0440': // Р/р
		return 'P'
	case '\u0422', '\u0442': // Т/т
		return 'T'
	case '\u0423', '\u0443': // У/у
		return 'Y'
	case '\u0425', '\u0445': // Х/х
		return 'X'
	case '\u0406', '\u0456': // І/і
		return 'I'
	case '\u0408', '\u0458': // Ј/ј
		return 'J'
	case '\u0417', '\u0437': // З/з
		return '3'
	case '\u0411', '\u0431': // Б/б
		return '6'
	default:
		return r
	}
}
