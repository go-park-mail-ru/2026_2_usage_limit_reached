package handlers_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	donationhandlers "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/delivery/http/mock_delivery_http"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	donationusecase "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/cursor"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/response"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const (
	defaultLimit = 20
	requestKey   = "00000000-0000-4000-8000-000000000501"
)

var (
	donationPayerID  = uuid.MustParse("00000000-0000-4000-8000-000000000001")
	donationAuthorID = uuid.MustParse("00000000-0000-4000-8000-000000000002")
	donationOrderID  = uuid.MustParse("00000000-0000-4000-8000-000000000301")
	donationTime     = time.Date(2026, time.September, 1, 12, 0, 0, 0, time.UTC)
	donationMessage  = "Спасибо за посты!"
	anonymous        = (*uuid.UUID)(nil)
	noCursor         = (*dto.DonationCursor)(nil)
	errTechnical     = errors.New("donation storage unavailable")

	donateTarget = "/authors/" + donationAuthorID.String() + "/donations"
	donateJSON   = `{"request_key":"` + requestKey + `","message":"Спасибо за посты!","is_anonymous":false,"amount_minor":50000,"currency":"RUB"}`
	donateReq    = dto.CreateDonationRequest{
		AuthorID:    donationAuthorID,
		RequestKey:  requestKey,
		Message:     &donationMessage,
		AmountMinor: 50000,
		Currency:    "RUB",
	}
)

func TestDonationHandler_SendDonation_Success(t *testing.T) {
	t.Parallel()

	router, uc := newRouter(t)
	uc.EXPECT().Donate(mock.Anything, donationPayerID, donateReq).
		Return(&dto.SentDonation{PaymentOrderID: donationOrderID, Status: "paid"}, nil)

	rec := serve(router, newRequest(http.MethodPost, donateTarget, donateJSON, &donationPayerID))

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t,
		dto.CreateDonationResponse{PaymentOrderID: donationOrderID, Status: "paid"},
		testutils.DecodeJSON[dto.CreateDonationResponse](t, rec),
	)
}

func TestDonationHandler_SendDonation_AuthorFromPathOnly(t *testing.T) {
	t.Parallel()
	for _, providerField := range []string{"", `,"provider":"legacy-provider"`} {
		t.Run(providerField, func(t *testing.T) {
			t.Parallel()

			body := `{"author_id":"` + uuid.NewString() + `","request_key":"` + requestKey + `","amount_minor":50000,"currency":"RUB"` + providerField + `}`
			want := dto.CreateDonationRequest{AuthorID: donationAuthorID, RequestKey: requestKey, AmountMinor: 50000, Currency: "RUB"}
			router, uc := newRouter(t)
			uc.EXPECT().Donate(mock.Anything, donationPayerID, want).
				Return(&dto.SentDonation{PaymentOrderID: donationOrderID, Status: "pending"}, nil)

			rec := serve(router, newRequest(http.MethodPost, donateTarget, body, &donationPayerID))

			require.Equal(t, http.StatusOK, rec.Code)

		})
	}
}

