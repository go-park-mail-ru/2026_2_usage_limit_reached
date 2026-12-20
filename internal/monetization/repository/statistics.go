package repository

import (
	"context"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
)

func (r *MonetizationRepository) GetAuthorIncome(ctx context.Context, req dto.AuthorIncomeRequest, groupBy string) (*dto.AuthorIncomeData, error) {
	const query = `
		SELECT date_trunc($5::text, po.paid_at AT TIME ZONE $4)::date::text AS bucket,
			COALESCE(SUM(e.amount_minor) FILTER (WHERE po.purpose = 'subscription_period'), 0)::bigint AS subscriptions_minor,
			COALESCE(SUM(e.amount_minor) FILTER (WHERE po.purpose = 'donation' AND d.post_id IS NOT NULL), 0)::bigint AS post_donations_minor,
			COALESCE(SUM(e.amount_minor) FILTER (WHERE po.purpose = 'donation' AND d.post_id IS NULL), 0)::bigint AS profile_donations_minor
		FROM author_balance_entry e
		JOIN payment_order po ON po.id = e.payment_order_id
		LEFT JOIN donation d ON d.payment_order_id = po.id
		LEFT JOIN subscription_period sp ON sp.payment_order_id = po.id
		LEFT JOIN billing_plan bp ON bp.id = sp.billing_plan_id
		LEFT JOIN subscription_type st ON st.id = bp.subscription_type_id
		WHERE e.author_id = $1 AND e.kind = 'income'
			AND po.status = 'paid' AND po.provider_status = 'succeeded'
			AND po.paid_at >= GREATEST($2::timestamptz, $6::timestamptz)
			AND po.paid_at < $3::timestamptz
			AND (
				(po.purpose = 'donation' AND d.author_id = e.author_id)
				OR (po.purpose = 'subscription_period' AND st.author_id = e.author_id
					AND sp.activation_processed_at IS NOT NULL)
			)
			AND NOT EXISTS (SELECT 1 FROM refund r WHERE r.payment_order_id = po.id)
		GROUP BY bucket
		ORDER BY bucket
	`

	rows, err := r.pool.Query(ctx, query, req.AuthorID, req.From, req.To, req.Timezone, groupBy, req.AuthorCreatedAt)
	if err != nil {
		return nil, fmt.Errorf("get author income: query: %w", err)
	}
	defer rows.Close()

	result := &dto.AuthorIncomeData{Buckets: make([]dto.IncomeBucket, 0)}
	for rows.Next() {
		var bucket dto.IncomeBucket
		if err := rows.Scan(
			&bucket.Date,
			&bucket.SubscriptionsMinor,
			&bucket.PostDonationsMinor,
			&bucket.ProfileDonationsMinor,
		); err != nil {
			return nil, fmt.Errorf("get author income: scan: %w", err)
		}
		bucket.DonationsMinor = bucket.PostDonationsMinor + bucket.ProfileDonationsMinor // общая сумма дохода с донатов
		result.Buckets = append(result.Buckets, bucket)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get author income: rows: %w", err)
	}
	return result, nil
}
