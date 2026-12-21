package validator

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	paymentprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider"
	payoutprovider "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payout_provider"
	"github.com/google/uuid"
	"golang.org/x/text/currency"
)

var (
	ErrValidation = errors.New("validation error")
)

const (
	defaultUsernameAllowedRunes = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_"
	postPublishedStatus         = "published"
	postDraftStatus             = "draft"
	postArchivedStatus          = "archived"

	subscriberSortNew      = "new"
	subscriberSortOld      = "old"
	subscriberSortTierAsc  = "tier_asc"
	subscriberSortTierDesc = "tier_desc"

	postStatisticsSortNew             = "new"
	postStatisticsSortOld             = "old"
	postStatisticsSortDonationsDesc   = "donations_desc"
	postStatisticsSortDonationsAsc    = "donations_asc"
	postStatisticsSortSubscribersDesc = "subscribers_desc"
	postStatisticsSortSubscribersAsc  = "subscribers_asc"
	postStatisticsSortViewsDesc       = "views_desc"
	postStatisticsSortViewsAsc        = "views_asc"
	postStatisticsSortLikesDesc       = "likes_desc"
	postStatisticsSortLikesAsc        = "likes_asc"

	subscriptionStatusOpen      = "open"
	subscriptionsStatusArchived = "archived"
	subscriptionActionSubscribe = "subscribe"
	subscriptionActionUpgrade   = "upgrade"
)

type UsernameRules struct {
	MinLen       int    `mapstructure:"min_len"`
	MaxLen       int    `mapstructure:"max_len"`
	AllowedRunes string `mapstructure:"allowed_runes"`
}

type NicknameRules struct {
	MaxLen int `mapstructure:"max_len"`
}

type BioRules struct {
	MaxLen int `mapstructure:"max_len"`
}

type CategoryRules struct {
	MaxLen  int      `mapstructure:"max_len"`
	Allowed []string `mapstructure:"allowed"`
}

type SearchRules struct {
	MinLen        int `mapstructure:"min_len"`
	MaxLen        int `mapstructure:"max_len"`
	MaxCategories int `mapstructure:"max_categories"`
}

type StatisticsRules struct {
	AllowedSubscriberSorts map[string]bool `mapstructure:"allowed_subscriber_sorts"`
	AllowedPeriods         map[string]bool `mapstructure:"allowed_periods"`
	AllowedPostSorts       map[string]bool `mapstructure:"allowed_post_sorts"`
}

type FeedRules struct {
	DefaultLimit int `mapstructure:"default_limit"`
	MaxLimit     int `mapstructure:"max_limit"`
}

type PasswordRules struct {
	MinLen int `mapstructure:"min_len"`
	MaxLen int `mapstructure:"max_len"`
}

type EmailRules struct {
	MaxLen int    `mapstructure:"max_len"`
	Regexp string `mapstructure:"regexp"`
}

type PostRules struct {
	MaxTitleLen          int             `mapstructure:"max_title_len"`
	MaxBodyLen           int             `mapstructure:"max_body_len"`
	MaxSanitizedBodyLen  int             `mapstructure:"max_sanitized_body_len"`
	MaxSanitizeExpansion int             `mapstructure:"max_sanitize_expansion"`
	AllowedPostStatus    map[string]bool `mapstructure:"allowed_post_status"`
}

type CommentRules struct {
	MaxTextLen int `mapstructure:"max_text_len"`
}

type MediaRules struct {
	MaxImageSize       int64 `mapstructure:"max_image_size"`
	MaxVideoSize       int64 `mapstructure:"max_video_size"`
	MaxAudioSize       int64 `mapstructure:"max_audio_size"`
	MaxFileSize        int64 `mapstructure:"max_file_size"`
	MaxFilenameLen     int   `mapstructure:"max_filename_len"`
	MaxPostAttachments int   `mapstructure:"max_post_attachments"`
	MaxPendingMedia    int   `mapstructure:"max_pending_media"`
}

type PaymentRules struct {
	RequestKeyLen   int                    `mapstructure:"request_key_len"`
	MinAmountMinor  int                    `mapstructure:"min_amount_minor"`
	AllowedCurrency map[currency.Unit]bool `mapstructure:"allowed_currency"`
	AllowedPurposes map[string]bool        `mapstructure:"allowed_purposes"`
	AllowedOrigins  map[string]bool        `mapstructure:"allowed_origins"`
}