func TestDonationHandler_SendDonation_FromPost(t *testing.T) {
	router, uc := newRouter(t)
	postID := uuid.New()
	req := donateReq
	req.PostID = &postID
	uc.EXPECT().Donate(mock.Anything, donationPayerID, req).Return(&dto.SentDonation{PaymentOrderID: donationOrderID, Status: "pending"}, nil).Once()
	body := strings.TrimSuffix(donateJSON, "}") + `,"post_id":"` + postID.String() + `"}`
	rec := serve(router, newRequest(http.MethodPost, donateTarget, body, &donationPayerID))
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestDonationHandler_SendDonation_InvalidRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		target string
		body   string
	}{
		{name: "nil post id", target: donateTarget, body: strings.TrimSuffix(donateJSON, "}") + `,"post_id":"` + uuid.Nil.String() + `"}`},
		{name: "invalid author id", target: "/authors/not-a-uuid/donations", body: donateJSON},
		{name: "malformed json", target: donateTarget, body: `{"request_key":`},
		{name: "empty body", target: donateTarget, body: ``},
		{name: "wrong type", target: donateTarget, body: `{"request_key":"` + requestKey + `","amount_minor":"много","currency":"RUB"}`},
		{name: "amount below minimum", target: donateTarget, body: `{"request_key":"` + requestKey + `","amount_minor":4,"currency":"RUB"}`},
		{name: "unsupported currency", target: donateTarget, body: `{"request_key":"` + requestKey + `","amount_minor":50000,"currency":"USD"}`},
		{name: "missing currency", target: donateTarget, body: `{"request_key":"` + requestKey + `","amount_minor":50000}`},
		{name: "request key is not uuid", target: donateTarget, body: `{"request_key":"donation-1","amount_minor":50000,"currency":"RUB"}`},
		{name: "missing request key", target: donateTarget, body: `{"amount_minor":50000,"currency":"RUB"}`},
		{name: "too long message", target: donateTarget, body: `{"request_key":"` + requestKey + `","message":"` + strings.Repeat("я", 5000) + `","amount_minor":50000,"currency":"RUB"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)

			rec := serve(router, newRequest(http.MethodPost, tt.target, tt.body, &donationPayerID))

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestDonationHandler_SendDonation_Anonymous(t *testing.T) {
	t.Parallel()

	router, _ := newRouter(t)

	rec := serve(router, newRequest(http.MethodPost, donateTarget, donateJSON, anonymous))

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestDonationHandler_SendDonation_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		ucErr      error
		wantStatus int
	}{
		{name: "self donation", ucErr: donationusecase.ErrForbidden, wantStatus: http.StatusForbidden},
		{name: "unknown author", ucErr: donationusecase.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "invalid donation", ucErr: donationusecase.ErrValidation, wantStatus: http.StatusBadRequest},
		{name: "request key reused", ucErr: donationusecase.ErrConflict, wantStatus: http.StatusConflict},
		{name: "payment failure", ucErr: errTechnical, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			uc.EXPECT().Donate(mock.Anything, donationPayerID, donateReq).Return(nil, wrapped(tt.ucErr))

			rec := serve(router, newRequest(http.MethodPost, donateTarget, donateJSON, &donationPayerID))

			require.Equal(t, tt.wantStatus, rec.Code)
			require.NotEmpty(t, testutils.DecodeJSON[response.ErrorResponse](t, rec).Error)
		})
	}
}

type listEndpoint struct {
	name   string
	target string
	expect func(uc *mock_delivery_http.MockMonetizationUsecase, c *dto.DonationCursor, limit int) *mock.Call
}

func listEndpoints() []listEndpoint {
	return []listEndpoint{
		{
			name: "sent", target: "/profile/me/donations/sent",
			expect: func(uc *mock_delivery_http.MockMonetizationUsecase, c *dto.DonationCursor, limit int) *mock.Call {
				return uc.EXPECT().GetSentDonations(mock.Anything, donationPayerID, c, limit).Call
			},
		},
		{
			name: "received", target: "/profile/me/donations/received",
			expect: func(uc *mock_delivery_http.MockMonetizationUsecase, c *dto.DonationCursor, limit int) *mock.Call {
				return uc.EXPECT().GetReceivedDonations(mock.Anything, donationPayerID, c, limit).Call
			},
		},
	}
}

func TestDonationHandler_ListDonations_Pages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		withNext bool
	}{
		{name: "page with next cursor", withNext: true},
		{name: "last page"},
	}
	for _, e := range listEndpoints() {
		for _, tt := range tests {
			t.Run(e.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				items := donations(2)
				page := &dto.DonationPage{Items: items}
				if tt.withNext {
					page.Next = &dto.DonationCursor{CreatedAt: items[1].CreatedAt, DonationID: items[1].PaymentOrderID}
				}
				router, uc := newRouter(t)
				e.expect(uc, noCursor, defaultLimit).Return(page, nil)

				rec := serve(router, newRequest(http.MethodGet, e.target, "", &donationPayerID))

				require.Equal(t, http.StatusOK, rec.Code)
				got := testutils.DecodeJSON[dto.DonationPageResponse](t, rec)
				require.Equal(t, items, got.Items)
				if !tt.withNext {
					require.Nil(t, got.NextCursor)

					return
				}
				require.NotNil(t, got.NextCursor)
				require.Equal(t, encodeCursor(t, page.Next), *got.NextCursor)
			})
		}
	}
}

func TestDonationHandler_ListDonations_CursorAndLimit(t *testing.T) {
	t.Parallel()

	cur := &dto.DonationCursor{CreatedAt: donationTime, DonationID: donationOrderID}
	for _, e := range listEndpoints() {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			e.expect(uc, cur, 5).Return(&dto.DonationPage{Items: donations(1)}, nil)

			rec := serve(router, newRequest(http.MethodGet, e.target+"?limit=5&cursor="+encodeCursor(t, cur), "", &donationPayerID))

			require.Equal(t, http.StatusOK, rec.Code)
		})
	}
}

func TestDonationHandler_ListDonations_LimitOutOfRange(t *testing.T) {
	t.Parallel()

	for _, e := range listEndpoints() {
		for _, limit := range []string{"0", "-1", "51", "много"} {
			t.Run(e.name+"/"+limit, func(t *testing.T) {
				t.Parallel()

				router, uc := newRouter(t)
				e.expect(uc, noCursor, defaultLimit).Return(&dto.DonationPage{}, nil)

				rec := serve(router, newRequest(http.MethodGet, e.target+"?limit="+limit, "", &donationPayerID))

				require.Equal(t, http.StatusOK, rec.Code)
			})
		}
	}
}

func TestDonationHandler_ListDonations_InvalidCursor(t *testing.T) {
	t.Parallel()

	foreignCodec := cursor.Codec[dto.DonationCursor]{Kind: "timed_posts", Valid: func(*dto.DonationCursor) bool { return true }}
	foreign, err := foreignCodec.Encode(&dto.DonationCursor{CreatedAt: donationTime, DonationID: donationOrderID})
	require.NoError(t, err)

	cursors := map[string]string{
		"not base64":   "not*base64!",
		"not json":     "bm90LWpzb24",
		"other cursor": *foreign,
	}
	for _, e := range listEndpoints() {
		for name, c := range cursors {
			t.Run(e.name+"/"+name, func(t *testing.T) {
				t.Parallel()

				router, _ := newRouter(t)

				rec := serve(router, newRequest(http.MethodGet, e.target+"?cursor="+c, "", &donationPayerID))

				require.Equal(t, http.StatusBadRequest, rec.Code)
			})
		}
	}
}

func TestDonationHandler_ListDonations_InvalidNextCursor(t *testing.T) {
	t.Parallel()

	for _, e := range listEndpoints() {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			e.expect(uc, noCursor, defaultLimit).Return(&dto.DonationPage{Items: donations(1), Next: &dto.DonationCursor{}}, nil)

			rec := serve(router, newRequest(http.MethodGet, e.target, "", &donationPayerID))

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestDonationHandler_ListDonations_Anonymous(t *testing.T) {
	t.Parallel()

	for _, e := range listEndpoints() {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)

			rec := serve(router, newRequest(http.MethodGet, e.target, "", anonymous))

			require.Equal(t, http.StatusUnauthorized, rec.Code)
		})
	}
}

func TestDonationHandler_ListDonations_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		ucErr      error
		wantStatus int
	}{
		{name: "unknown user", ucErr: donationusecase.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "storage failure", ucErr: errTechnical, wantStatus: http.StatusInternalServerError},
	}
	for _, e := range listEndpoints() {
		for _, tt := range tests {
			t.Run(e.name+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				router, uc := newRouter(t)
				e.expect(uc, noCursor, defaultLimit).Return(nil, wrapped(tt.ucErr))

				rec := serve(router, newRequest(http.MethodGet, e.target, "", &donationPayerID))

				require.Equal(t, tt.wantStatus, rec.Code)
			})
		}
	}
}

var (
	subscriptionReaderID  = uuid.MustParse("00000000-0000-4000-8000-000000000101")
	subscriptionAuthorID  = uuid.MustParse("00000000-0000-4000-8000-000000000102")
	subscriptionTierID    = uuid.MustParse("00000000-0000-4000-8000-000000000103")
	subscriptionID        = uuid.MustParse("00000000-0000-4000-8000-000000000104")
	currentTierID         = uuid.MustParse("00000000-0000-4000-8000-000000000105")
	subscriptionKey       = "00000000-0000-4000-8000-000000000106"
	subscriptionPeriodEnd = time.Date(2026, time.October, 1, 12, 0, 0, 0, time.UTC)

	createTierReq = dto.CreateSubscriptionTierRequest{
		Name:        "Bronze",
		Description: "Bronze tier",
		PriceMinor:  50000,
	}
	updateTierReq = dto.UpdateSubscriptionTierRequest{
		Name:        "Silver",
		Description: "Silver tier",
		PriceMinor:  100000,
		Status:      dto.TierStatusOpen,
	}
	subscribeReq = dto.CreateSubscriptionRequest{
		AuthorID:           subscriptionAuthorID,
		Action:             "subscribe",
		TierID:             subscriptionTierID,
		ExpectedPriceMinor: 50000,
		RequestKey:         subscriptionKey,
	}
)

func subscriptionTier(status string) *dto.SubscriptionTier {
	return &dto.SubscriptionTier{
		ID:          subscriptionTierID,
		Name:        "Bronze",
		Description: "Bronze tier",
		PriceMinor:  50000,
		Currency:    "RUB",
		Status:      status,
	}
}

func subscriptionPage(tier *dto.SubscriptionTier) *dto.SubscriptionTierPage {
	return &dto.SubscriptionTierPage{
		Items: []*dto.SubscriptionTier{tier},
	}
}

func encodeSubscriptionCursor(t *testing.T, c *dto.SubscriptionTierCursor) string {
	t.Helper()

	raw, err := donationhandlers.SubscriptionTiersCursor.Encode(c)
	require.NoError(t, err)
	return *raw
}

func TestSubscriptionHandler_GetMySubscriptionTiers(t *testing.T) {
	t.Parallel()

	tier := subscriptionTier(dto.TierStatusArchived)
	page := subscriptionPage(tier)
	page.Next = &dto.SubscriptionTierCursor{PriceMinor: 50000, TierID: subscriptionTierID}

	router, uc := newRouter(t)
	uc.EXPECT().GetMySubscriptionTiers(mock.Anything, subscriptionReaderID, (*dto.SubscriptionTierCursor)(nil), defaultLimit).
		Return(page, nil)

	rec := serve(router, newRequest(http.MethodGet, "/profile/me/tiers", "", &subscriptionReaderID))

	require.Equal(t, http.StatusOK, rec.Code)
	got := testutils.DecodeJSON[dto.SubscriptionTierListResponse](t, rec)
	require.Equal(t, []*dto.SubscriptionTier{tier}, got.Items)
	require.NotNil(t, got.NextCursor)
	require.Equal(t, encodeSubscriptionCursor(t, page.Next), *got.NextCursor)
}

func TestSubscriptionHandler_GetMySubscriptionTiers_CursorAndLimit(t *testing.T) {
	t.Parallel()

	cur := &dto.SubscriptionTierCursor{PriceMinor: 50000, TierID: subscriptionTierID}
	router, uc := newRouter(t)
	uc.EXPECT().GetMySubscriptionTiers(mock.Anything, subscriptionReaderID, cur, 5).
		Return(subscriptionPage(subscriptionTier(dto.TierStatusOpen)), nil)

	target := "/profile/me/tiers?limit=5&cursor=" + encodeSubscriptionCursor(t, cur)
	rec := serve(router, newRequest(http.MethodGet, target, "", &subscriptionReaderID))

	require.Equal(t, http.StatusOK, rec.Code)
}

func TestSubscriptionHandler_GetMySubscriptionTiers_InvalidCursor(t *testing.T) {
	t.Parallel()

	router, _ := newRouter(t)
	rec := serve(router, newRequest(http.MethodGet, "/profile/me/tiers?cursor=not*base64!", "", &subscriptionReaderID))

	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestSubscriptionHandler_GetMySubscriptionTiers_Anonymous(t *testing.T) {
	t.Parallel()

	router, _ := newRouter(t)
	rec := serve(router, newRequest(http.MethodGet, "/profile/me/tiers", "", anonymous))

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestSubscriptionHandler_CreateSubscriptionTier(t *testing.T) {
	t.Parallel()

	tier := subscriptionTier(dto.TierStatusOpen)
	router, uc := newRouter(t)
	uc.EXPECT().CreateSubscriptionTier(mock.Anything, subscriptionReaderID, createTierReq).
		Return(tier, nil)

	body := `{"name":"  Bronze  ","description":"  Bronze tier  ","price_minor":50000}`
	rec := serve(router, newRequest(http.MethodPost, "/profile/me/tiers", body, &subscriptionReaderID))

	require.Equal(t, http.StatusCreated, rec.Code)
	require.Equal(t, *tier, testutils.DecodeJSON[dto.SubscriptionTier](t, rec))
}

func TestSubscriptionHandler_CreateSubscriptionTier_InvalidRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		body string
	}{
		{name: "malformed json", body: `{"name":`},
		{name: "invalid tier", body: `{"name":"x","price_minor":1}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)
			rec := serve(router, newRequest(http.MethodPost, "/profile/me/tiers", tt.body, &subscriptionReaderID))
			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestSubscriptionHandler_CreateSubscriptionTier_Anonymous(t *testing.T) {
	t.Parallel()

	router, _ := newRouter(t)
	rec := serve(router, newRequest(http.MethodPost, "/profile/me/tiers", `{}`, anonymous))

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestSubscriptionHandler_CreateSubscriptionTier_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		ucErr      error
		wantStatus int
	}{
		{name: "price conflict", ucErr: models.ErrSubscriptionTierPriceTaken, wantStatus: http.StatusConflict},
		{name: "author forbidden", ucErr: donationusecase.ErrForbidden, wantStatus: http.StatusForbidden},
		{name: "internal", ucErr: errTechnical, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			uc.EXPECT().CreateSubscriptionTier(mock.Anything, subscriptionReaderID, createTierReq).
				Return(nil, wrapped(tt.ucErr))

			rec := serve(router, newRequest(http.MethodPost, "/profile/me/tiers", `{"name":"Bronze","description":"Bronze tier","price_minor":50000}`, &subscriptionReaderID))

			require.Equal(t, tt.wantStatus, rec.Code)
		})
	}
}

