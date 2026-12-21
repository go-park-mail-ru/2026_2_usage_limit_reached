package models

import "github.com/google/uuid"

type LikeContribution struct {
	LikeID      uuid.UUID
	PostID      uuid.UUID
	CommentID   *uuid.UUID
	ActorID     uuid.UUID
	RecipientID uuid.UUID
}

func (l LikeContribution) TargetType() string {
	if l.CommentID != nil {
		return "comment"
	}
	return "post"
}