type PayoutRules struct {
	MaxTokenLen    int `mapstructure:"max_token_len"`
	MaxCardTypeLen int `mapstructure:"max_card_type_len"`
}

type WebhookRules struct {
	MaxPaymentIDLen int             `mapstructure:"max_payment_id_len"`
	AllowedTypes    map[string]bool `mapstructure:"allowed_types"`
	AllowedEvents   map[string]bool `mapstructure:"allowed_events"`
}

type DonationRules struct {
	MaxMessageLen int `mapstructure:"max_message_len"`
}

type SubscriptionTierRules struct {
	MinNameLen        int             `mapstructure:"min_name_len"`
	MaxNameLen        int             `mapstructure:"max_name_len"`
	MaxDescriptionLen int             `mapstructure:"max_description_len"`
	MinPriceMinor     int64           `mapstructure:"min_price_minor"`
	MaxPriceMinor     int64           `mapstructure:"max_price_minor"`
	PriceStepMinor    int64           `mapstructure:"price_step_minor"`
	AllowedStatuses   map[string]bool `mapstructure:"allowed_statuses"`
}

type ValidationConfig struct {
	Payout           PayoutRules           `mapstructure:"payout"`
	Webhook          WebhookRules          `mapstructure:"webhook"`
	Username         UsernameRules         `mapstructure:"username"`
	Nickname         NicknameRules         `mapstructure:"nickname"`
	Bio              BioRules              `mapstructure:"bio"`
	Category         CategoryRules         `mapstructure:"category"`
	Password         PasswordRules         `mapstructure:"password"`
	Email            EmailRules            `mapstructure:"email"`
	Post             PostRules             `mapstructure:"post"`
	Comment          CommentRules          `mapstructure:"comment"`
	Media            MediaRules            `mapstructure:"media"`
	Payment          PaymentRules          `mapstructure:"payment"`
	Donation         DonationRules         `mapstructure:"donation"`
	Search           SearchRules           `mapstructure:"search"`
	Statistics       StatisticsRules       `mapstructure:"statistics"`
	Feed             FeedRules             `mapstructure:"feed"`
	SubscriptionTier SubscriptionTierRules `mapstructure:"subscription_tier"`
}