func TestSubscriptionHandler_CreateSubscriptionTier_NilResult(t *testing.T) {
	t.Parallel()

	router, uc := newRouter(t)
	uc.EXPECT().CreateSubscriptionTier(mock.Anything, subscriptionReaderID, createTierReq).
		Return(nil, nil)

	rec := serve(router, newRequest(http.MethodPost, "/profile/me/tiers", `{"name":"Bronze","description":"Bronze tier","price_minor":50000}`, &subscriptionReaderID))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestSubscriptionHandler_UpdateSubscriptionTier(t *testing.T) {
	t.Parallel()

	tier := subscriptionTier(dto.TierStatusOpen)
	router, uc := newRouter(t)
	uc.EXPECT().UpdateSubscriptionTier(mock.Anything, subscriptionReaderID, subscriptionTierID, updateTierReq).
		Return(tier, nil)

	target := "/profile/me/tiers/" + subscriptionTierID.String()
	body := `{"name":"  Silver  ","description":"  Silver tier  ","price_minor":100000,"status":"open"}`
	rec := serve(router, newRequest(http.MethodPatch, target, body, &subscriptionReaderID))

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, *tier, testutils.DecodeJSON[dto.SubscriptionTier](t, rec))
}

func TestSubscriptionHandler_UpdateSubscriptionTier_InvalidRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		target string
		body   string
	}{
		{name: "invalid id", target: "/profile/me/tiers/not-a-uuid", body: `{"status":"archived"}`},
		{name: "malformed json", target: "/profile/me/tiers/" + subscriptionTierID.String(), body: `{"status":`},
		{name: "invalid status", target: "/profile/me/tiers/" + subscriptionTierID.String(), body: `{"status":"unknown"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)
			rec := serve(router, newRequest(http.MethodPatch, tt.target, tt.body, &subscriptionReaderID))
			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestSubscriptionHandler_UpdateSubscriptionTier_Anonymous(t *testing.T) {
	t.Parallel()

	router, _ := newRouter(t)
	rec := serve(router, newRequest(http.MethodPatch, "/profile/me/tiers/"+subscriptionTierID.String(), `{}`, anonymous))

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestSubscriptionHandler_UpdateSubscriptionTier_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		ucErr      error
		wantStatus int
	}{
		{name: "not found", ucErr: models.ErrSubscriptionTierNotFound, wantStatus: http.StatusNotFound},
		{name: "price order conflict", ucErr: models.ErrSubscriptionTierPriceOutOfOrder, wantStatus: http.StatusConflict},
		{name: "internal", ucErr: errTechnical, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			uc.EXPECT().UpdateSubscriptionTier(mock.Anything, subscriptionReaderID, subscriptionTierID, updateTierReq).
				Return(nil, wrapped(tt.ucErr))

			target := "/profile/me/tiers/" + subscriptionTierID.String()
			body := `{"name":"Silver","description":"Silver tier","price_minor":100000,"status":"open"}`
			rec := serve(router, newRequest(http.MethodPatch, target, body, &subscriptionReaderID))

			require.Equal(t, tt.wantStatus, rec.Code)
		})
	}
}

func TestSubscriptionHandler_UpdateSubscriptionTier_NilResult(t *testing.T) {
	t.Parallel()

	router, uc := newRouter(t)
	uc.EXPECT().UpdateSubscriptionTier(mock.Anything, subscriptionReaderID, subscriptionTierID, updateTierReq).
		Return(nil, nil)

	target := "/profile/me/tiers/" + subscriptionTierID.String()
	body := `{"name":"Silver","description":"Silver tier","price_minor":100000,"status":"open"}`
	rec := serve(router, newRequest(http.MethodPatch, target, body, &subscriptionReaderID))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestSubscriptionHandler_GetSubscriptionOptions(t *testing.T) {
	t.Parallel()

	postID := uuid.New()
	tier := subscriptionTier(dto.TierStatusOpen)
	page := subscriptionPage(tier)
	page.CurrentSubscription = &dto.CurrentSubscription{
		ID:           subscriptionID,
		Tier:         dto.SubscriptionTierReference{ID: currentTierID, Name: "Silver", Status: dto.TierStatusOpen},
		PriceMinor:   100000,
		Currency:     "RUB",
		PeriodEndsAt: subscriptionPeriodEnd,
	}
	page.Next = &dto.SubscriptionTierCursor{PriceMinor: 50000, TierID: subscriptionTierID}
	router, uc := newRouter(t)
	uc.EXPECT().GetSubscriptionOptions(mock.Anything, subscriptionReaderID, subscriptionAuthorID, &postID, (*dto.SubscriptionTierCursor)(nil), defaultLimit).
		Return(page, nil)

	target := "/authors/" + subscriptionAuthorID.String() + "/subscription-options?post_id=" + postID.String()
	rec := serve(router, newRequest(http.MethodGet, target, "", &subscriptionReaderID))

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	got := testutils.DecodeJSON[dto.SubscriptionOptionsResponse](t, rec)
	require.Equal(t, page.CurrentSubscription, got.CurrentSubscription)
	require.Len(t, got.Items, 1)
	require.Empty(t, got.Items[0].Status)
	require.NotNil(t, got.NextCursor)
	require.Equal(t, encodeSubscriptionCursor(t, page.Next), *got.NextCursor)
}

func TestSubscriptionHandler_GetSubscriptionOptions_Anonymous(t *testing.T) {
	t.Parallel()

	tier := subscriptionTier(dto.TierStatusArchived)
	router, uc := newRouter(t)
	uc.EXPECT().GetSubscriptionOptions(mock.Anything, uuid.Nil, subscriptionAuthorID, (*uuid.UUID)(nil), (*dto.SubscriptionTierCursor)(nil), defaultLimit).
		Return(subscriptionPage(tier), nil)

	target := "/authors/" + subscriptionAuthorID.String() + "/subscription-options"
	rec := serve(router, newRequest(http.MethodGet, target, "", anonymous))

	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, testutils.DecodeJSON[dto.SubscriptionOptionsResponse](t, rec).Items[0].Status)
}

func TestSubscriptionHandler_GetSubscriptionOptions_InvalidRequest(t *testing.T) {
	t.Parallel()

	tests := []string{
		"/authors/not-a-uuid/subscription-options",
		"/authors/" + subscriptionAuthorID.String() + "/subscription-options?post_id=not-a-uuid",
		"/authors/" + subscriptionAuthorID.String() + "/subscription-options?cursor=not*base64!",
	}
	for _, target := range tests {
		t.Run(target, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)
			rec := serve(router, newRequest(http.MethodGet, target, "", anonymous))

			require.Equal(t, http.StatusBadRequest, rec.Code)
			require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		})
	}
}

func TestSubscriptionHandler_GetSubscriptionOptions_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		ucErr      error
		wantStatus int
	}{
		{name: "not found", ucErr: donationusecase.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "internal", ucErr: errTechnical, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			uc.EXPECT().GetSubscriptionOptions(mock.Anything, uuid.Nil, subscriptionAuthorID, (*uuid.UUID)(nil), (*dto.SubscriptionTierCursor)(nil), defaultLimit).
				Return(nil, wrapped(tt.ucErr))

			target := "/authors/" + subscriptionAuthorID.String() + "/subscription-options"
			rec := serve(router, newRequest(http.MethodGet, target, "", anonymous))

			require.Equal(t, tt.wantStatus, rec.Code)
			require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		})
	}
}

func TestSubscriptionHandler_CreateSubscription(t *testing.T) {
	t.Parallel()

	result := &dto.CurrentSubscription{
		ID:           subscriptionID,
		Tier:         dto.SubscriptionTierReference{ID: subscriptionTierID, Name: "Bronze", Status: dto.TierStatusOpen},
		PriceMinor:   50000,
		Currency:     "RUB",
		PeriodEndsAt: subscriptionPeriodEnd,
	}
	tests := []struct {
		name          string
		action        string
		wantStatus    int
		providerField string
	}{
		{name: "new subscription", action: "subscribe", wantStatus: http.StatusCreated},
		{name: "legacy provider field is ignored", action: "subscribe", wantStatus: http.StatusCreated, providerField: `,"provider":"legacy-provider"`},
		{name: "upgrade", action: "upgrade", wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := subscribeReq
			req.Action = tt.action
			if tt.action == "upgrade" {
				expectedSubscriptionID := subscriptionID
				expectedCurrentTierID := currentTierID
				req.ExpectedSubscriptionID = &expectedSubscriptionID
				req.ExpectedCurrentTierID = &expectedCurrentTierID
			}
			body := `{"action":"` + tt.action + `","tier_id":"` + subscriptionTierID.String() +
				`","expected_price_minor":50000,"request_key":"` + subscriptionKey + `"`
			if tt.action == "upgrade" {
				body += `,"expected_subscription_id":"` + subscriptionID.String() +
					`","expected_current_tier_id":"` + currentTierID.String() + `"`
			}
			body += tt.providerField + `}`

			router, uc := newRouter(t)
			uc.EXPECT().CreateSubscription(mock.Anything, subscriptionReaderID, req).Return(&dto.SubscriptionPurchaseResult{CurrentSubscription: result}, nil)
			target := "/authors/" + subscriptionAuthorID.String() + "/subscriptions"
			rec := serve(router, newRequest(http.MethodPost, target, body, &subscriptionReaderID))

			require.Equal(t, tt.wantStatus, rec.Code)
			require.Equal(t, dto.CreateSubscriptionResponse{CurrentSubscription: result},
				testutils.DecodeJSON[dto.CreateSubscriptionResponse](t, rec))
		})
	}
}

