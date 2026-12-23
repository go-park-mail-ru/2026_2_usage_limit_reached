package repository

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	monetizationcontract "github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/monetization"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/outbox/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *MonetizationRepository) CreateDonationWithPayment(ctx context.Context, req dto.CreateDonationWithPayment) (*models.Donation, *models.PaymentOrder, error) {
	order := &models.PaymentOrder{}
	donation := &models.Donation{
		DonorID:     req.DonorID,
		AuthorID:    req.AuthorID,
		Message:     req.Message,
		IsAnonymous: req.IsAnonymous,
	}

	r.logger.DebugContext(ctx, "executing donation and payment transaction",
		slog.String("op", "create donation with payment"),
		slog.String("author_id", req.AuthorID.String()),
		slog.String("request_key", req.RequestKey),
	)

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var (
			created bool
			err     error
		)
		order, created, err = r.createOrGetPaymentOrder(ctx, tx, dto.CreatePaymentOrder{
			PayerID:             req.DonorID,
			RequestKey:          req.RequestKey,
			Purpose:             string(models.PurposeDonation),
			Origin:              string(models.OriginManual),
			ExpectedAmountMinor: req.AmountMinor,
			Currency:            req.Currency,
			Provider:            req.Provider,
			PaymentMethodID:     req.PaymentMethodID,
			SavePaymentMethod:   req.SavePaymentMethod,
			ExpiresAt:           req.ExpiresAt,
		})
		if err != nil {
			return err
		}

		if !created {
			if err := validateExistingDonationOrder(order, req); err != nil {
				return err
			}
		}

		donation.PaymentOrderID = order.ID
		const insertDonation = `
			INSERT INTO donation (
				payment_order_id, donor_id, author_id, message, is_anonymous, post_id
			)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (payment_order_id) DO NOTHING
			RETURNING created_at, updated_at
		`
		err = tx.QueryRow(ctx, insertDonation, order.ID, req.DonorID, req.AuthorID, req.Message, req.IsAnonymous, req.PostID).
			Scan(&donation.CreatedAt, &donation.UpdatedAt)
		if err == nil {
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			parsedErr := postgres.ParseError(err)
			if errors.Is(parsedErr, postgres.ErrFKViolation) ||
				errors.Is(parsedErr, postgres.ErrCheckViolation) ||
				errors.Is(parsedErr, postgres.ErrUniqViolation) {
				return models.ErrDonationValidation
			}
			return fmt.Errorf("insert donation: %w", err)
		}

		var existingPostID *uuid.UUID
		const getExistingDonation = `
			SELECT donor_id, author_id, message, is_anonymous, post_id, created_at, updated_at
			FROM donation
			WHERE payment_order_id = $1
		`
		err = tx.QueryRow(ctx, getExistingDonation, order.ID).Scan(
			&donation.DonorID, &donation.AuthorID, &donation.Message, &donation.IsAnonymous, &existingPostID,
			&donation.CreatedAt, &donation.UpdatedAt,
		)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrDonationNotFound
			}
			return fmt.Errorf("get existing donation: %w", err)
		}
		if donation.DonorID != req.DonorID ||
			donation.AuthorID != req.AuthorID ||
			!equalOptionalPtr(existingPostID, req.PostID) ||
			!equalOptionalPtr(donation.Message, req.Message) ||
			donation.IsAnonymous != req.IsAnonymous {
			return models.ErrIdempotencyKeyReused
		}
		return nil
	})
	if err != nil {

		return nil, nil, mapCreateDonationError(err)
	}

	return donation, order, nil
}

func mapCreateDonationError(err error) error {
	if errors.Is(err, models.ErrDonationValidation) ||
		errors.Is(err, models.ErrDonationNotFound) ||
		errors.Is(err, models.ErrIdempotencyKeyReused) ||
		errors.Is(err, models.ErrPaymentOrderValidation) {
		return err
	}
	parsedErr := postgres.ParseError(err)
	if errors.Is(parsedErr, postgres.ErrFKViolation) ||
		errors.Is(parsedErr, postgres.ErrCheckViolation) ||
		errors.Is(parsedErr, postgres.ErrUniqViolation) {
		return models.ErrDonationValidation
	}
	return fmt.Errorf("create donation and payment transaction: %w", err)
}

