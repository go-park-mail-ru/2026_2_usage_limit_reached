package repository

import (
	"context"
	"testing"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/dto"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/monetization/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

func TestMonetizationRepository_GetPaymentMethodByIDForUser(t *testing.T) {
	for _, found := range []bool{false, true} {
		t.Run(map[bool]string{false: "foreign or disabled method", true: "own active method"}[found], func(t *testing.T) {
			repo, pool := newPaymentRepositoryTest(t)
			id := uuid.New()
			expectation := pool.ExpectQuery(`FROM payment_method WHERE id = \$1 AND user_id = \$2 AND disabled_at IS NULL`).WithArgs(id, repoTestPayerID)
			if found {
				expectation.WillReturnRows(repoMethodRow(id, repoTestPayerID, dto.PaymentMethodInfo{ProviderMethodID: "own-token", MethodType: "bank_card"}))
			} else {
				expectation.WillReturnError(pgx.ErrNoRows)
			}
			method, err := repo.GetPaymentMethodByIDForUser(context.Background(), repoTestPayerID, id)
			if found {
				require.NoError(t, err)
				require.Equal(t, id, method.ID)
			} else {
				require.ErrorIs(t, err, models.ErrPaymentMethodNotFound)
			}
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}
