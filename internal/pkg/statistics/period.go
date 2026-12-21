package statistics

import (
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
)

const (
	Period7Days  = "7d"
	Period30Days = "30d"
	PeriodYear   = "year"
	PeriodAll    = "all"
)

const (
	periodField   = "period"
	fromField     = "from"
	toField       = "to"
	timezoneField = "timezone"

	defaultTimezone = "UTC"
)

type PeriodParams struct {
	Period   string
	From     string
	To       string
	Timezone string
}

func ParsePeriod(query url.Values) PeriodParams {
	params := PeriodParams{
		Period:   query.Get(periodField),
		From:     query.Get(fromField),
		To:       query.Get(toField),
		Timezone: query.Get(timezoneField),
	}
	if params.Period == "" && params.From == "" && params.To == "" {
		params.Period = Period30Days
	}
	if params.Timezone == "" {
		params.Timezone = defaultTimezone
	}
	return params
}

func (p PeriodParams) Validate(v *validator.Validator) error {
	errs := make([]error, 0)
	if !v.IsValidStatisticsTimezone(p.Timezone) {
		errs = append(errs, errors.New("invalid statistics timezone"))
	}
	if !v.IsValidStatisticsPeriod(p.Period, p.From, p.To, p.Timezone, time.Now()) {
		errs = append(errs, errors.New("invalid statistics period"))
	}
	if len(errs) != 0 {
		return errors.Join(append(errs, validator.ErrValidation)...)
	}
	return nil
}

// Возвращает полуоткрытый интервал [from, to) в часовом поясе запроса
func (p PeriodParams) Resolve(createdAt, now time.Time) (time.Time, time.Time, error) {
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("statistics timezone: %w", err)
	}

	now = now.In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	var from time.Time
	to := now

	if p.From != "" {
		from, err = time.ParseInLocation(time.DateOnly, p.From, loc)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("statistics from: %w", err)
		}
		to, err = time.ParseInLocation(time.DateOnly, p.To, loc)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("statistics to: %w", err)
		}
		if to.Before(from) || to.After(today) {
			return time.Time{}, time.Time{}, errors.New("invalid statistics period")
		}
		to = to.AddDate(0, 0, 1)
		if to.After(now) {
			to = now
		}
	} else {
		switch p.Period {
		case Period7Days:
			from = today.AddDate(0, 0, -6)
		case Period30Days:
			from = today.AddDate(0, 0, -29)
		case PeriodYear:
			from = time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, loc).AddDate(0, -11, 0)
		case PeriodAll:
			created := createdAt.In(loc)
			from = time.Date(created.Year(), created.Month(), created.Day(), 0, 0, 0, 0, loc)
		default:
			return time.Time{}, time.Time{}, errors.New("invalid statistics period")
		}
	}
	return from, to, nil
}