func DefaultConfig() ValidationConfig {
	return ValidationConfig{
		Payout: PayoutRules{MaxTokenLen: 2048, MaxCardTypeLen: 32},
		Webhook: WebhookRules{
			MaxPaymentIDLen: 64,
			AllowedTypes:    map[string]bool{"notification": true},
			AllowedEvents:   map[string]bool{paymentprovider.WebhookPaymentSucceeded: true, paymentprovider.WebhookPaymentCanceled: true},
		},
		Username: UsernameRules{
			MinLen:       3,
			MaxLen:       32,
			AllowedRunes: defaultUsernameAllowedRunes,
		},
		Nickname: NicknameRules{MaxLen: 64},
		Bio:      BioRules{MaxLen: 1000},
		Category: CategoryRules{
			MaxLen: 64,
			Allowed: []string{
				"Бизнес", "Игры", "Искусство", "Кино", "Книги", "Музыка",
				"Образ жизни", "Образование", "Рукоделие", "Спорт", "Технологии",
				"Юмор", "Другое",
			},
		},
		Password: PasswordRules{MinLen: 8, MaxLen: 72},
		Email: EmailRules{
			MaxLen: 254,
			Regexp: `^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`,
		},
		Post: PostRules{
			MaxTitleLen:          255,
			MaxBodyLen:           20000,
			MaxSanitizedBodyLen:  200000,
			MaxSanitizeExpansion: 10,
			AllowedPostStatus:    map[string]bool{postPublishedStatus: true, postDraftStatus: true, postArchivedStatus: true},
		},
		Comment: CommentRules{MaxTextLen: 4000},
		Media: MediaRules{
			MaxImageSize:       25 << 20,
			MaxVideoSize:       1 << 30,
			MaxAudioSize:       100 << 20,
			MaxFileSize:        100 << 20,
			MaxFilenameLen:     255,
			MaxPostAttachments: 20,
			MaxPendingMedia:    20,
		},
		Payment: PaymentRules{
			RequestKeyLen:   36,
			MinAmountMinor:  5,
			AllowedCurrency: map[currency.Unit]bool{currency.RUB: true},
			AllowedPurposes: map[string]bool{"donation": true, "subscription": true},
			AllowedOrigins:  map[string]bool{"manual": true, "auto_renewal": true},
		},
		Donation: DonationRules{
			MaxMessageLen: 5000,
		},
		Search: SearchRules{
			MinLen:        2,
			MaxLen:        64,
			MaxCategories: 5,
		},
		Statistics: StatisticsRules{
			AllowedSubscriberSorts: map[string]bool{
				subscriberSortNew: true, subscriberSortOld: true,
				subscriberSortTierAsc: true, subscriberSortTierDesc: true,
			},
			AllowedPeriods: map[string]bool{"7d": true, "30d": true, "year": true, "all": true},
			AllowedPostSorts: map[string]bool{
				postStatisticsSortNew:             true,
				postStatisticsSortOld:             true,
				postStatisticsSortDonationsDesc:   true,
				postStatisticsSortDonationsAsc:    true,
				postStatisticsSortSubscribersDesc: true,
				postStatisticsSortSubscribersAsc:  true,
				postStatisticsSortViewsDesc:       true,
				postStatisticsSortViewsAsc:        true,
				postStatisticsSortLikesDesc:       true,
				postStatisticsSortLikesAsc:        true,
			},
		},
		Feed: FeedRules{
			DefaultLimit: 20,
			MaxLimit:     50,
		},
		SubscriptionTier: SubscriptionTierRules{
			MinNameLen:        3,
			MaxNameLen:        64,
			MaxDescriptionLen: 1000,
			MinPriceMinor:     100,
			MaxPriceMinor:     99999900,
			PriceStepMinor:    100,
			AllowedStatuses:   map[string]bool{subscriptionStatusOpen: true, subscriptionsStatusArchived: true},
		},
	}
}

