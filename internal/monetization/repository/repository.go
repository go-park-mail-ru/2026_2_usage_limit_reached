package repository

import (
	"log/slog"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/outbox/postgres"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/pkg/postgres"
)

const OutboxTable = "monetization_event_outbox"

type MonetizationRepository struct {
	commissionBPS int
	pool          postgres.DB
	logger        *slog.Logger
	outbox        *outbox.Writer
}

func NewMonetizationRepository(db *postgres.DBClient, logger *slog.Logger, commissionBPS int) *MonetizationRepository {
	return &MonetizationRepository{
		pool:          db.Pool,
		commissionBPS: commissionBPS,
		logger:        logger,
		outbox:        outbox.NewWriter(OutboxTable),
	}
}

func equalOptionalPtr[T comparable](stored, requested *T) bool {
	if stored == nil || requested == nil {
		return stored == nil && requested == nil
	}
	return *stored == *requested
}
