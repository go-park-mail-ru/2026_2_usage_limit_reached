package dto

import (
	"errors"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/google/uuid"
)

type AuthorStatisticsRequest struct {
	AuthorCreatedAt time.Time
	AuthorID        uuid.UUID
	From            time.Time
	To              time.Time
	Timezone        string
}

//easyjson:json
type StatisticsPeriod struct {
	From string `json:"from"`
	To   string `json:"to"`
}

//easyjson:json
type IncomeAmounts struct {
	SubscriptionsMinor *int64 `json:"subscriptions_minor"`
	DonationsMinor     *int64 `json:"donations_minor"`
}

//easyjson:json
type DonationSources struct {
	PostsMinor   int64 `json:"posts_minor"`
	ProfileMinor int64 `json:"profile_minor"`
}

//easyjson:json
type IncomePoint struct {
	From string `json:"from"`
	To   string `json:"to"`
	IncomeAmounts
}

//easyjson:json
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

//easyjson:json
type AuthorSubscribersStatistics struct {
	Period                StatisticsPeriod  `json:"period"`
	GroupBy               string            `json:"group_by"`
	ActiveAtEnd           *int64            `json:"active_at_end"`
	ActiveChange          *int64            `json:"active_change"`
	NewSubscriptionsCount *int64            `json:"new_subscriptions_count"`
	Tiers                 []SubscriberTier  `json:"tiers"`
	Points                []SubscriberPoint `json:"points"`
}

//easyjson:json
type SubscriberTier struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Status       string    `json:"status"`
	ActiveAtEnd  int64     `json:"active_at_end"`
	ActiveChange int64     `json:"active_change"`
}

//easyjson:json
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

const (
	SubscriberSortNew      = "new"
	SubscriberSortOld      = "old"
	SubscriberSortTierAsc  = "tier_asc"
	SubscriberSortTierDesc = "tier_desc"
)

var (
	ErrInvalidSubscriberQuery = errors.New("invalid_query")
	ErrInvalidSubscriberSort  = errors.New("invalid_sort")
)

type ActiveSubscribersParams struct {
	Sort   string
	Query  string
	Cursor string
}

func (p ActiveSubscribersParams) Validate(v *validator.Validator) error {
	if !v.IsValidSearchQuery(p.Query) {
		return ErrInvalidSubscriberQuery
	}
	if !v.IsValidSubscriberSort(p.Sort) {
		return ErrInvalidSubscriberSort
	}
	return nil
}

//easyjson:json
type SubscriberUser struct {
	ID       uuid.UUID `json:"id"`
	Username string    `json:"username"`
	Nickname string    `json:"nickname"`
}

//easyjson:json
type ActiveSubscriber struct {
	User         SubscriberUser            `json:"user"`
	Tier         SubscriptionTierReference `json:"tier"`
	SubscribedAt time.Time                 `json:"subscribed_at"`
	PriceMinor   int64                     `json:"-"`
}

//easyjson:json
type ActiveSubscribersPage struct {
	Items      []ActiveSubscriber `json:"items"`
	NextCursor *string            `json:"next_cursor"`
}

//easyjson:json
type ActiveSubscribersCursor struct {
	AuthorID     uuid.UUID `json:"author_id"`
	Sort         string    `json:"sort"`
	Query        string    `json:"q"`
	UserID       uuid.UUID `json:"user_id"`
	SubscribedAt time.Time `json:"subscribed_at"`
	PriceMinor   int64     `json:"price_minor"`
}
