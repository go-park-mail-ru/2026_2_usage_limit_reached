package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrMediaNotFound = errors.New("media not found")
)

type MediaType string

const (
	MediaTypeImage MediaType = "image"
	MediaTypeVideo MediaType = "video"
	MediaTypeAudio MediaType = "audio"
	MediaTypeFile  MediaType = "file"
)

type Media struct {
	ID        uuid.UUID
	AuthorID  uuid.UUID
	MediaType MediaType
	MimeType  string
	MediaKey  string
	Filename  string
	SizeBytes int64
	CreatedAt time.Time
	UpdatedAt time.Time
}
