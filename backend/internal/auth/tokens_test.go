package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"music-player-backend/internal/domain"
)

func TestIssueAndParseAccessToken(t *testing.T) {
	secret := []byte(serviceTestSecret)
	userID := uuid.Must(uuid.NewV7())
	ttl := 15 * time.Minute

	for _, role := range []domain.Role{domain.RoleAdmin, domain.RoleUser} {
		t.Run(string(role), func(t *testing.T) {
			raw, err := issueAccessToken(secret, userID, role, serviceTestNow, ttl)
			if err != nil {
				t.Fatalf("issueAccessToken() error = %v", err)
			}

			parsed, err := jwt.Parse(
				raw,
				func(token *jwt.Token) (any, error) {
					if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
						t.Fatalf("token algorithm = %q, want HS256", token.Method.Alg())
					}
					return secret, nil
				},
				jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
				jwt.WithTimeFunc(func() time.Time { return serviceTestNow }),
			)
			if err != nil {
				t.Fatalf("jwt.Parse() error = %v", err)
			}
			claims, ok := parsed.Claims.(jwt.MapClaims)
			if !ok {
				t.Fatalf("claims type = %T, want jwt.MapClaims", parsed.Claims)
			}
			if got := claims["sub"]; got != userID.String() {
				t.Errorf("sub = %v, want %q", got, userID.String())
			}
			if got := claims["role"]; got != string(role) {
				t.Errorf("role = %v, want %q", got, role)
			}
			if got := int64(claims["iat"].(float64)); got != serviceTestNow.Unix() {
				t.Errorf("iat = %d, want %d", got, serviceTestNow.Unix())
			}
			if got := int64(claims["exp"].(float64)); got != serviceTestNow.Add(ttl).Unix() {
				t.Errorf("exp = %d, want %d", got, serviceTestNow.Add(ttl).Unix())
			}

			principal, err := parseAccessToken(secret, raw, serviceTestNow.Add(ttl-time.Second))
			if err != nil {
				t.Fatalf("parseAccessToken() error = %v", err)
			}
			if principal.UserID != userID || principal.Role != role {
				t.Errorf("parseAccessToken() = %+v, want userID=%s role=%s", principal, userID, role)
			}
		})
	}
}

func TestParseAccessTokenRejectsWrongSignature(t *testing.T) {
	userID := uuid.Must(uuid.NewV7())
	raw, err := issueAccessToken([]byte(serviceTestSecret), userID, domain.RoleUser, serviceTestNow, time.Hour)
	if err != nil {
		t.Fatalf("issueAccessToken() error = %v", err)
	}

	_, err = parseAccessToken([]byte("ffffffffffffffffffffffffffffffff"), raw, serviceTestNow)
	if !errors.Is(err, ErrInvalidAccessToken) {
		t.Fatalf("parseAccessToken() error = %v, want ErrInvalidAccessToken", err)
	}
}

func TestParseAccessTokenRejectsExpiredToken(t *testing.T) {
	secret := []byte(serviceTestSecret)
	ttl := time.Hour
	raw, err := issueAccessToken(secret, uuid.Must(uuid.NewV7()), domain.RoleUser, serviceTestNow, ttl)
	if err != nil {
		t.Fatalf("issueAccessToken() error = %v", err)
	}

	if _, err := parseAccessToken(secret, raw, serviceTestNow.Add(ttl-time.Second)); err != nil {
		t.Fatalf("token rejected before expiry: %v", err)
	}
	for _, at := range []time.Time{serviceTestNow.Add(ttl), serviceTestNow.Add(ttl + time.Second)} {
		if _, err := parseAccessToken(secret, raw, at); !errors.Is(err, ErrInvalidAccessToken) {
			t.Errorf("parseAccessToken(at %s) error = %v, want ErrInvalidAccessToken", at, err)
		}
	}
}

func TestParseAccessTokenRejectsOtherAlgorithms(t *testing.T) {
	secret := []byte(serviceTestSecret)
	claims := accessTokenClaims{
		Role: string(domain.RoleUser),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   uuid.Must(uuid.NewV7()).String(),
			IssuedAt:  jwt.NewNumericDate(serviceTestNow),
			ExpiresAt: jwt.NewNumericDate(serviceTestNow.Add(time.Hour)),
		},
	}

	hs512, err := jwt.NewWithClaims(jwt.SigningMethodHS512, claims).SignedString(secret)
	if err != nil {
		t.Fatalf("sign HS512 token: %v", err)
	}
	none, err := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("sign none token: %v", err)
	}

	for name, raw := range map[string]string{"HS512": hs512, "none": none} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseAccessToken(secret, raw, serviceTestNow); !errors.Is(err, ErrInvalidAccessToken) {
				t.Fatalf("parseAccessToken() error = %v, want ErrInvalidAccessToken", err)
			}
		})
	}
}

