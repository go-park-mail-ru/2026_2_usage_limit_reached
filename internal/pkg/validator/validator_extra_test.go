package validator_test

import (
	"strings"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/stretchr/testify/require"
)

func TestValidator_BioAndCategory(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	require.True(t, v.IsValidBio("О себе"))
	require.False(t, v.IsValidBio(""))
	require.False(t, v.IsValidBio("   "))
	require.False(t, v.IsValidBio(strings.Repeat("a", 1001)))
	require.True(t, v.IsValidBio(strings.Repeat("a", 1000)))
}

func TestValidator_Search(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	require.True(t, v.IsValidSearchQuery(""))
	require.True(t, v.IsValidSearchQuery("   "))
	require.True(t, v.IsValidSearchQuery("ab"))
	require.True(t, v.IsValidSearchQuery("  пост  "))
	require.True(t, v.IsValidSearchQuery(strings.Repeat("a", 64)))
	require.False(t, v.IsValidSearchQuery("a"))
	require.False(t, v.IsValidSearchQuery(strings.Repeat("a", 65)))
	require.Equal(t, 5, v.MaxSearchCategories())
}

func TestValidator_Statistics(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	require.True(t, v.IsValidStatisticsTimezone("UTC"))
	require.True(t, v.IsValidStatisticsTimezone("Europe/Moscow"))
	require.True(t, v.IsValidStatisticsTimezone(""))
	require.False(t, v.IsValidStatisticsTimezone("Nowhere/Invalid"))

	now := time.Date(2026, 12, 21, 22, 0, 0, 0, time.UTC)
	require.False(t, v.IsValidStatisticsPeriod("", "2026-12-20", "2026-12-21", "Nowhere/Invalid", now))
	require.False(t, v.IsValidStatisticsPeriod("", "not-a-date", "2026-12-21", "UTC", now))

	require.True(t, v.IsValidSubscriberSort("new"))
	require.True(t, v.IsValidSubscriberSort("tier_desc"))
	require.False(t, v.IsValidSubscriberSort("popular"))
}

func TestValidator_FeedAndPost(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	require.Equal(t, 20, v.DefaultFeedLimit())
	require.Equal(t, 50, v.MaxFeedLimit())

	require.True(t, v.IsValidPostTitle("Заголовок"))
	require.True(t, v.IsValidPostTitle(strings.Repeat("a", 255)))
	require.False(t, v.IsValidPostTitle(""))
	require.False(t, v.IsValidPostTitle("   "))
	require.False(t, v.IsValidPostTitle(strings.Repeat("a", 256)))

	require.True(t, v.IsValidPostBody("Текст"))
	require.False(t, v.IsValidPostBody(""))
	require.False(t, v.IsValidPostBody("   "))
	require.False(t, v.IsValidPostBody(strings.Repeat("a", 20001)))

	require.True(t, v.IsValidSanitizedPostBody("abc", "<p>abc</p>"))
	require.False(t, v.IsValidSanitizedPostBody("abc", strings.Repeat("a", 200001)))
	require.False(t, v.IsValidSanitizedPostBody("a", strings.Repeat("a", 11)))

	require.True(t, v.IsValidPostStatus("published"))
	require.True(t, v.IsValidPostStatus(" draft "))
	require.True(t, v.IsValidPostStatus("archived"))
	require.False(t, v.IsValidPostStatus("deleted"))
}

func TestValidator_Comment(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	require.True(t, v.IsValidCommentText("Комментарий"))
	require.True(t, v.IsValidCommentText(strings.Repeat("a", 4000)))
	require.False(t, v.IsValidCommentText(""))
	require.False(t, v.IsValidCommentText("   "))
	require.False(t, v.IsValidCommentText(strings.Repeat("a", 4001)))
	require.False(t, v.IsValidCommentText("bad\x00text"))
}

func TestValidator_Payment(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	validKey := "00000000-0000-4000-8000-000000000001"
	require.True(t, v.IsValidPaymentReqKey(validKey))
	require.True(t, v.IsValidPaymentReqKey(" "+validKey+" "))
	require.False(t, v.IsValidPaymentReqKey("not-a-uuid"))
	require.False(t, v.IsValidPaymentReqKey("00000000-0000-4000-8000-0000000000011"))

	require.True(t, v.IsValidPaymentAmountMinor(5))
	require.True(t, v.IsValidPaymentAmountMinor(1000))
	require.False(t, v.IsValidPaymentAmountMinor(4))

	require.True(t, v.IsValidPaymentCurrency("RUB"))
	require.False(t, v.IsValidPaymentCurrency("USD"))
	require.False(t, v.IsValidPaymentCurrency("unknown"))

	require.True(t, v.IsValidPaymentPurpose("donation"))
	require.True(t, v.IsValidPaymentPurpose(" subscription "))
	require.False(t, v.IsValidPaymentPurpose("other"))

	require.True(t, v.IsValidPaymentOrigin("manual"))
	require.True(t, v.IsValidPaymentOrigin(" auto_renewal "))
	require.False(t, v.IsValidPaymentOrigin("other"))

	require.True(t, v.IsValidDonationMessage("Привет"))
	require.True(t, v.IsValidDonationMessage(""))
	require.True(t, v.IsValidDonationMessage(strings.Repeat("a", 4999)))
	require.False(t, v.IsValidDonationMessage(strings.Repeat("a", 5000)))

	require.Equal(t, int64(5), v.MinPaymentAmountMinor())
}

