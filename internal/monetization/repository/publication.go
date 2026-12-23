package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/google/uuid"
)

func (r *MonetizationRepository) ResolvePublicationAudience(ctx context.Context, authorID uuid.UUID, publishedAt time.Time, requiredTierID *uuid.UUID, handleBatch func([]publication.AudienceRecipient) error) error {
	const query = `
		WITH tier_prices AS (
			SELECT DISTINCT ON (st.id) st.id, bp.amount_minor
			FROM subscription_type st
			JOIN billing_plan bp ON bp.subscription_type_id = st.id
			WHERE st.author_id = $1 AND bp.interval_unit = 'day'
			  AND bp.interval_count = 30 AND bp.currency = 'RUB'
			ORDER BY st.id, bp.retired_at NULLS FIRST, bp.created_at DESC, bp.id DESC
		), active AS (
			SELECT DISTINCT ON (s.user_id) s.user_id, bp.subscription_type_id AS tier_id
			FROM subscription_period_with_end spe
			JOIN subscription s ON s.id = spe.subscription_id
			JOIN billing_plan bp ON bp.id = spe.billing_plan_id
			JOIN subscription_type st ON st.id = bp.subscription_type_id
			WHERE st.author_id = $1 AND s.user_id <> $1 AND spe.revoked_at IS NULL
			  AND spe.period_start <= $2 AND spe.period_end > $2
			ORDER BY s.user_id, spe.period_start DESC, spe.created_at DESC, s.id DESC
		)
		SELECT active.user_id, $3::uuid IS NULL OR COALESCE(current.amount_minor >= required.amount_minor, false)
		FROM active
		LEFT JOIN tier_prices current ON current.id = active.tier_id
		LEFT JOIN tier_prices required ON required.id = $3
		ORDER BY active.user_id`

	rows, err := r.pool.Query(ctx, query, authorID, publishedAt, requiredTierID)
	if err != nil {
		return fmt.Errorf("resolve publication audience: %w", err)
	}
	defer rows.Close()

	recipients := make([]publication.AudienceRecipient, 0, publication.AudienceBatchSize)
	for rows.Next() {
		var recipient publication.AudienceRecipient
		if err := rows.Scan(&recipient.RecipientID, &recipient.AccessibleAtPublication); err != nil {
			return fmt.Errorf("read publication audience: %w", err)
		}

		recipients = append(recipients, recipient)
		if len(recipients) == publication.AudienceBatchSize {
			if err := handleBatch(recipients); err != nil {
				return err
			}
			recipients = recipients[:0]
		}
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf("read publication audience: %w", err)
	}
	if len(recipients) > 0 {
		return handleBatch(recipients)
	}

	return nil
}
