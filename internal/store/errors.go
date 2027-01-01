package store

import "errors"

// Sentinel errors returned by the store's account, key, and invite queries.
var (
	ErrNotFound         = errors.New("store: not found")
	ErrUsernameTaken    = errors.New("store: username already taken")
	ErrKeyExists        = errors.New("store: ssh key already registered")
	ErrInviteNotFound   = errors.New("store: invite not found")
	ErrInviteUsed       = errors.New("store: invite already used")
	ErrInviteExpired    = errors.New("store: invite expired")
	ErrInviteNotOwner   = errors.New("store: invite was not created by the owner")
	ErrInviteExists     = errors.New("store: invite code already exists")
	ErrDuplicateMessage = errors.New("store: message already stored")
	ErrOwnerExists      = errors.New("store: owner already registered")
	ErrOwnerName        = errors.New("store: first account must be the owner username")
	ErrOwnerDelete      = errors.New("store: owner account cannot be deleted")
	ErrLastKey          = errors.New("store: cannot remove last ssh key")
	ErrRecoveryInvalid  = errors.New("store: recovery code invalid")
	ErrRecoveryUsed     = errors.New("store: recovery code already used")
	ErrRecoveryCollide  = errors.New("store: recovery code collision")
)