func (c ValidationConfig) Validate() error {
	var errs []error

	positive := []struct {
		name  string
		value int64
	}{
		{"payout.max_token_len", int64(c.Payout.MaxTokenLen)},
		{"payout.max_card_type_len", int64(c.Payout.MaxCardTypeLen)},
		{"webhook.max_payment_id_len", int64(c.Webhook.MaxPaymentIDLen)},
		{"username.min_len", int64(c.Username.MinLen)},
		{"username.max_len", int64(c.Username.MaxLen)},
		{"nickname.max_len", int64(c.Nickname.MaxLen)},
		{"bio.max_len", int64(c.Bio.MaxLen)},
		{"category.max_len", int64(c.Category.MaxLen)},
		{"password.min_len", int64(c.Password.MinLen)},
		{"password.max_len", int64(c.Password.MaxLen)},
		{"email.max_len", int64(c.Email.MaxLen)},
		{"post.max_title_len", int64(c.Post.MaxTitleLen)},
		{"post.max_body_len", int64(c.Post.MaxBodyLen)},
		{"comment.max_text_len", int64(c.Comment.MaxTextLen)},
		{"post.max_sanitized_body_len", int64(c.Post.MaxSanitizedBodyLen)},
		{"post.max_sanitize_expansion", int64(c.Post.MaxSanitizeExpansion)},
		{"payment.request_key_len", int64(c.Payment.RequestKeyLen)},
		{"payment.min_amount_minor", int64(c.Payment.MinAmountMinor)},
		{"donation.max_message_len", int64(c.Donation.MaxMessageLen)},
		{"media.max_image_size", c.Media.MaxImageSize},
		{"media.max_video_size", c.Media.MaxVideoSize},
		{"media.max_audio_size", c.Media.MaxAudioSize},
		{"media.max_file_size", c.Media.MaxFileSize},
		{"media.max_filename_len", int64(c.Media.MaxFilenameLen)},
		{"media.max_post_attachments", int64(c.Media.MaxPostAttachments)},
		{"media.max_pending_media", int64(c.Media.MaxPendingMedia)},
		{"search.min_len", int64(c.Search.MinLen)},
		{"search.max_len", int64(c.Search.MaxLen)},
		{"search.max_categories", int64(c.Search.MaxCategories)},
		{"feed.default_limit", int64(c.Feed.DefaultLimit)},
		{"feed.max_limit", int64(c.Feed.MaxLimit)},
		{"subscription_tier.min_name_len", int64(c.SubscriptionTier.MinNameLen)},
		{"subscription_tier.max_name_len", int64(c.SubscriptionTier.MaxNameLen)},
		{"subscription_tier.max_description_len", int64(c.SubscriptionTier.MaxDescriptionLen)},
	}
	for _, p := range positive {
		if p.value <= 0 {
			errs = append(errs, fmt.Errorf("validator: %s must be positive, got %d", p.name, p.value))
		}
	}

	// Потолок после санитайзинга не может быть меньше лимита на вход, иначе допустимый пост не пройдет проверку
	if c.Post.MaxSanitizedBodyLen < c.Post.MaxBodyLen {
		errs = append(errs, fmt.Errorf("validator: post.max_sanitized_body_len (%d) < post.max_body_len (%d)", c.Post.MaxSanitizedBodyLen, c.Post.MaxBodyLen))
	}

	if c.Username.MinLen > c.Username.MaxLen {
		errs = append(errs, fmt.Errorf("validator: username.min_len (%d) > username.max_len (%d)", c.Username.MinLen, c.Username.MaxLen))
	}
	if c.Password.MinLen > c.Password.MaxLen {
		errs = append(errs, fmt.Errorf("validator: password.min_len (%d) > password.max_len (%d)", c.Password.MinLen, c.Password.MaxLen))
	}
	if c.Search.MinLen > c.Search.MaxLen {
		errs = append(errs, fmt.Errorf("validator: search.min_len (%d) > search.max_len (%d)", c.Search.MinLen, c.Search.MaxLen))
	}
	if c.Feed.DefaultLimit > c.Feed.MaxLimit {
		errs = append(errs, fmt.Errorf("validator: feed.default_limit (%d) > feed.max_limit (%d)", c.Feed.DefaultLimit, c.Feed.MaxLimit))
	}
	if len(c.Category.Allowed) == 0 {
		errs = append(errs, errors.New("validator: category.allowed must not be empty"))
	}

	allowedCategories := make(map[string]struct{}, len(c.Category.Allowed))
	for _, category := range c.Category.Allowed {
		name := strings.TrimSpace(category)
		if name == "" {
			errs = append(errs, errors.New("validator: category.allowed must not contain empty values"))
			continue
		}

		if utf8.RuneCountInString(name) > c.Category.MaxLen {
			errs = append(errs, fmt.Errorf("validator: category %q exceeds category.max_len", name))
		}

		if _, ok := allowedCategories[name]; ok {
			errs = append(errs, fmt.Errorf("validator: duplicate category %q in category.allowed", name))
		}
		allowedCategories[name] = struct{}{}
	}

	if c.Username.AllowedRunes == "" {
		errs = append(errs, errors.New("validator: username.allowed_runes must not be empty"))
	}
	if _, err := regexp.Compile(c.Email.Regexp); err != nil {
		errs = append(errs, fmt.Errorf("validator: invalid email.regexp: %w", err))
	}
	if len(c.Post.AllowedPostStatus) == 0 {
		errs = append(errs, errors.New("validator: post.allowed_post_status must not be empty"))
	}
	if len(c.Statistics.AllowedPeriods) == 0 {
		errs = append(errs, errors.New("validator: statistics.allowed_periods must not be empty"))
	}
	if len(c.Statistics.AllowedSubscriberSorts) == 0 {
		errs = append(errs, errors.New("validator: statistics.allowed_subscriber_sorts must not be empty"))
	}
	if len(c.Statistics.AllowedPostSorts) == 0 {
		errs = append(errs, errors.New("validator: statistics.allowed_post_sorts must not be empty"))
	}
	if len(c.Payment.AllowedCurrency) == 0 {
		errs = append(errs, errors.New("validator: payment.allowed_currency must not be empty"))
	}
	if len(c.Payment.AllowedPurposes) == 0 {
		errs = append(errs, errors.New("validator: payment.allowed_purposes must not be empty"))
	}
	if len(c.Payment.AllowedOrigins) == 0 {
		errs = append(errs, errors.New("validator: payment.allowed_origins must not be empty"))
	}
	if c.SubscriptionTier.PriceStepMinor <= 0 {
		errs = append(errs, fmt.Errorf("validator: subscription_tier.price_step_minor must be positive, got %d", c.SubscriptionTier.PriceStepMinor))
	}
	if c.SubscriptionTier.MinPriceMinor <= 0 {
		errs = append(errs, fmt.Errorf("validator: subscription_tier.min_price_minor must be positive, got %d", c.SubscriptionTier.MinPriceMinor))
	}
	if c.SubscriptionTier.MaxPriceMinor < c.SubscriptionTier.MinPriceMinor {
		errs = append(errs, fmt.Errorf("validator: subscription_tier.max_price_minor (%d) < subscription_tier.min_price_minor (%d)", c.SubscriptionTier.MaxPriceMinor, c.SubscriptionTier.MinPriceMinor))
	}
	if c.SubscriptionTier.MinNameLen > c.SubscriptionTier.MaxNameLen {
		errs = append(errs, fmt.Errorf("validator: subscription_tier.min_name_len (%d) > subscription_tier.max_name_len (%d)", c.SubscriptionTier.MinNameLen, c.SubscriptionTier.MaxNameLen))
	}
	if len(c.SubscriptionTier.AllowedStatuses) == 0 {
		errs = append(errs, errors.New("validator: subscription_tier.allowed_statuses must not be empty"))
	}

	if len(c.Webhook.AllowedTypes) == 0 {
		errs = append(errs, errors.New("validator: webhook.allowed_types must not be empty"))
	}
	if len(c.Webhook.AllowedEvents) == 0 {
		errs = append(errs, errors.New("validator: webhook.allowed_events must not be empty"))
	}

	return errors.Join(errs...)
}

