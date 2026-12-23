package validator_test

import (
	"strings"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/validator"
	"github.com/stretchr/testify/require"
)

func TestValidator_IsValidEmail(t *testing.T) {
	v := testutils.SetupValidator()

	tests := []struct {
		name     string
		email    string
		expected bool
	}{
		{
			name:     "Valid email",
			email:    "test@mail.ru",
			expected: true,
		},
		{
			name:     "Email exceeds max length",
			email:    strings.Repeat("a", 250) + "@mail.ru",
			expected: false,
		},
		{
			name:     "Invalid regex email",
			email:    "invalid-email-format",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := v.IsValidEmail(tt.email)
			require.Equal(t, got, tt.expected)
		})
	}
}

func TestValidator_IsValidUsername(t *testing.T) {
	v := testutils.SetupValidator()

	tests := []struct {
		name     string
		username string
		expected bool
	}{
		{
			name:     "Valid username",
			username: "abc_12",
			expected: true,
		},
		{
			name:     "Empty or whitespace only",
			username: "   ",
			expected: false,
		},
		{
			name:     "Too short",
			username: "ab",
			expected: false,
		},
		{
			name:     "Too long",
			username: "abc_12abc_12abc_12abc_12abc_12abc_12abc_12abc_12",
			expected: false,
		},
		{
			name:     "Disallowed rune",
			username: "abc$12",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := v.IsValidUsername(tt.username)
			require.Equal(t, tt.expected, got, "IsValidUsername(%q) = %v, expected %v", tt.username, got, tt.expected)
		})
	}
}

func TestValidator_IsValidNickname(t *testing.T) {
	v := testutils.SetupValidator()

	tests := []struct {
		name     string
		nickname string
		expected bool
	}{
		{
			name:     "Valid nickname",
			nickname: "Nick_Name",
			expected: true,
		},
		{
			name:     "Empty nickname",
			nickname: "",
			expected: false,
		},
		{
			name:     "Whitespace only nickname",
			nickname: "   ",
			expected: false,
		},
		{
			name:     "Too long nickname",
			nickname: strings.Repeat("n", 65),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := v.IsValidNickname(tt.nickname)
			require.Equal(t, tt.expected, got, "IsValidNickname(%q) = %v, expected %v", tt.nickname, got, tt.expected)
		})
	}
}

func TestValidator_IsValidPassword(t *testing.T) {
	v := testutils.SetupValidator()

	tests := []struct {
		name     string
		password string
		expected bool
	}{
		{
			name:     "Valid password",
			password: "secret_pass",
			expected: true,
		},
		{
			name:     "Too short",
			password: "12345",
			expected: false,
		},
		{
			name:     "Too long",
			password: strings.Repeat("p", 73),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := v.IsValidPassword(tt.password)
			require.Equal(t, tt.expected, got, "IsValidPassword(%q) = %v, expected %v", tt.password, got, tt.expected)
		})
	}
}

func TestValidator_IsAllowedCategory(t *testing.T) {
	v := testutils.SetupValidator()

	allowed := []string{
		"Бизнес", "Игры", "Искусство", "Кино", "Книги", "Музыка",
		"Образ жизни", "Образование", "Рукоделие", "Спорт", "Технологии",
		"Юмор", "Другое",
	}
	for _, category := range allowed {
		require.True(t, v.IsAllowedCategory(category), "expected %q to be allowed", category)
		require.True(t, v.IsAllowedCategory(" "+category+" "), "expected %q to be allowed after trim", category)
	}

	for _, category := range []string{"", "Творчество", "Программирование", "бизнес", "Путешествия"} {
		require.False(t, v.IsAllowedCategory(category), "expected %q to be rejected", category)
	}
}

func TestValidator_IsValidCategory(t *testing.T) {
	v := testutils.SetupValidator()

	tests := []struct {
		name     string
		category string
		expected bool
	}{
		{name: "Valid category", category: "Cars", expected: true},
		{name: "Empty category", category: "", expected: false},
		{name: "Whitespace only category", category: "   ", expected: false},
		{name: "Too long category", category: strings.Repeat("c", 65), expected: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := v.IsValidCategory(tt.category)
			require.Equal(t, tt.expected, got, "IsValidCategory(%q) = %v, expected %v", tt.category, got, tt.expected)
		})
	}
}

