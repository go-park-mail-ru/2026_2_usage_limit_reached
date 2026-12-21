package monetization

import (
	"time"

	"github.com/google/uuid"
)

type PostStatisticsRequest struct {
	AuthorID uuid.UUID
	From, To time.Time
	PostIDs  []uuid.UUID
	Sort     string
	After    *PostStatisticsCursor
}

type PostStatistics struct {
	PostID              uuid.UUID
	DonationsMinor      *int64
	NewSubscribersCount *int64
}

type PostStatisticsPage struct {
	Items   []PostStatistics
	HasMore bool
}

type PostStatisticsCursor struct {
	PostID uuid.UUID
	Value  int64
}
