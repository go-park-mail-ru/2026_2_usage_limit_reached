package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/payment_provider/yookassa"
	"github.com/google/uuid"
)

func searchTable(resource string) (string, error) {
	switch resource {
	case "payments":
		return "payment_order", nil
	case "refunds":
		return "refund", nil
	case "payouts":
		return "payout_order", nil
	default:
		return "", errors.New("unknown reconciliation resource")
	}
}

func (r *MonetizationRepository) LoadSearch(ctx context.Context, resource string, id uuid.UUID) (*yookassa.SearchCursor, error) {
	table, err := searchTable(resource)
	if err != nil {
		return nil, err
	}
	var cursor *yookassa.SearchCursor
	err = r.pool.QueryRow(ctx, "SELECT search_cursor FROM "+table+" WHERE id = $1", id).Scan(&cursor)
	return cursor, err
}

func (r *MonetizationRepository) SaveSearch(ctx context.Context, resource string, id uuid.UUID, old, next *yookassa.SearchCursor) error {
	table, err := searchTable(resource)
	if err != nil {
		return err
	}
	result, err := r.pool.Exec(ctx, "UPDATE "+table+" SET search_cursor = $2 WHERE id = $1 AND search_cursor IS NOT DISTINCT FROM $3::jsonb", id, next, old)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("search cursor changed for %s", id)
	}
	return nil
}
