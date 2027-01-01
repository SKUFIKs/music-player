// Package domain contains shared business models, validation rules and errors.
package domain

import "errors"

var (
	ErrValidation          = errors.New("validation failed")
	ErrUserNotFound        = errors.New("user not found")
	ErrUsernameTaken       = errors.New("username already exists")
	ErrInviteNotFound      = errors.New("invite not found")
	ErrInviteExpired       = errors.New("invite expired")
	ErrInviteAlreadyUsed   = errors.New("invite already used")
	ErrRefreshTokenInvalid = errors.New("refresh token is invalid or expired")
	ErrInvalidCredentials  = errors.New("invalid username or password")
	ErrTrackNotFound       = errors.New("track not found")
	ErrTrackSourceNotFound = errors.New("track source not found")
)
