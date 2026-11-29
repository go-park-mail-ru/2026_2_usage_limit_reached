package models

import "github.com/google/uuid"

type ProfileAuthor struct {
	Bio      string
	Category *string
}

// Profile — read model профиля: пользователь и опциональный автор.
type Profile struct {
	User   User
	Author *ProfileAuthor
}

// ProfileUpdate — входные данные для транзакционного обновления профиля.
type ProfileUpdate struct {
	UserID   uuid.UUID
	Nickname string
	Author   *ProfileAuthor // nil = author не трогаем
}

type ProfileUpdateResult struct {
	Nickname string
	Author   *ProfileAuthor
}