func validateExistingDonationOrder(order *models.PaymentOrder, req dto.CreateDonationWithPayment) error {
	if order.PayerID != req.DonorID ||
		order.Purpose != models.PurposeDonation ||
		order.Origin != models.OriginManual ||
		order.ExpectedAmountMinor != req.AmountMinor ||
		order.Currency != req.Currency ||
		order.Provider != req.Provider ||
		order.SavePaymentMethod != req.SavePaymentMethod ||
		!equalOptionalPtr(order.PaymentMethodID, req.PaymentMethodID) {
		return models.ErrIdempotencyKeyReused
	}
	return nil
}

func (r *MonetizationRepository) GetReceivedDonations(ctx context.Context, authorID uuid.UUID, cursor *dto.DonationCursor, limit int) ([]*models.Donation, error) {
	const query = `
		SELECT
			d.payment_order_id,
			d.donor_id,
			d.author_id,
			d.message,
			d.is_anonymous,
			d.created_at,
			d.updated_at
		FROM donation d
		JOIN payment_order po
			ON po.id = d.payment_order_id
			AND po.status = 'paid'
		WHERE d.author_id = $1
			AND (
				$2::timestamptz IS NULL
				OR (d.created_at, d.payment_order_id) < ($2, $3)
			)
		ORDER BY d.created_at DESC, d.payment_order_id DESC
		LIMIT $4
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get received donations"),
		slog.String("author_id", authorID.String()),
		slog.Int("limit", limit),
		slog.Bool("has_cursor", cursor != nil),
	)

	ts, id := donationCursorArgs(cursor)

	rows, err := r.pool.Query(ctx, query, authorID, ts, id, limit)
	if err != nil {
		return nil, fmt.Errorf("get received donations: %w", err)
	}

	return scanDonations(rows)
}

func (r *MonetizationRepository) GetSentDonations(ctx context.Context, donorID uuid.UUID, cursor *dto.DonationCursor, limit int) ([]*models.Donation, error) {
	const query = `
		SELECT
			payment_order_id,
			donor_id,
			author_id,
			message,
			is_anonymous,
			created_at,
			updated_at
		FROM donation
		WHERE donor_id = $1
		  AND (
				$2::timestamptz IS NULL
				OR (created_at, payment_order_id) < ($2::timestamptz, $3::uuid)
		  )
		ORDER BY created_at DESC, payment_order_id DESC
		LIMIT $4
	`

	r.logger.DebugContext(ctx, "executing query",
		slog.String("op", "get sent donations"),
		slog.String("donor_id", donorID.String()),
		slog.Int("limit", limit),
		slog.Bool("has_cursor", cursor != nil),
	)

	ts, id := donationCursorArgs(cursor)

	rows, err := r.pool.Query(ctx, query, donorID, ts, id, limit)
	if err != nil {
		return nil, fmt.Errorf("get sent donations: %w", err)
	}

	return scanDonations(rows)
}

func donationCursorArgs(cursor *dto.DonationCursor) (*time.Time, *uuid.UUID) {
	if cursor == nil {
		return nil, nil
	}

	return &cursor.CreatedAt, &cursor.DonationID
}

func scanDonations(rows pgx.Rows) ([]*models.Donation, error) {
	defer rows.Close()

	donations := make([]*models.Donation, 0)

	for rows.Next() {
		donation := &models.Donation{}

		if err := rows.Scan(
			&donation.PaymentOrderID,
			&donation.DonorID,
			&donation.AuthorID,
			&donation.Message,
			&donation.IsAnonymous,
			&donation.CreatedAt,
			&donation.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan donation: %w", err)
		}

		donations = append(donations, donation)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate donations: %w", err)
	}

	return donations, nil
}

func (r *MonetizationRepository) enqueueDonationReceived(ctx context.Context, tx pgx.Tx, order models.PaymentOrder) error {
	const query = `
		SELECT author_id, is_anonymous, statement_timestamp()
		FROM donation
		WHERE payment_order_id = $1`

	payload := monetizationcontract.DonationReceived{
		AmountMinor: order.ExpectedAmountMinor,
		Currency:    order.Currency,
	}

	var occurredAt time.Time
	if err := tx.QueryRow(ctx, query, order.ID).Scan(&payload.AuthorID, &payload.IsAnonymous, &occurredAt); err != nil {
		return fmt.Errorf("get donation notification details: %w", err)
	}
	if !payload.IsAnonymous {
		payload.DonorID = &order.PayerID
	}

	if _, err := r.outbox.Enqueue(ctx, tx, outbox.EventToEnqueue{
		Type: payload.EventType(), OccurredAt: occurredAt, Payload: payload,
	}); err != nil {
		return fmt.Errorf("enqueue donation received event: %w", err)
	}

	return nil
}
