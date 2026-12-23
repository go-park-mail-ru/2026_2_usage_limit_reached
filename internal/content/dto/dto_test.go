package dto

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/content/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/statistics"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

var (
	dtoTestTime   = time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)
	dtoTestPostID = uuid.MustParse("00000000-0000-4000-8000-000000000101")
	dtoTestUserID = uuid.MustParse("00000000-0000-4000-8000-000000000001")
)

func TestOptional_UnmarshalJSON(t *testing.T) {
	t.Parallel()

	type payload struct {
		Value Optional[string] `json:"value"`
	}

	var withValue payload
	require.NoError(t, json.Unmarshal([]byte(`{"value":"hello"}`), &withValue))
	require.True(t, withValue.Value.Set)
	require.NotNil(t, withValue.Value.Value)
	require.Equal(t, "hello", *withValue.Value.Value)

	var withNull payload
	require.NoError(t, json.Unmarshal([]byte(`{"value":null}`), &withNull))
	require.True(t, withNull.Value.Set)
	require.Nil(t, withNull.Value.Value)

	var absent payload
	require.NoError(t, json.Unmarshal([]byte(`{}`), &absent))
	require.False(t, absent.Value.Set)
	require.Nil(t, absent.Value.Value)

	var invalid payload
	err := json.Unmarshal([]byte(`{"value":123}`), &invalid)
	require.Error(t, err)
	require.True(t, invalid.Value.Set)
}

