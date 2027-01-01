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

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

const (
	refreshTokenEntropyBytes = 32
	inviteCodeEntropyBytes   = 16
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
	return "INV-" + hex.EncodeToString(randomBytes), nil
}
