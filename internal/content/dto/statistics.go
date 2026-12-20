package dto

import (
	"errors"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"

	"github.com/google/uuid"
)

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

type PostStatisticsParams struct {
	Period   string
	From     string
	To       string
	Timezone string
	Sort     string
	Query    string
	Cursor   string
}

func (p PostStatisticsParams) Validate(v *validator.Validator) error {
	errs := make([]error, 0)
	if !v.IsValidStatisticsTimezone(p.Timezone) {
		errs = append(errs, errors.New("invalid statistics timezone"))
	}
	if !v.IsValidStatisticsPeriod(p.Period, p.From, p.To, p.Timezone, time.Now()) {
		errs = append(errs, errors.New("invalid statistics period"))
	}
	if !v.IsValidPostStatisticsSort(p.Sort) {
		errs = append(errs, errors.New("invalid post statistics sort"))
	}
	if !v.IsValidSearchQuery(p.Query) {
		errs = append(errs, errors.New("invalid search query"))
	}
	if len(errs) != 0 {
		errs = append(errs, validator.ErrValidation)
		return errors.Join(errs...)
	}
	return nil
}

type StatisticsPeriod struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type PostStatisticsItem struct {
	ID                  uuid.UUID  `json:"id"`
	Title               string     `json:"title"`
	CoverMediaID        *uuid.UUID `json:"-"`
	CoverURL            *string    `json:"cover_url"`
	PublishedAt         *time.Time `json:"published_at"`
	DonationsMinor      *int64     `json:"donations_minor"`
	NewSubscribersCount *int64     `json:"new_subscribers_count"`
	ViewsCount          *int64     `json:"views_count"`
	LikesCount          *int64     `json:"likes_count"`
}

type PostStatisticsPage struct {
	Period     StatisticsPeriod     `json:"period"`
	Currency   string               `json:"currency"`
	Items      []PostStatisticsItem `json:"items"`
	NextCursor *string              `json:"next_cursor"`
}

type PostStatisticsQuery struct {
	PostStatisticsScope
	Query, Sort string
}

type PostStatisticsScope struct {
	AuthorID uuid.UUID `json:"author_id"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
}

type PostStatisticsCursor struct {
	PostStatisticsScope
	Value       int64      `json:"value"`                  // Значение показателя у последнего поста, для сортировки по дате не используется
	PostID      uuid.UUID  `json:"post_id"`                // ID последнего показанного поста
	PublishedAt *time.Time `json:"published_at,omitempty"` // Время публикации последнего показанного поста
}