func TestValidator_MediaAndSubscription(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()
	limits := v.MediaLimits()
	require.Equal(t, int64(25<<20), limits.MaxImageSize)
	require.Equal(t, int64(1<<30), limits.MaxVideoSize)
	require.Equal(t, int64(100<<20), limits.MaxAudioSize)
	require.Equal(t, int64(100<<20), limits.MaxFileSize)
	require.Equal(t, 255, limits.MaxFilenameLen)
	require.Equal(t, 20, limits.MaxPostAttachments)
	require.Equal(t, 20, limits.MaxPendingMedia)
	require.Equal(t, int64(1<<30), v.MaxMediaSize())

	require.True(t, v.IsValidSubscriptionTierName("Базовый"))
	require.False(t, v.IsValidSubscriptionTierName("ab"))
	require.False(t, v.IsValidSubscriptionTierName(strings.Repeat("a", 65)))
	require.True(t, v.IsValidSubscriptionTierDescription("Описание"))
	require.True(t, v.IsValidSubscriptionTierDescription(strings.Repeat("a", 1000)))
	require.False(t, v.IsValidSubscriptionTierDescription(strings.Repeat("a", 1001)))

	require.True(t, v.IsValidSubscriptionTierPriceMinor(100))
	require.True(t, v.IsValidSubscriptionTierPriceMinor(99999900))
	require.False(t, v.IsValidSubscriptionTierPriceMinor(99))
	require.False(t, v.IsValidSubscriptionTierPriceMinor(99999901))
	require.False(t, v.IsValidSubscriptionTierPriceMinor(150))

	require.True(t, v.IsValidSubscriptionTierStatus("open"))
	require.True(t, v.IsValidSubscriptionTierStatus(" archived "))
	require.False(t, v.IsValidSubscriptionTierStatus("closed"))

	require.True(t, v.IsValidSubscriptionAction("subscribe"))
	require.True(t, v.IsValidSubscriptionAction("upgrade"))
	require.False(t, v.IsValidSubscriptionAction("downgrade"))

	require.Equal(t, int64(100), v.MinSubscriptionTierPriceMinor())
}

func TestValidator_Payout(t *testing.T) {
	t.Parallel()

	v := testutils.SetupValidator()

	require.True(t, v.IsValidPayoutToken("abcdefgh.1234567"))
	require.False(t, v.IsValidPayoutToken("short.a"))
	require.False(t, v.IsValidPayoutToken(strings.Repeat("a.", 1025)))
	require.False(t, v.IsValidPayoutToken("1234567890.123456"))
	require.False(t, v.IsValidPayoutToken("abcdefghij123456"))
	require.False(t, v.IsValidPayoutToken("abcdefghij.12345!"))
	require.False(t, v.IsValidPayoutToken("abcdefghij.12345 "))
	require.True(t, v.IsValidPayoutToken("AbC_12.34-567890"))

	require.True(t, v.IsValidPayoutCardLast4("1234"))
	require.False(t, v.IsValidPayoutCardLast4("123"))
	require.False(t, v.IsValidPayoutCardLast4("12a4"))
	require.False(t, v.IsValidPayoutCardLast4(""))

	require.True(t, v.IsValidPayoutCardType("Visa"))
	require.True(t, v.IsValidPayoutCardType("Master Card"))
	require.True(t, v.IsValidPayoutCardType("American-Express"))
	require.False(t, v.IsValidPayoutCardType(""))
	require.False(t, v.IsValidPayoutCardType("   "))
	require.False(t, v.IsValidPayoutCardType(strings.Repeat("a", 33)))
	require.False(t, v.IsValidPayoutCardType("Visa1"))
	require.False(t, v.IsValidPayoutCardType("Visa/Plus"))

	require.True(t, v.IsValidPayoutAmount(500))
	require.False(t, v.IsValidPayoutAmount(0))
	require.False(t, v.IsValidPayoutAmount(-1))
}

