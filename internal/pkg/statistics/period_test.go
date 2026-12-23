package statistics_test

import (
	"net/url"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/stretchr/testify/require"
)

func TestParsePeriod(t *testing.T) {
	require.Equal(t, statistics.PeriodParams{Period: "30d", Timezone: "UTC"}, statistics.ParsePeriod(nil))
	query := url.Values{"from": {"2025-01-01"}, "to": {"2025-01-02"}, "timezone": {"Europe/Moscow"}}
	params := statistics.ParsePeriod(query)
	require.Equal(t, statistics.PeriodParams{From: "2025-01-01", To: "2025-01-02", Timezone: "Europe/Moscow"}, params)
	require.NoError(t, params.Validate(testutils.SetupValidator()))
}

func TestResolvePeriodPresets(t *testing.T) {
	now := time.Date(2026, 12, 19, 22, 30, 0, 0, time.UTC)
	created := time.Date(2025, 3, 7, 23, 30, 0, 0, time.UTC)
	for period, want := range map[string]string{
		"7d": "2026-12-14", "30d": "2026-11-21", "year": "2026-01-01", "all": "2025-03-08",
	} {
		t.Run(period, func(t *testing.T) {
			params := statistics.PeriodParams{Period: period, Timezone: "Europe/Moscow"}
			from, to, err := params.Resolve(created, now)
			require.NoError(t, err)
			require.Equal(t, want+"T00:00:00+03:00", from.Format(time.RFC3339))
			require.True(t, to.Equal(now))
			require.Equal(t, "2026-12-20", to.Format(time.DateOnly))
		})
	}
}

func TestResolveCustomPeriod(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	params := statistics.PeriodParams{From: "2026-11-01", To: "2026-11-01", Timezone: "America/New_York"}
	from, to, err := params.Resolve(time.Time{}, now)
	require.NoError(t, err)
	require.Equal(t, "2026-11-01T00:00:00-04:00", from.Format(time.RFC3339))
	require.Equal(t, "2026-11-02T00:00:00-05:00", to.Format(time.RFC3339))

	params.To = "2026-12-20"
	_, to, err = params.Resolve(time.Time{}, now)
	require.NoError(t, err)
	require.True(t, to.Equal(now))
}

func TestInvalidPeriod(t *testing.T) {
	v := testutils.SetupValidator()
	for _, query := range []string{"period=week", "from=2025-01-01", "to=2025-01-01", "timezone=bad_zone", "from=2025-02-02&to=2025-02-01", "period=7d&from=2025-01-01&to=2025-01-01", "from=2100-01-01&to=2100-01-02"} {
		values, err := url.ParseQuery(query)
		require.NoError(t, err)
		require.Error(t, statistics.ParsePeriod(values).Validate(v), query)
	}
}