func TestParseAccessTokenRejectsInvalidClaims(t *testing.T) {
	secret := []byte(serviceTestSecret)
	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name   string
		claims accessTokenClaims
	}{
		{
			name: "invalid subject",
			claims: accessTokenClaims{
				Role: string(domain.RoleUser),
				RegisteredClaims: jwt.RegisteredClaims{
					Subject:   "not-a-uuid",
					IssuedAt:  jwt.NewNumericDate(serviceTestNow),
					ExpiresAt: jwt.NewNumericDate(serviceTestNow.Add(time.Hour)),
				},
			},
		},
		{
			name: "nil subject",
			claims: accessTokenClaims{
				Role: string(domain.RoleAdmin),
				RegisteredClaims: jwt.RegisteredClaims{
					Subject:   uuid.Nil.String(),
					IssuedAt:  jwt.NewNumericDate(serviceTestNow),
					ExpiresAt: jwt.NewNumericDate(serviceTestNow.Add(time.Hour)),
				},
			},
		},
		{
			name: "missing subject",
			claims: accessTokenClaims{
				Role: string(domain.RoleUser),
				RegisteredClaims: jwt.RegisteredClaims{
					IssuedAt:  jwt.NewNumericDate(serviceTestNow),
					ExpiresAt: jwt.NewNumericDate(serviceTestNow.Add(time.Hour)),
				},
			},
		},
		{
			name: "unknown role",
			claims: accessTokenClaims{
				Role: "owner",
				RegisteredClaims: jwt.RegisteredClaims{
					Subject:   userID.String(),
					IssuedAt:  jwt.NewNumericDate(serviceTestNow),
					ExpiresAt: jwt.NewNumericDate(serviceTestNow.Add(time.Hour)),
				},
			},
		},
		{
			name: "missing role",
			claims: accessTokenClaims{
				RegisteredClaims: jwt.RegisteredClaims{
					Subject:   userID.String(),
					IssuedAt:  jwt.NewNumericDate(serviceTestNow),
					ExpiresAt: jwt.NewNumericDate(serviceTestNow.Add(time.Hour)),
				},
			},
		},
		{
			name: "missing expiration",
			claims: accessTokenClaims{
				Role: string(domain.RoleUser),
				RegisteredClaims: jwt.RegisteredClaims{
					Subject:  userID.String(),
					IssuedAt: jwt.NewNumericDate(serviceTestNow),
				},
			},
		},
		{
			name: "issued in the future",
			claims: accessTokenClaims{
				Role: string(domain.RoleUser),
				RegisteredClaims: jwt.RegisteredClaims{
					Subject:   userID.String(),
					IssuedAt:  jwt.NewNumericDate(serviceTestNow.Add(time.Minute)),
					ExpiresAt: jwt.NewNumericDate(serviceTestNow.Add(time.Hour)),
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, tt.claims).SignedString(secret)
			if err != nil {
				t.Fatalf("sign token: %v", err)
			}
			if _, err := parseAccessToken(secret, raw, serviceTestNow); !errors.Is(err, ErrInvalidAccessToken) {
				t.Fatalf("parseAccessToken() error = %v, want ErrInvalidAccessToken", err)
			}
		})
	}
}

func TestParseAccessTokenRejectsMalformedInput(t *testing.T) {
	secret := []byte(serviceTestSecret)
	valid, err := issueAccessToken(secret, uuid.Must(uuid.NewV7()), domain.RoleUser, serviceTestNow, time.Hour)
	if err != nil {
		t.Fatalf("issueAccessToken() error = %v", err)
	}

	tests := []struct {
		name   string
		secret []byte
		raw    string
	}{
		{name: "empty", secret: secret, raw: ""},
		{name: "whitespace", secret: secret, raw: "   "},
		{name: "garbage", secret: secret, raw: "not.a.jwt"},
		{name: "padded token", secret: secret, raw: " " + valid},
		{name: "empty secret", secret: nil, raw: valid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseAccessToken(tt.secret, tt.raw, serviceTestNow); !errors.Is(err, ErrInvalidAccessToken) {
				t.Fatalf("parseAccessToken() error = %v, want ErrInvalidAccessToken", err)
			}
		})
	}
}