func TestSubscriptionHandler_CreateSubscription_InvalidRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		target string
		body   string
	}{
		{name: "invalid author id", target: "/authors/not-a-uuid/subscriptions", body: `{}`},
		{name: "malformed json", target: "/authors/" + subscriptionAuthorID.String() + "/subscriptions", body: `{"action":`},
		{name: "invalid request", target: "/authors/" + subscriptionAuthorID.String() + "/subscriptions", body: `{"action":"subscribe"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, _ := newRouter(t)
			rec := serve(router, newRequest(http.MethodPost, tt.target, tt.body, &subscriptionReaderID))

			require.Equal(t, http.StatusBadRequest, rec.Code)
		})
	}
}

func TestSubscriptionHandler_CreateSubscription_Anonymous(t *testing.T) {
	t.Parallel()

	router, _ := newRouter(t)
	target := "/authors/" + subscriptionAuthorID.String() + "/subscriptions"
	rec := serve(router, newRequest(http.MethodPost, target, `{}`, anonymous))

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestSubscriptionHandler_CreateSubscription_Errors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		ucErr      error
		wantStatus int
	}{
		{name: "not found", ucErr: donationusecase.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "forbidden", ucErr: donationusecase.ErrForbidden, wantStatus: http.StatusForbidden},
		{name: "conflict", ucErr: donationusecase.ErrConflict, wantStatus: http.StatusConflict},
		{name: "internal", ucErr: errTechnical, wantStatus: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			router, uc := newRouter(t)
			uc.EXPECT().CreateSubscription(mock.Anything, subscriptionReaderID, subscribeReq).
				Return(nil, wrapped(tt.ucErr))

			target := "/authors/" + subscriptionAuthorID.String() + "/subscriptions"
			body := `{"action":"subscribe","tier_id":"` + subscriptionTierID.String() +
				`","expected_price_minor":50000,"request_key":"` + subscriptionKey + `"}`
			rec := serve(router, newRequest(http.MethodPost, target, body, &subscriptionReaderID))

			require.Equal(t, tt.wantStatus, rec.Code)
		})
	}
}