type Validator struct {
	cfg               ValidationConfig
	emailRegexp       *regexp.Regexp
	allowedRunes      map[rune]struct{}
	allowedCategories map[string]struct{}
}

func NewValidator(valCfg ValidationConfig) (*Validator, error) {
	if err := valCfg.Validate(); err != nil {
		return nil, err
	}

	emailRegexp := regexp.MustCompile(valCfg.Email.Regexp)

	allowedRunes := make(map[rune]struct{}, len(valCfg.Username.AllowedRunes))
	for _, r := range valCfg.Username.AllowedRunes {
		allowedRunes[r] = struct{}{}
	}

	allowedCategories := make(map[string]struct{}, len(valCfg.Category.Allowed))
	for _, category := range valCfg.Category.Allowed {
		allowedCategories[strings.TrimSpace(category)] = struct{}{}
	}

	return &Validator{
		cfg:               valCfg,
		emailRegexp:       emailRegexp,
		allowedRunes:      allowedRunes,
		allowedCategories: allowedCategories,
	}, nil
}

func (v Validator) IsValidEmail(email string) bool {
	if len(email) > v.cfg.Email.MaxLen {
		return false
	}
	return v.emailRegexp.MatchString(email)
}

func (v Validator) IsValidUsername(username string) bool {
	if strings.TrimSpace(username) == "" {
		return false
	}

	length := len([]rune(username))
	if length < v.cfg.Username.MinLen || length > v.cfg.Username.MaxLen {
		return false
	}
	for _, r := range username {
		if _, ok := v.allowedRunes[r]; !ok {
			return false
		}
	}
	return true
}

func (v Validator) IsValidNickname(nickname string) bool {
	if strings.TrimSpace(nickname) == "" {
		return false
	}

	return len([]rune(nickname)) <= v.cfg.Nickname.MaxLen
}

func (v Validator) IsValidBio(bio string) bool {
	length := len([]rune(strings.TrimSpace(bio)))
	return length > 0 && length <= v.cfg.Bio.MaxLen
}

func (v Validator) IsValidCategory(category string) bool {
	length := len([]rune(strings.TrimSpace(category)))
	return length > 0 && length <= v.cfg.Category.MaxLen
}

func (v Validator) IsAllowedCategory(category string) bool {
	_, ok := v.allowedCategories[strings.TrimSpace(category)]
	return ok
}

