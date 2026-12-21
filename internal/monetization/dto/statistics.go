package dto

import (
	"time"

	"github.com/google/uuid"
)

type AuthorStatisticsRequest struct {
	AuthorCreatedAt time.Time
	AuthorID        uuid.UUID
	From            time.Time
	To              time.Time
	Timezone        string
}

type StatisticsPeriod struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type IncomeAmounts struct {
	SubscriptionsMinor *int64 `json:"subscriptions_minor"`
	DonationsMinor     *int64 `json:"donations_minor"`
}

type DonationSources struct {
	PostsMinor   int64 `json:"posts_minor"`
	ProfileMinor int64 `json:"profile_minor"`
}

type IncomePoint struct {
	From string `json:"from"`
	To   string `json:"to"`
	IncomeAmounts
}

type AuthorIncome struct {
	Period          StatisticsPeriod `json:"period"`
	GroupBy         string           `json:"group_by"`
	Currency        string           `json:"currency"`
	Totals          IncomeAmounts    `json:"totals"`
	DonationSources *DonationSources `json:"donation_sources"`
	Points          []IncomePoint    `json:"points"`
}

type IncomeBucket struct {
	Date                  time.Time
	SubscriptionsMinor    int64
	DonationsMinor        int64
	PostDonationsMinor    int64
	ProfileDonationsMinor int64
}

type AuthorIncomeData struct {
	Buckets []IncomeBucket
}

const (
	PostStatisticsSortNew             = "new"
	PostStatisticsSortOld             = "old"
	PostStatisticsSortDonationsDesc   = "donations_desc"
	PostStatisticsSortDonationsAsc    = "donations_asc"
	PostStatisticsSortSubscribersDesc = "subscribers_desc"
	PostStatisticsSortSubscribersAsc  = "subscribers_asc"
	PostStatisticsSortViewsDesc       = "views_desc"
	PostStatisticsSortViewsAsc        = "views_asc"
	PostStatisticsSortLikesDesc       = "likes_desc"
	PostStatisticsSortLikesAsc        = "likes_asc"
)

type PostStatisticsRequest struct {
	AuthorID uuid.UUID
	From     time.Time
	To       time.Time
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

type AuthorSubscribersStatistics struct {
	Period                StatisticsPeriod  `json:"period"`
	GroupBy               string            `json:"group_by"`
	ActiveAtEnd           *int64            `json:"active_at_end"`
	ActiveChange          *int64            `json:"active_change"`
	NewSubscriptionsCount *int64            `json:"new_subscriptions_count"`
	Tiers                 []SubscriberTier  `json:"tiers"`
	Points                []SubscriberPoint `json:"points"`
}

type SubscriberTier struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Status       string    `json:"status"`
	ActiveAtEnd  int64     `json:"active_at_end"`
	ActiveChange int64     `json:"active_change"`
}

type SubscriberPoint struct {
	From        string           `json:"from"`
	To          string           `json:"to"`
	ActiveCount *int64           `json:"active_count"`
	ByTier      map[string]int64 `json:"by_tier"`
}

type SubscriberChange struct {
	TierID uuid.UUID
	Date   *time.Time
	Change int64
}
