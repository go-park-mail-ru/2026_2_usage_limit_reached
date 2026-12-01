package models

import "github.com/google/uuid"

type ProfileAuthor struct {
	Bio      string
	Category string
}

type ProfileAuthorUpdate struct {
	Bio      string
	Category *string
}

type Profile struct {
	User   User
	Author *ProfileAuthor
}

type ProfileUpdate struct {
	UserID   uuid.UUID
	Nickname string
	Author   *ProfileAuthorUpdate
}

type ProfileUpdateResult struct {
	Nickname string
	Author   *ProfileAuthor
}