func TestValidationConfig_ValidateBranches(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*validator.ValidationConfig)
		want   string
	}{
		{
			name:   "sanitized body cap lower than body limit",
			mutate: func(c *validator.ValidationConfig) { c.Post.MaxSanitizedBodyLen = c.Post.MaxBodyLen - 1 },
			want:   "post.max_sanitized_body_len",
		},
		{
			name:   "username min greater than max",
			mutate: func(c *validator.ValidationConfig) { c.Username.MinLen = c.Username.MaxLen + 1 },
			want:   "username.min_len",
		},
		{
			name:   "password min greater than max",
			mutate: func(c *validator.ValidationConfig) { c.Password.MinLen = c.Password.MaxLen + 1 },
			want:   "password.min_len",
		},
		{
			name:   "search min greater than max",
			mutate: func(c *validator.ValidationConfig) { c.Search.MinLen = c.Search.MaxLen + 1 },
			want:   "search.min_len",
		},
		{
			name:   "feed default greater than max",
			mutate: func(c *validator.ValidationConfig) { c.Feed.DefaultLimit = c.Feed.MaxLimit + 1 },
			want:   "feed.default_limit",
		},
		{
			name:   "empty category allowed",
			mutate: func(c *validator.ValidationConfig) { c.Category.Allowed = nil },
			want:   "category.allowed must not be empty",
		},
		{
			name:   "empty value in category allowed",
			mutate: func(c *validator.ValidationConfig) { c.Category.Allowed = []string{" "} },
			want:   "category.allowed must not contain empty values",
		},
		{
			name:   "category allowed too long",
			mutate: func(c *validator.ValidationConfig) { c.Category.Allowed = []string{strings.Repeat("a", 65)} },
			want:   "exceeds category.max_len",
		},
		{
			name:   "duplicate category allowed",
			mutate: func(c *validator.ValidationConfig) { c.Category.Allowed = []string{"A", " A "} },
			want:   "duplicate category",
		},
		{
			name:   "empty username allowed runes",
			mutate: func(c *validator.ValidationConfig) { c.Username.AllowedRunes = "" },
			want:   "username.allowed_runes must not be empty",
		},
		{
			name:   "invalid email regexp",
			mutate: func(c *validator.ValidationConfig) { c.Email.Regexp = "[" },
			want:   "invalid email.regexp",
		},
		{
			name:   "empty post allowed status",
			mutate: func(c *validator.ValidationConfig) { c.Post.AllowedPostStatus = nil },
			want:   "post.allowed_post_status must not be empty",
		},
		{
			name:   "empty payment allowed currency",
			mutate: func(c *validator.ValidationConfig) { c.Payment.AllowedCurrency = nil },
			want:   "payment.allowed_currency must not be empty",
		},
		{
			name:   "empty payment allowed purposes",
			mutate: func(c *validator.ValidationConfig) { c.Payment.AllowedPurposes = nil },
			want:   "payment.allowed_purposes must not be empty",
		},
		{
			name:   "empty payment allowed origins",
			mutate: func(c *validator.ValidationConfig) { c.Payment.AllowedOrigins = nil },
			want:   "payment.allowed_origins must not be empty",
		},
		{
			name:   "nonpositive tier price step",
			mutate: func(c *validator.ValidationConfig) { c.SubscriptionTier.PriceStepMinor = 0 },
			want:   "subscription_tier.price_step_minor",
		},
		{
			name:   "nonpositive tier min price",
			mutate: func(c *validator.ValidationConfig) { c.SubscriptionTier.MinPriceMinor = 0 },
			want:   "subscription_tier.min_price_minor",
		},
		{
			name:   "tier max price less than min",
			mutate: func(c *validator.ValidationConfig) { c.SubscriptionTier.MaxPriceMinor = c.SubscriptionTier.MinPriceMinor - 1 },
			want:   "subscription_tier.max_price_minor",
		},
		{
			name:   "tier min name greater than max",
			mutate: func(c *validator.ValidationConfig) { c.SubscriptionTier.MinNameLen = c.SubscriptionTier.MaxNameLen + 1 },
			want:   "subscription_tier.min_name_len",
		},
		{
			name:   "empty tier allowed statuses",
			mutate: func(c *validator.ValidationConfig) { c.SubscriptionTier.AllowedStatuses = nil },
			want:   "subscription_tier.allowed_statuses must not be empty",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			cfg := validator.DefaultConfig()
			tt.mutate(&cfg)
			err := cfg.Validate()
			require.Error(t, err)
			require.Contains(t, err.Error(), tt.want)
			_, newErr := validator.NewValidator(cfg)
			require.Error(t, newErr)
		})
	}
}
