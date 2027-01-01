package httpapi

import (
	"math"
	"net/http"
	"time"

	"music-player-backend/internal/auth"
)

const maxInviteDurationHours int64 = math.MaxInt64 / int64(time.Hour)

type registerRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	InviteCode string `json:"invite_code"`
	DeviceName string `json:"device_name"`
}

type loginRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type createInviteRequest struct {
	ExpiresInHours *int64 `json:"expires_in_hours"`
}

type userResponse struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

type authSessionResponse struct {
	User         userResponse `json:"user"`
	AccessToken  string       `json:"access_token"`
	RefreshToken string       `json:"refresh_token"`
}

type tokenPairResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type inviteResponse struct {
	Code      string `json:"code"`
	ExpiresAt string `json:"expires_at"`
}

func sessionResponse(session auth.Session) authSessionResponse {
	return authSessionResponse{
		User: userResponse{
			ID:       session.User.ID.String(),
			Username: session.User.Username,
			Role:     string(session.User.Role),
		},
		AccessToken:  session.AccessToken,
		RefreshToken: session.RefreshToken,
	}
}

func (a *api) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.recordAuthAttempt("register", "failure")
		a.handleError(w, err)
		return
	}

	session, err := a.deps.Auth.Register(r.Context(), auth.RegisterInput{
		Username:   req.Username,
		Password:   req.Password,
		InviteCode: req.InviteCode,
		DeviceName: req.DeviceName,
	})
	if err != nil {
		a.recordAuthAttempt("register", "failure")
		a.handleError(w, err)
		return
	}

	a.recordAuthAttempt("register", "success")
	writeJSON(w, http.StatusCreated, sessionResponse(session))
}

func (a *api) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.recordAuthAttempt("login", "failure")
		a.handleError(w, err)
		return
	}

	session, err := a.deps.Auth.Login(r.Context(), auth.LoginInput{
		Username:   req.Username,
		Password:   req.Password,
		DeviceName: req.DeviceName,
	})
	if err != nil {
		a.recordAuthAttempt("login", "failure")
		a.handleError(w, err)
		return
	}

	a.recordAuthAttempt("login", "success")
	writeJSON(w, http.StatusOK, sessionResponse(session))
}

func (a *api) handleRefresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.recordAuthAttempt("refresh", "failure")
		a.handleError(w, err)
		return
	}

	pair, err := a.deps.Auth.Refresh(r.Context(), req.RefreshToken)
	if err != nil {
		a.recordAuthAttempt("refresh", "failure")
		a.handleError(w, err)
		return
	}

	a.recordAuthAttempt("refresh", "success")
	writeJSON(w, http.StatusOK, tokenPairResponse{
		AccessToken:  pair.AccessToken,
		RefreshToken: pair.RefreshToken,
	})
}

func (a *api) handleCreateInvite(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Unauthorized")
		return
	}

	var req createInviteRequest
	if err := decodeJSON(w, r, &req); err != nil {
		a.handleError(w, err)
		return
	}
	if req.ExpiresInHours == nil {
		a.handleError(w, validationError("expires_in_hours is required"))
		return
	}

	hours := *req.ExpiresInHours
	if hours <= 0 || hours > maxInviteDurationHours {
		a.handleError(w, validationError("expires_in_hours must be between 1 and %d", maxInviteDurationHours))
		return
	}

	invite, err := a.deps.Auth.CreateInvite(r.Context(), principal.UserID, time.Duration(hours)*time.Hour)
	if err != nil {
		a.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, inviteResponse{
		Code:      invite.Code,
		ExpiresAt: invite.ExpiresAt.UTC().Format(time.RFC3339),
	})
}

func (a *api) recordAuthAttempt(action, result string) {
	if a.deps.Metrics != nil {
		a.deps.Metrics.RecordAuthAttempt(action, result)
	}
}
