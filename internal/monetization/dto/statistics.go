package dto

import (
	"time"

	"github.com/google/uuid"
)

type AuthorIncomeRequest struct {
	AuthorCreatedAt time.Time
	AuthorID        uuid.UUID
	From            time.Time
	To              time.Time
	Timezone        string
}

type IncomePeriod struct {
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
	Period          IncomePeriod     `json:"period"`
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
