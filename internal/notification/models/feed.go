package models

import (
	"errors"
	"time"
)

var ErrNotificationNotFound = errors.New("notification not found")

type MarkReadResult struct {
	Changed     bool
	ReadAt      time.Time
	UnreadCount int64
}

type MarkAllReadResult struct {
	MarkedCount int64
	UnreadCount int64
}