func TestSubscriptionHandler_CreateSubscription_NilResult(t *testing.T) {
	t.Parallel()

	router, uc := newRouter(t)
	uc.EXPECT().CreateSubscription(mock.Anything, subscriptionReaderID, subscribeReq).Return(nil, nil)

	target := "/authors/" + subscriptionAuthorID.String() + "/subscriptions"
	body := `{"action":"subscribe","tier_id":"` + subscriptionTierID.String() +
		`","expected_price_minor":50000,"request_key":"` + subscriptionKey + `"}`
	rec := serve(router, newRequest(http.MethodPost, target, body, &subscriptionReaderID))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestDonationHandler_SendDonation_Redirect(t *testing.T) {
	router, uc := newRouter(t)
	link := "https://example.test/confirm"
	uc.EXPECT().Donate(mock.Anything, donationPayerID, donateReq).
		Return(&dto.SentDonation{PaymentOrderID: donationOrderID, Status: "processing", ConfirmationURL: &link}, nil).Once()
	rec := serve(router, newRequest(http.MethodPost, donateTarget, donateJSON, &donationPayerID))
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"id":"`+donationOrderID.String()+`","status":"processing","confirmation_url":"`+link+`"}`, rec.Body.String())
}

func TestSubscriptionHandler_CreateSubscription_Redirect(t *testing.T) {
	router, uc := newRouter(t)
	link := "https://example.test/confirm"
	uc.EXPECT().CreateSubscription(mock.Anything, subscriptionReaderID, subscribeReq).
		Return(&dto.SubscriptionPurchaseResult{PaymentOrderID: donationOrderID, Status: "processing", ConfirmationURL: &link}, nil).Once()
	body := `{"action":"subscribe","tier_id":"` + subscriptionTierID.String() + `","expected_price_minor":50000,"request_key":"` + subscriptionKey + `"}`
	rec := serve(router, newRequest(http.MethodPost, "/authors/"+subscriptionAuthorID.String()+"/subscriptions", body, &subscriptionReaderID))
	require.Equal(t, http.StatusCreated, rec.Code)
	require.JSONEq(t, `{"payment_order_id":"`+donationOrderID.String()+`","status":"processing","confirmation_url":"`+link+`"}`, rec.Body.String())
}

func TestPaymentHandler_GetPayment(t *testing.T) {
	for _, tt := range []struct {
		name       string
		userID     *uuid.UUID
		pathID     string
		result     *dto.PaymentResult
		ucErr      error
		wantStatus int
	}{
		{name: "processing", userID: &donationPayerID, pathID: donationOrderID.String(), result: &dto.PaymentResult{PaymentOrderID: donationOrderID, Status: "processing", ConfirmationURL: func() *string { value := "https://example.test/confirm"; return &value }()}, wantStatus: http.StatusOK},
		{name: "paid", userID: &donationPayerID, pathID: donationOrderID.String(), result: &dto.PaymentResult{PaymentOrderID: donationOrderID, Status: "paid"}, wantStatus: http.StatusOK},
		{name: "unauthenticated", pathID: donationOrderID.String(), wantStatus: http.StatusUnauthorized},
		{name: "invalid id", userID: &donationPayerID, pathID: "invalid", wantStatus: http.StatusBadRequest},
		{name: "empty uuid", userID: &donationPayerID, pathID: uuid.Nil.String(), ucErr: donationusecase.ErrValidation, wantStatus: http.StatusBadRequest},
		{name: "missing or foreign order", userID: &donationPayerID, pathID: donationOrderID.String(), ucErr: donationusecase.ErrNotFound, wantStatus: http.StatusNotFound},
		{name: "repository failure", userID: &donationPayerID, pathID: donationOrderID.String(), ucErr: errTechnical, wantStatus: http.StatusInternalServerError},
		{name: "empty result", userID: &donationPayerID, pathID: donationOrderID.String(), wantStatus: http.StatusInternalServerError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			router, uc := newRouter(t)
			parsedID, err := uuid.Parse(tt.pathID)
			if tt.userID != nil && err == nil {
				uc.EXPECT().GetPayment(mock.Anything, *tt.userID, parsedID).Return(tt.result, tt.ucErr).Once()
			}
			rec := serve(router, newRequest(http.MethodGet, "/payments/"+tt.pathID+"?status=paid", "", tt.userID))
			require.Equal(t, tt.wantStatus, rec.Code)
			require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
			if tt.wantStatus == http.StatusOK {
				require.Equal(t, tt.result, testutils.DecodeJSON[*dto.PaymentResult](t, rec))
				if tt.result.Status == "paid" {
					require.NotContains(t, rec.Body.String(), "confirmation_url")
				}
			}
		})
	}
}

func TestDonationHandler_SendDonation_SaveConsent(t *testing.T) {
	router, uc := newRouter(t)
	req := donateReq
	req.SavePaymentMethod = true
	uc.EXPECT().Donate(mock.Anything, donationPayerID, req).Return(&dto.SentDonation{PaymentOrderID: donationOrderID, Status: "processing"}, nil).Once()
	body := strings.TrimSuffix(donateJSON, "}") + `,"save_payment_method":true,"provider_method_id":"untrusted-token","payment_method_id":"` + uuid.NewString() + `"}`
	rec := serve(router, newRequest(http.MethodPost, donateTarget, body, &donationPayerID))
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestPaymentHandler_MethodListRemoved(t *testing.T) {
	router, _ := newRouter(t)
	rec := serve(router, newRequest(http.MethodGet, "/profile/me/payment-methods", "", &donationPayerID))
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestSubscriptionHandler_CreateSubscription_IgnoresClientMethod(t *testing.T) {
	router, uc := newRouter(t)
	uc.EXPECT().CreateSubscription(mock.Anything, subscriptionReaderID, subscribeReq).
		Return(&dto.SubscriptionPurchaseResult{PaymentOrderID: donationOrderID, Status: "processing"}, nil).Once()
	body := `{"action":"subscribe","tier_id":"` + subscriptionTierID.String() + `","expected_price_minor":50000,"request_key":"` + subscriptionKey + `","payment_method_id":"` + uuid.NewString() + `","provider_method_id":"untrusted-token"}`
	rec := serve(router, newRequest(http.MethodPost, "/authors/"+subscriptionAuthorID.String()+"/subscriptions", body, &subscriptionReaderID))
	require.Equal(t, http.StatusCreated, rec.Code)
}