func TestPostRequest_Validate(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	validStage := func(offset time.Duration) AccessStageRequest {
		startsAt := dtoTestTime.Add(offset)
		return AccessStageRequest{StartsAt: &startsAt}
	}
	tooManyStages := make([]AccessStageRequest, MaxAccessStages+1)
	for i := range tooManyStages {
		tooManyStages[i] = validStage(time.Duration(i) * time.Hour)
	}
	nilUUID := uuid.Nil
	tierID := uuid.New()

	tests := []struct {
		name    string
		req     PostRequest
		wantErr bool
		errText string
	}{
		{name: "minimal valid", req: PostRequest{Title: "Заголовок", Body: "Текст", Status: "published"}},
		{
			name: "all valid",
			req: PostRequest{
				Title: "Заголовок", Body: "Текст", Status: "draft",
				CoverID:           Optional[uuid.UUID]{Set: true, Value: &tierID},
				MinTierID:         Optional[uuid.UUID]{Set: true, Value: &tierID},
				AccessSchedule:    Optional[[]AccessStageRequest]{Set: true, Value: &[]AccessStageRequest{validStage(0), validStage(time.Hour)}},
				PublicationEndsAt: Optional[time.Time]{Set: true, Value: &dtoTestTime},
			},
		},
		{
			name:    "empty title",
			req:     PostRequest{Title: " ", Body: "Текст", Status: "published"},
			errText: "invalid title",
			wantErr: true,
		},
		{
			name:    "empty body",
			req:     PostRequest{Title: "Заголовок", Body: "", Status: "published"},
			errText: "invalid body",
			wantErr: true,
		},
		{
			name:    "invalid status",
			req:     PostRequest{Title: "Заголовок", Body: "Текст", Status: "unknown"},
			errText: "invalid status",
			wantErr: true,
		},
		{
			name: "nil cover id",
			req: PostRequest{Title: "Заголовок", Body: "Текст", Status: "published",
				CoverID: Optional[uuid.UUID]{Set: true, Value: &nilUUID}},
			errText: "cover_id must not be empty",
			wantErr: true,
		},
		{
			name: "nil min tier id",
			req: PostRequest{Title: "Заголовок", Body: "Текст", Status: "published",
				MinTierID: Optional[uuid.UUID]{Set: true, Value: &nilUUID}},
			errText: "min_tier_id must not be empty",
			wantErr: true,
		},
		{
			name: "too many access stages",
			req: PostRequest{Title: "Заголовок", Body: "Текст", Status: "published",
				AccessSchedule: Optional[[]AccessStageRequest]{Set: true, Value: &tooManyStages}},
			errText: "too many stages",
			wantErr: true,
		},
		{
			name: "stage without starts_at",
			req: PostRequest{Title: "Заголовок", Body: "Текст", Status: "published",
				AccessSchedule: Optional[[]AccessStageRequest]{Set: true, Value: &[]AccessStageRequest{{}}}},
			errText: "starts_at is required",
			wantErr: true,
		},
		{
			name: "stage with nil min tier id",
			req: PostRequest{Title: "Заголовок", Body: "Текст", Status: "published",
				AccessSchedule: Optional[[]AccessStageRequest]{Set: true, Value: &[]AccessStageRequest{
					{StartsAt: &dtoTestTime, MinTierID: &nilUUID},
				}}},
			errText: "access_schedule.min_tier_id must not be empty",
			wantErr: true,
		},
		{
			name: "duplicate stage starts_at",
			req: PostRequest{Title: "Заголовок", Body: "Текст", Status: "published",
				AccessSchedule: Optional[[]AccessStageRequest]{Set: true, Value: &[]AccessStageRequest{validStage(0), validStage(0)}}},
			errText: "duplicate starts_at",
			wantErr: true,
		},
		{
			name: "empty schedule ignored without set flag",
			req: PostRequest{Title: "Заголовок", Body: "Текст", Status: "published",
				AccessSchedule: Optional[[]AccessStageRequest]{Value: &[]AccessStageRequest{{}}}},
		},
		{
			name: "nil schedule ignored",
			req: PostRequest{Title: "Заголовок", Body: "Текст", Status: "published",
				AccessSchedule: Optional[[]AccessStageRequest]{Set: true}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.req.Validate(v)
			if tt.wantErr {
				require.Error(t, err)
				require.ErrorIs(t, err, validator.ErrValidation)
				require.Contains(t, err.Error(), tt.errText)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestAttachmentFilter_IsValid(t *testing.T) {
	t.Parallel()

	for _, f := range []AttachmentFilter{
		AttachmentFilterAny, AttachmentFilterVideo, AttachmentFilterImage, AttachmentFilterAudio, AttachmentFilterFile,
	} {
		require.True(t, f.IsValid(), f)
	}
	for _, f := range []AttachmentFilter{"", "unknown", "Image", "text"} {
		require.False(t, f.IsValid(), f)
	}
}

func TestFeedFilters_Validate(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	require.NoError(t, FeedFilters{}.Validate(v))
	require.NoError(t, FeedFilters{Query: "пост", AttachmentType: AttachmentFilterImage, AccessibleOnly: true}.Validate(v))
	require.ErrorIs(t, FeedFilters{Query: "a"}.Validate(v), validator.ErrValidation)
	require.ErrorIs(t, FeedFilters{Query: strings.Repeat("a", 65)}.Validate(v), validator.ErrValidation)
}

func TestPostStatisticsParams_Validate(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	validPeriod := statistics.PeriodParams{Period: "7d", Timezone: "UTC"}

	tests := []struct {
		name    string
		params  PostStatisticsParams
		wantErr bool
		errText string
	}{
		{
			name:   "valid",
			params: PostStatisticsParams{PeriodParams: validPeriod, Sort: PostStatisticsSortNew},
		},
		{
			name:   "valid custom period with query and sort",
			params: PostStatisticsParams{
				PeriodParams: statistics.PeriodParams{From: "2026-12-01", To: "2026-12-21", Timezone: "UTC"},
				Sort:         PostStatisticsSortLikesAsc,
				Query:        "пост",
			},
		},
		{
			name:    "invalid sort",
			params:  PostStatisticsParams{PeriodParams: validPeriod, Sort: "unknown"},
			wantErr: true, errText: "invalid post statistics sort",
		},
		{
			name:    "invalid query",
			params:  PostStatisticsParams{PeriodParams: validPeriod, Sort: PostStatisticsSortOld, Query: "a"},
			wantErr: true, errText: "invalid search query",
		},
		{
			name: "invalid period and sort",
			params: PostStatisticsParams{
				PeriodParams: statistics.PeriodParams{Period: "bad", Timezone: "UTC"},
				Sort:         "bad",
			},
			wantErr: true, errText: "invalid post statistics sort",
		},
		{
			name: "invalid timezone",
			params: PostStatisticsParams{
				PeriodParams: statistics.PeriodParams{Period: "7d", Timezone: "Nowhere/Invalid"},
				Sort:         PostStatisticsSortViewsDesc,
			},
			wantErr: true, errText: "invalid statistics timezone",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.params.Validate(v)
			if tt.wantErr {
				require.Error(t, err)
				require.ErrorIs(t, err, validator.ErrValidation)
				require.Contains(t, err.Error(), tt.errText)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestToCommentResponse(t *testing.T) {
	t.Parallel()

	commentID, parentID := uuid.New(), uuid.New()
	createdAt := dtoTestTime
	updatedAt := createdAt.Add(time.Minute)
	comment := &models.Comment{
		ID:        commentID,
		PostID:    dtoTestPostID,
		UserID:    dtoTestUserID,
		ParentID:  &parentID,
		Text:      "Текст",
		CreatedAt: createdAt,
		UpdatedAt: updatedAt,
	}

	got := ToCommentResponse(comment)
	require.Equal(t, commentID, got.ID)
	require.Equal(t, dtoTestPostID, got.PostID)
	require.Equal(t, dtoTestUserID, got.UserID)
	require.Equal(t, &parentID, got.ParentID)
	require.Equal(t, "Текст", got.Text)
	require.Equal(t, createdAt, got.CreatedAt)
	require.Equal(t, updatedAt, got.UpdatedAt)
}
