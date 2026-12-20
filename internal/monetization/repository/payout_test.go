package repository

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestPayoutRepositoryPostgres(t *testing.T) {
	dsn := os.Getenv("POSTY_PAYOUT_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("POSTY_PAYOUT_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(dsn)
	require.NoError(t, err)
	require.Equal(t, "posty_payout_test", cfg.ConnConfig.Database)
	admin, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	schema := pgx.Identifier{"payout_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		_ = admin.Close(context.Background())
	})
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ", public"
	cfg.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	files, err := filepath.Glob("../../../database/migrations/*.up.sql")
	require.NoError(t, err)
	for _, path := range files {
		sql, err := os.ReadFile(path)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, string(sql))
		require.NoError(t, err, path)
	}
	repo := NewMonetizationRepository(&postgres.DBClient{Pool: pool}, testutils.SetupLogger(), 300)
	newUser := func(author bool) uuid.UUID {
		id := uuid.New()
		_, err := pool.Exec(
			ctx,
			`
				INSERT INTO "user" (
					id, username, nickname, email, password_hash
				)
				VALUES (
					$1, $2, 'test', $3, 'test-only'
				)
			`,
			id,
			strings.ReplaceAll(id.String(), "-", ""),
			id.String()+"@example.test",
		)
		require.NoError(t, err)
		if author {
			_, err = pool.Exec(
				ctx,
				`
				INSERT INTO author (
					id, bio, category
				)
				VALUES (
					$1, 'test', 'Другое'
				)
			`,
				id,
			)
			require.NoError(t, err)
		}
		return id
	}
	payer := newUser(false)
	card := dto.BindPayoutMethodRequest{PayoutToken: "opaque.widget.token", Last4: "1234", CardType: "Visa", Consent: true}
	newAuthor := func() uuid.UUID {
		id := newUser(true)
		method := card
		method.PayoutToken += "." + id.String()
		require.NoError(t, repo.BindPayoutMethod(ctx, id, "test-gateway", method))
		return id
	}
	source := func(author uuid.UUID, amount int64) *models.PaymentOrder {
		_, order, err := repo.CreateDonationWithPayment(ctx, dto.CreateDonationWithPayment{
			DonorID:     payer,
			AuthorID:    author,
			RequestKey:  uuid.NewString(),
			AmountMinor: amount,
			Currency:    "RUB",
			Provider:    "yookassa",
		})
		require.NoError(t, err)
		return order
	}
	pay := func(order *models.PaymentOrder) {
		payment := dto.PaymentToComplete{
			OrderID:            order.ID,
			ProviderPaymentID:  uuid.NewString(),
			ProviderStatus:     "succeeded",
			ChargedAmountMinor: order.ExpectedAmountMinor,
			ChargedCurrency:    "RUB",
			CompletedAt:        time.Now().UTC().Truncate(time.Microsecond),
		}
		for range 2 {
			refund, err := repo.CompleteSuccessfulPayment(ctx, payment)
			require.NoError(t, err)
			require.False(t, refund)
		}
	}
	balance := func(author uuid.UUID, available, reserved, withdrawn int64) {
		b, err := repo.GetAuthorBalance(ctx, author)
		require.NoError(t, err)
		require.Equal(t, &dto.AuthorBalance{AvailableMinor: available, WithdrawnMinor: withdrawn, Currency: "RUB"}, b)
		var actualReserved int64
		require.NoError(t, pool.QueryRow(
			ctx,
			`
				SELECT COALESCE(SUM(amount_minor), 0)::bigint
				FROM payout_order
				WHERE author_id = $1 AND status IN ('pending', 'processing')
			`,
			author,
		).
			Scan(&actualReserved))
		require.Equal(t, reserved, actualReserved)
	}
	withdraw := func(author uuid.UUID, amount int64) *models.PayoutOrder {
		order, err := repo.CreatePayoutOrder(ctx, author, "test-gateway", dto.CreatePayoutRequest{AmountMinor: amount, RequestKey: uuid.New()})
		require.NoError(t, err)
		return order
	}
	complete := func(order *models.PayoutOrder, status string) {
		_, err := pool.Exec(
			ctx,
			`
				UPDATE payout_order
				SET status = 'processing', processing_started_at = COALESCE(processing_started_at, now())
				WHERE id = $1
			`,
			order.ID,
		)
		require.NoError(t, err)
		now := time.Now().UTC().Truncate(time.Microsecond)
		update := dto.PayoutUpdate{
			OrderID:        order.ID,
			ExternalID:     uuid.NewString(),
			GatewayID:      "test-gateway",
			AmountMinor:    order.AmountMinor,
			Currency:       "RUB",
			ProviderStatus: status,
			CompletedAt:    &now,
			Confirmed:      true,
		}
		require.NoError(t, repo.UpdatePayout(ctx, update))
	}
	t.Run("credit once, partial withdrawal, frozen commission", func(t *testing.T) {
		author := newAuthor()
		incoming := source(author, 15000)
		balance(author, 0, 0, 0)
		pay(incoming)
		balance(author, 14550, 0, 0)
		request := dto.CreatePayoutRequest{AmountMinor: 5000, RequestKey: uuid.New()}
		first, err := repo.CreatePayoutOrder(ctx, author, "test-gateway", request)
		require.NoError(t, err)
		balance(author, 9550, 5000, 0)
		repeat, err := repo.CreatePayoutOrder(ctx, author, "test-gateway", request)
		require.NoError(t, err)
		require.Equal(t, first.ID, repeat.ID)
		balance(author, 9550, 5000, 0)
		request.AmountMinor = 6000
		_, err = repo.CreatePayoutOrder(ctx, author, "test-gateway", request)
		require.ErrorIs(t, err, models.ErrIdempotencyKeyReused)
		complete(first, "succeeded")
		balance(author, 9550, 0, 5000)
		_, err = pool.Exec(ctx, `
			UPDATE payment_order
			SET commission_bps = 500
			WHERE id = $1
		`, incoming.ID)
		require.Error(t, err)
		changed := NewMonetizationRepository(&postgres.DBClient{Pool: pool}, testutils.SetupLogger(), 500)
		_, next, err := changed.CreateDonationWithPayment(ctx, dto.CreateDonationWithPayment{
			DonorID:     payer,
			AuthorID:    author,
			RequestKey:  uuid.NewString(),
			AmountMinor: 1000,
			Currency:    "RUB",
			Provider:    "yookassa",
		})
		require.NoError(t, err)
		pay(next)
		balance(author, 10500, 0, 5000)
	})
	t.Run("concurrent requests cannot overspend", func(t *testing.T) {
		author := newAuthor()
		pay(source(author, 15000))
		type result struct {
			order *models.PayoutOrder
			err   error
		}
		results := make(chan result, 2)
		for range 2 {
			go func() {
				o, e := repo.CreatePayoutOrder(ctx, author, "test-gateway", dto.CreatePayoutRequest{AmountMinor: 10000, RequestKey: uuid.New()})
				results <- result{o, e}
			}()
		}
		accepted, rejected := 0, 0
		for range 2 {
			r := <-results
			if r.err == nil {
				accepted++
			} else {
				require.ErrorIs(t, r.err, dto.ErrInsufficientBalance)
				require.Nil(t, r.order)
				rejected++
			}
		}
		require.Equal(t, 1, accepted)
		require.Equal(t, 1, rejected)
		balance(author, 4550, 10000, 0)
	})
	t.Run("concurrent repeats reserve once", func(t *testing.T) {
		author := newAuthor()
		pay(source(author, 15000))
		req := dto.CreatePayoutRequest{AmountMinor: 1000, RequestKey: uuid.New()}
		type result struct {
			order *models.PayoutOrder
			err   error
		}
		results := make(chan result, 2)
		for range 2 {
			go func() {
				o, e := repo.CreatePayoutOrder(ctx, author, "test-gateway", req)
				results <- result{o, e}
			}()
		}
		a, b := <-results, <-results
		require.NoError(t, a.err)
		require.NoError(t, b.err)
		require.Equal(t, a.order.ID, b.order.ID)
		balance(author, 13550, 1000, 0)
	})
	t.Run("reserved payout retains amount until confirmed canceled", func(t *testing.T) {
		author := newAuthor()
		pay(source(author, 15000))
		order := withdraw(author, 5000)
		_, err := pool.Exec(
			ctx,
			`
				UPDATE payout_order
				SET status = 'processing', processing_started_at = now()
				WHERE id = $1
			`,
			order.ID,
		)
		require.NoError(t, err)
		update := dto.PayoutUpdate{
			OrderID:        order.ID,
			ExternalID:     uuid.NewString(),
			GatewayID:      "test-gateway",
			AmountMinor:    5000,
			Currency:       "RUB",
			ProviderStatus: "canceled",
		}
		require.NoError(t, repo.UpdatePayout(ctx, update))
		balance(author, 9550, 5000, 0)
		update.Confirmed = true
		require.NoError(t, repo.UpdatePayout(ctx, update))
		balance(author, 14550, 0, 0)
		update.ProviderStatus = "pending"
		require.NoError(t, repo.UpdatePayout(ctx, update))
		balance(author, 14550, 0, 0)
	})
	t.Run("platform covers missing refund funds without future deductions", func(t *testing.T) {
		author := newAuthor()
		incoming := source(author, 15000)
		pay(incoming)
		complete(withdraw(author, 10000), "succeeded")
		balance(author, 4550, 0, 10000)
		require.NoError(t, repo.RefundPaidOrder(ctx, incoming.ID, "test_refund"))
		balance(author, 0, 0, 10000)
		require.NoError(t, repo.RefundPaidOrder(ctx, incoming.ID, "test_refund"))
		balance(author, 0, 0, 10000)
		var covered, debit int64
		require.NoError(t, pool.QueryRow(
			ctx,
			`
				SELECT amount_minor, platform_covered_minor
				FROM author_balance_entry
				WHERE payment_order_id = $1 AND kind = 'refund'
			`,
			incoming.ID,
		).
			Scan(&debit, &covered))
		require.Equal(t, int64(-4550), debit)
		require.Equal(t, int64(10000), covered)
		pay(source(author, 1000))
		balance(author, 970, 0, 10000)
	})
	t.Run("refund respects reserved funds and reversal is idempotent", func(t *testing.T) {
		author := newAuthor()
		incoming := source(author, 15000)
		pay(incoming)
		order := withdraw(author, 10000)
		require.NoError(t, repo.RefundPaidOrder(ctx, incoming.ID, "test_reserved_refund"))
		balance(author, 0, 10000, 0)
		var covered int64
		require.NoError(t, pool.QueryRow(
			ctx,
			`
				SELECT platform_covered_minor
				FROM author_balance_entry
				WHERE payment_order_id = $1 AND kind = 'refund'
			`,
			incoming.ID,
		).
			Scan(&covered))
		require.Equal(t, int64(10000), covered)
		var refundID uuid.UUID
		var paymentID string
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT provider_payment_id
			FROM payment_order
			WHERE id = $1
		`, incoming.ID).
			Scan(&paymentID))
		require.NoError(t, pool.QueryRow(ctx, `
			SELECT id
			FROM refund
			WHERE payment_order_id = $1
		`, incoming.ID).Scan(&refundID))
		update := dto.RefundUpdate{
			RefundID:          refundID,
			Provider:          "yookassa",
			ExternalRefundID:  uuid.NewString(),
			ProviderPaymentID: paymentID,
			AmountMinor:       15000,
			Currency:          "RUB",
			ProviderStatus:    "canceled",
			Confirmed:         true,
		}
		require.NoError(t, repo.UpdateRefund(ctx, update))
		balance(author, 4550, 10000, 0)
		require.NoError(t, repo.UpdateRefund(ctx, update))
		balance(author, 4550, 10000, 0)
		complete(order, "canceled")
		balance(author, 14550, 0, 0)
	})
	t.Run("refund before withdrawal removes net income", func(t *testing.T) {
		author := newAuthor()
		incoming := source(author, 15000)
		pay(incoming)
		require.NoError(t, repo.RefundPaidOrder(ctx, incoming.ID, "test_full_refund"))
		balance(author, 0, 0, 0)
	})
	t.Run("refund and withdrawal serialize on author", func(t *testing.T) {
		author := newAuthor()
		incoming := source(author, 15000)
		pay(incoming)
		type result struct {
			order *models.PayoutOrder
			err   error
		}
		requests := make(chan result, 1)
		refunds := make(chan error, 1)
		go func() {
			o, e := repo.CreatePayoutOrder(ctx, author, "test-gateway", dto.CreatePayoutRequest{AmountMinor: 10000, RequestKey: uuid.New()})
			requests <- result{o, e}
		}()
		go func() {
			refunds <- repo.RefundPaidOrder(ctx, incoming.ID, "concurrent_refund")
		}()
		r := <-requests
		require.NoError(t, <-refunds)
		if r.err != nil {
			require.ErrorIs(t, r.err, dto.ErrInsufficientBalance)
			balance(author, 0, 0, 0)
		} else {
			balance(author, 0, 10000, 0)
		}
		pay(source(author, 1000))
		b, err := repo.GetAuthorBalance(ctx, author)
		require.NoError(t, err)
		require.Equal(t, int64(970), b.AvailableMinor)
		if r.order != nil {
			complete(r.order, "succeeded")
		}
	})
	t.Run("mismatched payment never credits author", func(t *testing.T) {
		author := newAuthor()
		incoming := source(author, 15000)
		refund, err := repo.CompleteSuccessfulPayment(ctx, dto.PaymentToComplete{
			OrderID:            incoming.ID,
			ProviderPaymentID:  uuid.NewString(),
			ProviderStatus:     "succeeded",
			ChargedAmountMinor: 1000,
			ChargedCurrency:    "RUB",
			CompletedAt:        time.Now().UTC(),
		})
		require.NoError(t, err)
		require.True(t, refund)
		balance(author, 0, 0, 0)
	})
	t.Run("small incomes accumulate; withdrawal limits and ownership", func(t *testing.T) {
		author := newAuthor()
		pay(source(author, 100))
		balance(author, 97, 0, 0)
		_, err := repo.CreatePayoutOrder(ctx, author, "test-gateway", dto.CreatePayoutRequest{AmountMinor: 499, RequestKey: uuid.New()})
		require.ErrorIs(t, err, models.ErrPaymentOrderValidation)
		_, err = repo.CreatePayoutOrder(
			ctx,
			author,
			"test-gateway",
			dto.CreatePayoutRequest{AmountMinor: 50000001, RequestKey: uuid.New()},
		)
		require.ErrorIs(t, err, models.ErrPaymentOrderValidation)
		other := newAuthor()
		balance(other, 0, 0, 0)
		_, err = repo.CreatePayoutOrder(ctx, other, "test-gateway", dto.CreatePayoutRequest{AmountMinor: 500, RequestKey: uuid.New()})
		require.ErrorIs(t, err, dto.ErrInsufficientBalance)
		pay(source(author, 1000))
		require.NoError(t, repo.RevokePayoutMethod(ctx, author))
		_, err = repo.CreatePayoutOrder(ctx, author, "test-gateway", dto.CreatePayoutRequest{AmountMinor: 500, RequestKey: uuid.New()})
		require.ErrorIs(t, err, dto.ErrPayoutMethodRequired)
		balance(author, 1067, 0, 0)
	})
	t.Run("claim preserves explicit destination across rebind", func(t *testing.T) {
		author := newAuthor()
		pay(source(author, 15000))
		order := withdraw(author, 1000)
		card.PayoutToken = "other.widget.token"
		require.NoError(t, repo.BindPayoutMethod(ctx, author, "test-gateway", card))
		type result struct {
			orders []*models.PayoutOrder
			err    error
		}
		results := make(chan result, 2)
		for range 2 {
			go func() {
				o, e := repo.ClaimPayoutOrders(ctx, "test-gateway", 100)
				results <- result{o, e}
			}()
		}
		found := 0
		for range 2 {
			res := <-results
			require.NoError(t, res.err)
			for _, o := range res.orders {
				if o.ID == order.ID {
					found++
					require.Equal(t, *order.Token, *o.Token)
				}
			}
		}
		require.Equal(t, 1, found)
		_, err := pool.Exec(ctx, `
			UPDATE payout_order
			SET payout_token = 'substituted'
			WHERE id = $1
		`, order.ID)
		require.Error(t, err)
	})
	t.Run("subscription credit waits for activation", func(t *testing.T) {
		author := newAuthor()
		tier, err := repo.CreateSubscriptionTier(
			ctx,
			author,
			dto.CreateSubscriptionTierRequest{Name: "Test", Description: "Test tier", PriceMinor: 15000},
		)
		require.NoError(t, err)
		_, order, err := repo.CreateSubscriptionWithPayment(ctx, dto.CreateSubscriptionWithPayment{
			ReaderID:           payer,
			AuthorID:           author,
			Action:             "subscribe",
			TierID:             tier.ID,
			ExpectedPriceMinor: 15000,
			RequestKey:         uuid.NewString(),
			Provider:           "yookassa",
		})
		require.NoError(t, err)
		pay(order)
		balance(author, 0, 0, 0)
		for range 2 {
			_, err = repo.ActivateSubscription(ctx, order.ID)
			require.NoError(t, err)
		}
		balance(author, 14550, 0, 0)
	})
	t.Run("commission rounds in integer minor units", func(t *testing.T) {
		author := newAuthor()
		for _, tt := range []struct{ amount, fee, net int64 }{{10000, 300, 9700}, {515, 15, 500}, {514, 15, 499}, {50, 2, 48}} {
			order := source(author, tt.amount)
			var fee, net int64
			require.NoError(t, pool.QueryRow(
				ctx,
				`
				SELECT platform_fee_minor, author_amount_minor
				FROM payment_order
				WHERE id = $1
			`,
				order.ID,
			).
				Scan(&fee, &net))
			require.Equal(t, tt.fee, fee)
			require.Equal(t, tt.net, net)
		}
	})
	t.Run("ledger cannot be edited or deleted", func(t *testing.T) {
		_, err := pool.Exec(ctx, `
			UPDATE author_balance_entry
			SET amount_minor = 0
		`)
		require.Error(t, err)
		_, err = pool.Exec(ctx, `
			DELETE
			FROM author_balance_entry
		`)
		require.Error(t, err)
	})
}