func (v Validator) IsValidSearchQuery(query string) bool {
	length := utf8.RuneCountInString(strings.TrimSpace(query))

	return length == 0 || (length >= v.cfg.Search.MinLen && length <= v.cfg.Search.MaxLen)
}

func (v Validator) MaxSearchCategories() int {
	return v.cfg.Search.MaxCategories
}

func (v Validator) IsValidStatisticsTimezone(timezone string) bool {
	_, err := time.LoadLocation(timezone)
	return err == nil
}

func (v Validator) IsValidStatisticsPeriod(period, from, to, timezone string, now time.Time) bool {
	if from == "" && to == "" {
		return v.cfg.Statistics.AllowedPeriods[period]
	}
	if period != "" {
		return false
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return false
	}
	start, fromErr := time.ParseInLocation(time.DateOnly, from, loc)
	end, toErr := time.ParseInLocation(time.DateOnly, to, loc)
	return fromErr == nil && toErr == nil && !start.After(end) && end.Format(time.DateOnly) <= now.In(loc).Format(time.DateOnly)
}

func (v Validator) IsValidSubscriberSort(sort string) bool {
	return v.cfg.Statistics.AllowedSubscriberSorts[sort]
}

func (v Validator) IsValidPostStatisticsSort(sort string) bool {
	return v.cfg.Statistics.AllowedPostSorts[sort]
}

func (v Validator) DefaultFeedLimit() int {
	return v.cfg.Feed.DefaultLimit
}

func (v Validator) MaxFeedLimit() int {
	return v.cfg.Feed.MaxLimit
}

func (v Validator) IsValidPassword(password string) bool {
	length := len(password)
	return length >= v.cfg.Password.MinLen && length <= v.cfg.Password.MaxLen
}

func (v Validator) IsValidPostTitle(title string) bool {
	length := len([]rune(strings.TrimSpace(title)))
	return length > 0 && length <= v.cfg.Post.MaxTitleLen
}

func (v Validator) IsValidPostBody(body string) bool {
	length := len([]rune(strings.TrimSpace(body)))
	return length > 0 && length <= v.cfg.Post.MaxBodyLen
}

func (v Validator) IsValidCommentText(text string) bool {
	length := utf8.RuneCountInString(text)
	return strings.TrimSpace(text) != "" && length <= v.cfg.Comment.MaxTextLen && !strings.ContainsRune(text, 0)
}

// Проверяет тело поста после санитайзинга: не больше потолка и не больше чем в MaxSanitizeExpansion раз относительно исходного
func (v Validator) IsValidSanitizedPostBody(raw, sanitized string) bool {
	rawLen := utf8.RuneCountInString(raw)
	sanitizedLen := utf8.RuneCountInString(sanitized)

	return sanitizedLen <= v.cfg.Post.MaxSanitizedBodyLen &&
		sanitizedLen <= rawLen*v.cfg.Post.MaxSanitizeExpansion
}

func (v Validator) IsValidPostStatus(status string) bool {
	return v.cfg.Post.AllowedPostStatus[strings.TrimSpace(status)]
}

func (v Validator) IsValidPaymentReqKey(reqKey string) bool {
	reqKey = strings.TrimSpace(reqKey)
	_, err := uuid.Parse(reqKey)
	return len([]rune(reqKey)) == v.cfg.Payment.RequestKeyLen && err == nil
}

func (v Validator) IsValidPaymentAmountMinor(amount int64) bool {
	return int64(v.cfg.Payment.MinAmountMinor) <= amount
}

func (v Validator) IsValidPaymentCurrency(cur string) bool {
	unit, err := currency.ParseISO(cur)
	return v.cfg.Payment.AllowedCurrency[unit] && err == nil
}

func (v Validator) IsValidPaymentPurpose(purpose string) bool {
	return v.cfg.Payment.AllowedPurposes[strings.TrimSpace(purpose)]
}

func (v Validator) IsValidPaymentOrigin(origin string) bool {
	return v.cfg.Payment.AllowedOrigins[strings.TrimSpace(origin)]
}

func (v Validator) IsValidDonationMessage(mes string) bool {
	return len([]rune(strings.TrimSpace(mes))) < v.cfg.Donation.MaxMessageLen
}