func TestIssueAccessTokenValidation(t *testing.T) {
	secret := []byte(serviceTestSecret)
	userID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name   string
		secret []byte
		userID uuid.UUID
		role   domain.Role
		ttl    time.Duration
	}{
		{name: "empty secret", secret: nil, userID: userID, role: domain.RoleUser, ttl: time.Hour},
		{name: "nil user", secret: secret, userID: uuid.Nil, role: domain.RoleUser, ttl: time.Hour},
		{name: "invalid role", secret: secret, userID: userID, role: domain.Role("guest"), ttl: time.Hour},
		{name: "zero ttl", secret: secret, userID: userID, role: domain.RoleUser, ttl: 0},
		{name: "negative ttl", secret: secret, userID: userID, role: domain.RoleUser, ttl: -time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := issueAccessToken(tt.secret, tt.userID, tt.role, serviceTestNow, tt.ttl)
			if err == nil {
				t.Fatal("issueAccessToken() error = nil, want validation error")
			}
			if raw != "" {
				t.Errorf("issueAccessToken() = %q, want empty token", raw)
			}
		})
	}
}

func TestGenerateOpaqueToken(t *testing.T) {
	input := bytes.Repeat([]byte{0xfb}, refreshTokenEntropyBytes)
	raw, err := generateOpaqueToken(bytes.NewReader(input), refreshTokenEntropyBytes)
	if err != nil {
		t.Fatalf("generateOpaqueToken() error = %v", err)
	}
	if raw != base64.RawURLEncoding.EncodeToString(input) {
		t.Errorf("generateOpaqueToken() = %q, want deterministic base64url value", raw)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		t.Fatalf("decode token: %v", err)
	}
	if len(decoded) != refreshTokenEntropyBytes {
		t.Errorf("decoded token length = %d, want %d", len(decoded), refreshTokenEntropyBytes)
	}
}

func TestReadRandomErrors(t *testing.T) {
	if _, err := readRandom(nil, 16); err == nil {
		t.Error("readRandom(nil) error = nil, want error")
	}
	if _, err := readRandom(bytes.NewReader(nil), 0); err == nil {
		t.Error("readRandom(size=0) error = nil, want error")
	}
	if _, err := readRandom(failingReader{err: errRandomSource}, 16); !errors.Is(err, errRandomSource) {
		t.Errorf("readRandom(failing reader) error = %v, want errRandomSource", err)
	}
	if _, err := readRandom(bytes.NewReader([]byte{1}), 16); err == nil {
		t.Error("readRandom(short reader) error = nil, want error")
	}
}

func TestHashRefreshToken(t *testing.T) {
	const raw = "abc"
	const expected = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"

	got := hashRefreshToken(raw)
	if got != expected {
		t.Fatalf("hashRefreshToken() = %q, want %q", got, expected)
	}
	if got == raw {
		t.Fatal("hashRefreshToken() returned raw token")
	}
	sum := sha256.Sum256([]byte(raw))
	if got != hex.EncodeToString(sum[:]) {
		t.Fatal("hashRefreshToken() is not SHA-256 hex")
	}
	if hashRefreshToken(raw) != got {
		t.Fatal("hashRefreshToken() is not deterministic")
	}
}

func TestGenerateInviteCode(t *testing.T) {
	input := bytes.Repeat([]byte{0x0a}, inviteCodeEntropyBytes)
	code, err := generateInviteCode(bytes.NewReader(input))
	if err != nil {
		t.Fatalf("generateInviteCode() error = %v", err)
	}
	want := "INV-" + hex.EncodeToString(input)
	if code != want {
		t.Fatalf("generateInviteCode() = %q, want %q", code, want)
	}
	if !strings.HasPrefix(code, "INV-") {
		t.Errorf("code %q does not start with INV-", code)
	}

	if _, err := generateInviteCode(failingReader{err: errRandomSource}); !errors.Is(err, errRandomSource) {
		t.Errorf("generateInviteCode(failing reader) error = %v, want errRandomSource", err)
	}
}