func TestValidator_WebhookRules(t *testing.T) {
	cfg := validator.DefaultConfig()
	cfg.Webhook.MaxPaymentIDLen = 4
	cfg.Webhook.AllowedTypes = map[string]bool{"custom": true}
	cfg.Webhook.AllowedEvents = map[string]bool{"custom.event": true}
	v, err := validator.NewValidator(cfg)
	require.NoError(t, err)
	for _, tt := range []struct {
		name  string
		check func(string) bool
		input string
		want  bool
	}{
		{"configured type", v.IsValidWebhookType, "custom", true},
		{"unconfigured type", v.IsValidWebhookType, "notification", false},
		{"configured event", v.IsValidWebhookEvent, "custom.event", true},
		{"unconfigured event", v.IsValidWebhookEvent, "payment.succeeded", false},
		{"id at limit", v.IsValidWebhookPaymentID, "abcd", true},
		{"id over limit", v.IsValidWebhookPaymentID, "abcde", false},
		{"empty id", v.IsValidWebhookPaymentID, "", false},
		{"whitespace id", v.IsValidWebhookPaymentID, " ", false},
		{"path id", v.IsValidWebhookPaymentID, "a/b", false},
		{"backslash id", v.IsValidWebhookPaymentID, `a\b`, false},
		{"query id", v.IsValidWebhookPaymentID, "a?b", false},
		{"fragment id", v.IsValidWebhookPaymentID, "a#b", false},
	} {
		t.Run(tt.name, func(t *testing.T) { require.Equal(t, tt.want, tt.check(tt.input)) })
	}
}

func TestValidationConfig_WebhookRules(t *testing.T) {
	for _, tt := range []struct {
		name   string
		mutate func(*validator.ValidationConfig)
	}{
		{"nonpositive id limit", func(c *validator.ValidationConfig) { c.Webhook.MaxPaymentIDLen = 0 }},
		{"empty types", func(c *validator.ValidationConfig) { c.Webhook.AllowedTypes = nil }},
		{"empty events", func(c *validator.ValidationConfig) { c.Webhook.AllowedEvents = nil }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validator.DefaultConfig()
			tt.mutate(&cfg)
			_, err := validator.NewValidator(cfg)
			require.Error(t, err)
		})
	}
}

func TestValidator_StatisticsRules(t *testing.T) {
	cfg := validator.DefaultConfig()
	cfg.Statistics.AllowedPeriods = map[string]bool{"7d": true}
	cfg.Statistics.AllowedPostSorts = map[string]bool{"views_asc": true}

	v, err := validator.NewValidator(cfg)
	require.NoError(t, err)
	now := time.Date(2026, 12, 21, 22, 0, 0, 0, time.UTC)
	require.True(t, v.IsValidStatisticsPeriod("7d", "", "", "UTC", now))
	require.False(t, v.IsValidStatisticsPeriod("30d", "", "", "UTC", now))
	require.True(t, v.IsValidPostStatisticsSort("views_asc"))
	require.False(t, v.IsValidPostStatisticsSort("new"))

	require.True(t, v.IsValidStatisticsPeriod("", "2026-12-22", "2026-12-22", "Europe/Moscow", now))
	require.False(t, v.IsValidStatisticsPeriod("", "2026-12-22", "2026-12-22", "UTC", now))
	require.False(t, v.IsValidStatisticsPeriod("7d", "2026-12-20", "2026-12-21", "UTC", now))
}

func TestValidationConfig_EmptyStatisticsRules(t *testing.T) {
	cfg := validator.DefaultConfig()
	cfg.Statistics = validator.StatisticsRules{}
	err := cfg.Validate()
	require.ErrorContains(t, err, "statistics.allowed_periods")
	require.ErrorContains(t, err, "statistics.allowed_post_sorts")
}