type MediaLimits struct {
	MaxImageSize       int64
	MaxVideoSize       int64
	MaxAudioSize       int64
	MaxFileSize        int64
	MaxFilenameLen     int
	MaxPostAttachments int
	MaxPendingMedia    int
}

func (v Validator) MediaLimits() MediaLimits {
	return MediaLimits{
		MaxImageSize:       v.cfg.Media.MaxImageSize,
		MaxVideoSize:       v.cfg.Media.MaxVideoSize,
		MaxAudioSize:       v.cfg.Media.MaxAudioSize,
		MaxFileSize:        v.cfg.Media.MaxFileSize,
		MaxFilenameLen:     v.cfg.Media.MaxFilenameLen,
		MaxPostAttachments: v.cfg.Media.MaxPostAttachments,
		MaxPendingMedia:    v.cfg.Media.MaxPendingMedia,
	}
}

func (v Validator) MaxMediaSize() int64 {
	return max(
		v.cfg.Media.MaxImageSize,
		v.cfg.Media.MaxVideoSize,
		v.cfg.Media.MaxAudioSize,
		v.cfg.Media.MaxFileSize,
	)
}

func (v Validator) IsValidSubscriptionTierName(name string) bool {
	name = strings.TrimSpace(name)
	return utf8.RuneCountInString(name) >= v.cfg.SubscriptionTier.MinNameLen && utf8.RuneCountInString(name) <= v.cfg.SubscriptionTier.MaxNameLen
}

func (v Validator) IsValidSubscriptionTierDescription(description string) bool {
	description = strings.TrimSpace(description)
	return utf8.RuneCountInString(description) <= v.cfg.SubscriptionTier.MaxDescriptionLen
}

func (v Validator) IsValidSubscriptionTierPriceMinor(priceMinor int64) bool {
	rules := v.cfg.SubscriptionTier
	return priceMinor >= rules.MinPriceMinor && priceMinor <= rules.MaxPriceMinor && priceMinor%rules.PriceStepMinor == 0
}

func (v Validator) IsValidSubscriptionTierStatus(status string) bool {
	return v.cfg.SubscriptionTier.AllowedStatuses[strings.TrimSpace(status)]
}

func (v Validator) IsValidSubscriptionAction(action string) bool {
	return action == subscriptionActionSubscribe || action == subscriptionActionUpgrade
}

func (v Validator) IsValidWebhookType(webhookType string) bool {
	return v.cfg.Webhook.AllowedTypes[webhookType]
}

func (v Validator) IsValidWebhookEvent(event string) bool {
	return v.cfg.Webhook.AllowedEvents[event]
}

func (v Validator) IsValidWebhookPaymentID(paymentID string) bool {
	return strings.TrimSpace(paymentID) != "" && len(paymentID) <= v.cfg.Webhook.MaxPaymentIDLen && !strings.ContainsAny(paymentID, `/\?#`)
}

func (v Validator) IsValidPayoutToken(token string) bool {
	if len(token) < 16 || len(token) > v.cfg.Payout.MaxTokenLen {
		return false
	}
	hasLetter := false
	for _, r := range token {
		letter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if letter {
			hasLetter = true
		}
		if !letter && (r < '0' || r > '9') && r != '_' && r != '-' && r != '.' {
			return false
		}
	}
	return hasLetter && strings.Contains(token, ".")
}

func (v Validator) IsValidPayoutCardLast4(value string) bool {
	if len(value) != 4 {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (v Validator) IsValidPayoutCardType(value string) bool {
	if strings.TrimSpace(value) == "" || utf8.RuneCountInString(value) > v.cfg.Payout.MaxCardTypeLen {
		return false
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != ' ' && r != '-' {
			return false
		}
	}
	return true
}

func (v Validator) MinPaymentAmountMinor() int64         { return int64(v.cfg.Payment.MinAmountMinor) }
func (v Validator) MinSubscriptionTierPriceMinor() int64 { return v.cfg.SubscriptionTier.MinPriceMinor }

func (v Validator) IsValidPayoutAmount(amount int64) bool {
	return amount >= payoutprovider.MinAmountMinor && amount <= payoutprovider.MaxAmountMinor
}
