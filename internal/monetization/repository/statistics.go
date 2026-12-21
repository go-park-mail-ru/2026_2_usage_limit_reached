package repository

import (
	"context"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/util"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	firstSubscriptionsQuery = `
		WITH first_subscriptions AS (
			SELECT DISTINCT ON (s.user_id)
				s.user_id, sp.post_id,
				GREATEST(sp.period_start, sp.activation_processed_at) AS started_at
			FROM subscription_period sp
			JOIN subscription s ON s.id = sp.subscription_id
			JOIN billing_plan bp ON bp.id = sp.billing_plan_id
			JOIN subscription_type st ON st.id = bp.subscription_type_id
			JOIN payment_order po ON po.id = sp.payment_order_id
			WHERE st.author_id = $1 AND po.status = 'paid'
				AND sp.activation_processed_at IS NOT NULL
				AND (sp.revoked_at IS NULL OR sp.revoked_at > GREATEST(sp.period_start, sp.activation_processed_at))
			ORDER BY s.user_id, started_at, sp.payment_order_id
		)
	`

	postDonationsQuery = `
		SELECT d.post_id, SUM(e.amount_minor)::bigint AS amount_minor
		FROM donation d
		JOIN payment_order po ON po.id = d.payment_order_id
		JOIN author_balance_entry e ON e.payment_order_id = po.id
			AND e.author_id = d.author_id AND e.kind = 'income'
		WHERE d.author_id = $1
			AND po.status = 'paid' AND po.provider_status = 'succeeded'
			AND po.paid_at >= $2 AND po.paid_at < $3
			AND NOT EXISTS (SELECT 1 FROM refund r WHERE r.payment_order_id = po.id)
	`
)

func (r *MonetizationRepository) GetAuthorIncome(ctx context.Context, req dto.AuthorStatisticsRequest, groupBy string) (*dto.AuthorIncomeData, error) {
	const query = `
		SELECT date_trunc($5::text, po.paid_at AT TIME ZONE $4)::date AS bucket,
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

func (r *MonetizationRepository) GetPostStatisticsByIDs(ctx context.Context, req dto.PostStatisticsRequest) ([]dto.PostStatistics, error) {
	donations, err := r.getPostDonations(ctx, req)
	if err != nil {
		return nil, err
	}

	subscribers, err := r.getPostNewSubscribers(ctx, req)
	if err != nil {
		return nil, err
	}

	statistics := make([]dto.PostStatistics, 0, len(req.PostIDs))
	for _, postID := range req.PostIDs {
		amount := donations[postID]
		count := subscribers[postID]
		statistics = append(statistics, dto.PostStatistics{
			PostID:              postID,
			DonationsMinor:      &amount,
			NewSubscribersCount: &count,
		})
	}
	return statistics, nil
}

func (r *MonetizationRepository) getPostDonations(ctx context.Context, req dto.PostStatisticsRequest) (map[uuid.UUID]int64, error) {
	const query = postDonationsQuery + `
			AND d.post_id = ANY($4::uuid[])
		GROUP BY d.post_id
	`

	rows, err := r.pool.Query(ctx, query, req.AuthorID, req.From, req.To, req.PostIDs)
	if err != nil {
		return nil, fmt.Errorf("get post donations: query: %w", err)
	}
	defer rows.Close()

	donations := make(map[uuid.UUID]int64)
	for rows.Next() {
		var (
			postID uuid.UUID
			amount int64
		)
		if err := rows.Scan(&postID, &amount); err != nil {
			return nil, fmt.Errorf("get post donations: scan: %w", err)
		}
		donations[postID] = amount
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get post donations: rows: %w", err)
	}
	return donations, nil
}

func (r *MonetizationRepository) getPostNewSubscribers(ctx context.Context, req dto.PostStatisticsRequest) (map[uuid.UUID]int64, error) {
	const query = firstSubscriptionsQuery + `
		SELECT post_id, COUNT(*)::bigint
		FROM first_subscriptions
		WHERE post_id = ANY($2::uuid[]) AND started_at >= $3 AND started_at < $4
		GROUP BY post_id
	`

	rows, err := r.pool.Query(ctx, query, req.AuthorID, req.PostIDs, req.From, req.To)
	if err != nil {
		return nil, fmt.Errorf("get post new subscribers: query: %w", err)
	}
	defer rows.Close()

	subscribers := make(map[uuid.UUID]int64)
	for rows.Next() {
		var (
			postID uuid.UUID
			count  int64
		)
		if err := rows.Scan(&postID, &count); err != nil {
			return nil, fmt.Errorf("get post new subscribers: scan: %w", err)
		}
		subscribers[postID] = count
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get post new subscribers: rows: %w", err)
	}
	return subscribers, nil
}

func authorPostPageQuery(ascending bool) string {
	order, comparison := "DESC", "<"
	if ascending {
		order, comparison = "ASC", ">"
	}
	return `
		, statistics AS (
			SELECT p.post_id, COALESCE(t.value, 0) AS value
			FROM author_post p
			LEFT JOIN totals t ON t.post_id = p.post_id
			WHERE p.author_id = $1
		)
		SELECT post_id, value
		FROM statistics
		WHERE $4::bigint IS NULL OR value ` + comparison + ` $4
			OR (value = $4 AND post_id < $5::uuid)
		ORDER BY value ` + order + `, post_id DESC
		LIMIT $6
	`
}

func (r *MonetizationRepository) GetPostStatisticsByDonations(ctx context.Context, req dto.PostStatisticsRequest, limit int) ([]dto.PostStatistics, error) {
	query := `
		WITH totals(post_id, value) AS (` + postDonationsQuery + `
			AND d.post_id IS NOT NULL
			GROUP BY d.post_id
		)` + authorPostPageQuery(req.Sort == dto.PostStatisticsSortDonationsAsc)

	var (
		amount *int64
		postID *uuid.UUID
	)
	if req.After != nil {
		amount, postID = &req.After.Value, &req.After.PostID
	}

	rows, err := r.pool.Query(ctx, query, req.AuthorID, req.From, req.To, amount, postID, limit)
	if err != nil {
		return nil, fmt.Errorf("get post statistics by donations: query: %w", err)
	}
	defer rows.Close()

	statistics := make([]dto.PostStatistics, 0, limit)
	postIDs := make([]uuid.UUID, 0, limit)
	for rows.Next() {
		item := dto.PostStatistics{DonationsMinor: new(int64)}
		if err := rows.Scan(&item.PostID, item.DonationsMinor); err != nil {
			return nil, fmt.Errorf("get post statistics by donations: scan: %w", err)
		}
		statistics = append(statistics, item)
		postIDs = append(postIDs, item.PostID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get post statistics by donations: rows: %w", err)
	}
	rows.Close()

	if len(statistics) == 0 {
		return statistics, nil
	}

	req.PostIDs = postIDs
	subscribers, err := r.getPostNewSubscribers(ctx, req)
	if err != nil {
		return nil, err
	}

	for i := range statistics {
		count := subscribers[statistics[i].PostID]
		statistics[i].NewSubscribersCount = &count
	}
	return statistics, nil
}

func (r *MonetizationRepository) GetPostStatisticsBySubscribers(ctx context.Context, req dto.PostStatisticsRequest, limit int) ([]dto.PostStatistics, error) {
	query := firstSubscriptionsQuery + `
		, totals(post_id, value) AS (
			SELECT post_id, COUNT(*)
			FROM first_subscriptions
			WHERE post_id IS NOT NULL AND started_at >= $2 AND started_at < $3
			GROUP BY post_id
		)` + authorPostPageQuery(req.Sort == dto.PostStatisticsSortSubscribersAsc)

	var (
		count  *int64
		postID *uuid.UUID
	)
	if req.After != nil {
		count, postID = &req.After.Value, &req.After.PostID
	}

	rows, err := r.pool.Query(ctx, query, req.AuthorID, req.From, req.To, count, postID, limit)
	if err != nil {
		return nil, fmt.Errorf("get post statistics by subscribers: query: %w", err)
	}
	defer rows.Close()

	statistics := make([]dto.PostStatistics, 0, limit)
	postIDs := make([]uuid.UUID, 0, limit)
	for rows.Next() {
		item := dto.PostStatistics{NewSubscribersCount: new(int64)}
		if err := rows.Scan(&item.PostID, item.NewSubscribersCount); err != nil {
			return nil, fmt.Errorf("get post statistics by subscribers: scan: %w", err)
		}
		statistics = append(statistics, item)
		postIDs = append(postIDs, item.PostID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get post statistics by subscribers: rows: %w", err)
	}
	rows.Close()

	if len(statistics) == 0 {
		return statistics, nil
	}

	req.PostIDs = postIDs
	donations, err := r.getPostDonations(ctx, req)
	if err != nil {
		return nil, err
	}

	for i := range statistics {
		amount := donations[statistics[i].PostID]
		statistics[i].DonationsMinor = &amount
	}
	return statistics, nil
}

func (r *MonetizationRepository) RegisterAuthorPost(ctx context.Context, authorID, postID uuid.UUID) error {
	const query = `
		INSERT INTO author_post (author_id, post_id)
		VALUES ($1, $2)
		ON CONFLICT (post_id) DO NOTHING
	`
	if _, err := r.pool.Exec(ctx, query, authorID, postID); err != nil {
		return fmt.Errorf("insert author post: %w", err)
	}
	return nil
}

func (r *MonetizationRepository) GetAuthorSubscribersStatistics(ctx context.Context, req dto.AuthorStatisticsRequest, groupBy string) ([]dto.SubscriberChange, map[uuid.UUID]*models.SubscriptionTier, int64, error) {
	var (
		changes []dto.SubscriberChange
		tiers   map[uuid.UUID]*models.SubscriptionTier
		count   int64
	)

	err := pgx.BeginTxFunc(ctx, r.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		var err error
		changes, err = getSubscriberChanges(ctx, tx, req, groupBy)
		if err != nil {
			return err
		}

		count, err = getNewSubscribersCount(ctx, tx, req)
		if err != nil || len(changes) == 0 {
			return err
		}

		ids := make([]uuid.UUID, 0)
		for _, change := range changes {
			if len(ids) == 0 || ids[len(ids)-1] != change.TierID {
				ids = append(ids, change.TierID)
			}
		}

		tiers, err = getSubscriptionTiersByIDs(ctx, tx, ids)
		return err
	})
	return changes, tiers, count, err
}

func getSubscriberChanges(ctx context.Context, tx pgx.Tx, req dto.AuthorStatisticsRequest, groupBy string) ([]dto.SubscriberChange, error) {
	// каждую активацию и завершение подписки возвращаем как событие с +1 или -1 соответственно
	const query = `
		WITH periods AS (
			SELECT st.id AS tier_id,
				GREATEST(sp.period_start, sp.activation_processed_at) AS started_at,
				LEAST(sp.revoked_at, compute_subscription_period_end(sp.period_start, bp.interval_unit, bp.interval_count)) AS ended_at
			FROM subscription_period sp
			JOIN billing_plan bp ON bp.id = sp.billing_plan_id
			JOIN subscription_type st ON st.id = bp.subscription_type_id
			JOIN payment_order po ON po.id = sp.payment_order_id
			WHERE st.author_id = $1 AND po.status = 'paid'
				AND sp.activation_processed_at IS NOT NULL AND sp.period_start < $3
		)
		SELECT tier_id,
			CASE WHEN event_at >= $2 THEN date_trunc($5::text, event_at AT TIME ZONE $4)::date END AS bucket,
			SUM(delta)
		FROM periods
		CROSS JOIN LATERAL (VALUES (started_at, 1), (ended_at, -1)) AS events(event_at, delta)
		WHERE started_at < ended_at AND ended_at >= $2 AND started_at >= $6
			AND event_at < $3
		GROUP BY tier_id, bucket
		ORDER BY tier_id
	`

	rows, err := tx.Query(ctx, query, req.AuthorID, req.From, req.To, req.Timezone, groupBy, req.AuthorCreatedAt)
	if err != nil {
		return nil, fmt.Errorf("get subscriber changes: %w", err)
	}
	defer rows.Close()

	changes := make([]dto.SubscriberChange, 0)
	for rows.Next() {
		var change dto.SubscriberChange
		if err := rows.Scan(&change.TierID, &change.Date, &change.Change); err != nil {
			return nil, fmt.Errorf("get subscriber changes: scan: %w", err)
		}
		changes = append(changes, change)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get subscriber changes: rows: %w", err)
	}
	return changes, nil
}

func getNewSubscribersCount(ctx context.Context, tx pgx.Tx, req dto.AuthorStatisticsRequest) (int64, error) {
	const query = firstSubscriptionsQuery + `
		SELECT COUNT(*) FROM first_subscriptions
		WHERE started_at >= $2 AND started_at < $3
	`

	var count int64
	if err := tx.QueryRow(ctx, query, req.AuthorID, req.From, req.To).Scan(&count); err != nil {
		return 0, fmt.Errorf("get new subscribers count: %w", err)
	}
	return count, nil
}

func (r *MonetizationRepository) UpdateSubscriberNickname(ctx context.Context, userID uuid.UUID, nickname string) error {
	const query = `UPDATE subscriber_profile SET nickname = $2 WHERE user_id = $1 AND nickname <> $2`
	if _, err := r.pool.Exec(ctx, query, userID, nickname); err != nil {
		return fmt.Errorf("update subscriber nickname: %w", err)
	}
	return nil
}

func (r *MonetizationRepository) GetActiveSubscribers(ctx context.Context, authorID uuid.UUID, params dto.ActiveSubscribersParams, after *dto.ActiveSubscribersCursor, limit int) ([]dto.ActiveSubscriber, error) {
	const base = `
		SELECT p.user_id, p.username, p.nickname, st.id, st.name,
			CASE WHEN st.retired_at IS NULL THEN 'open' ELSE 'archived' END,
			started.subscribed_at, bp.amount_minor
		FROM subscription s
		JOIN subscriber_profile p ON p.user_id = s.user_id
		JOIN subscription_period sp ON sp.subscription_id = s.id
		JOIN payment_order po ON po.id = sp.payment_order_id
		JOIN billing_plan bp ON bp.id = sp.billing_plan_id
		JOIN subscription_type st ON st.id = bp.subscription_type_id
		JOIN LATERAL (
			SELECT GREATEST(purchase.period_start, purchase.activation_processed_at) AS subscribed_at
			FROM subscription_period purchase
			JOIN payment_order payment ON payment.id = purchase.payment_order_id
			WHERE purchase.subscription_id = s.id AND purchase.request_action = 'subscribe'
				AND payment.status = 'paid' AND purchase.activation_processed_at IS NOT NULL
				AND (purchase.revoked_at IS NULL OR purchase.revoked_at > GREATEST(purchase.period_start, purchase.activation_processed_at))
			ORDER BY subscribed_at DESC
			LIMIT 1
		) started ON TRUE
		WHERE st.author_id = $1 AND s.status = 'active' AND po.status = 'paid'
			AND sp.revoked_at IS NULL AND sp.activation_processed_at <= now() AND sp.period_start <= now()
			AND compute_subscription_period_end(sp.period_start, bp.interval_unit, bp.interval_count) > now()
			AND ($2::text IS NULL OR p.username ILIKE $2 OR p.nickname ILIKE $2)
	`
	var search *string
	if params.Query != "" {
		pattern := "%" + util.EscapeLike(params.Query) + "%"
		search = &pattern
	}
	query := base
	args := []any{authorID, search, limit}
	condition, order := activeSubscribersOrder(params.Sort)

	if after != nil {
		query += " AND (" + condition + ")"
		args = append(args, after.SubscribedAt, after.UserID)
		if params.Sort == dto.SubscriberSortTierAsc || params.Sort == dto.SubscriberSortTierDesc {
			args = append(args, after.PriceMinor)
		}
	}
	query += " ORDER BY " + order + " LIMIT $3"

	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("get active subscribers: query: %w", err)
	}
	defer rows.Close()

	items := make([]dto.ActiveSubscriber, 0, limit)
	for rows.Next() {
		var item dto.ActiveSubscriber
		if err := rows.Scan(
			&item.User.ID,
			&item.User.Username,
			&item.User.Nickname,
			&item.Tier.ID,
			&item.Tier.Name,
			&item.Tier.Status,
			&item.SubscribedAt,
			&item.PriceMinor,
		); err != nil {
			return nil, fmt.Errorf("get active subscribers: scan: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("get active subscribers: rows: %w", err)
	}
	return items, nil
}

func activeSubscribersOrder(sort string) (condition, order string) {
	const (
		newerFirst = "subscribed_at DESC, p.user_id ASC"
		afterNew   = "subscribed_at < $4 OR (subscribed_at = $4 AND p.user_id > $5)"
	)
	switch sort {
	case dto.SubscriberSortOld:
		return "(subscribed_at, p.user_id) > ($4, $5)", "subscribed_at ASC, p.user_id ASC"
	case dto.SubscriberSortTierAsc:
		return "bp.amount_minor > $6 OR (bp.amount_minor = $6 AND (" + afterNew + "))", "bp.amount_minor ASC, " + newerFirst
	case dto.SubscriberSortTierDesc:
		return "bp.amount_minor < $6 OR (bp.amount_minor = $6 AND (" + afterNew + "))", "bp.amount_minor DESC, " + newerFirst
	default:
		return afterNew, newerFirst
	}
}
