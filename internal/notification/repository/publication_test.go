package repository

import (
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/contracts/publication"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/models"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/notification/usecase"
	"github.com/go-park-mail-ru/2026_2_usage_limit_reached/internal/pkg/testutils"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v5"
	"github.com/stretchr/testify/require"
)

func TestSavePublicationPage(t *testing.T) {
	for _, scenario := range []string{"complete empty", "stale cursor", "insert failure"} {
		t.Run(scenario, func(t *testing.T) {
			pool := testutils.SetupPgxMock(t)

			repo := &Repository{pool: pool, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
			event := models.NotificationEvent{ID: uuid.New(), Type: "post_published", OccurredAt: time.Now()}
			pool.ExpectBeginTx(pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
			pool.ExpectExec("INSERT INTO notification_event").WithArgs(pgx.NamedArgs{"event_id": event.ID, "type": event.Type, "occurred_at": event.OccurredAt, "actor_id": event.ActorID, "post_id": event.PostID}).WillReturnResult(pgxmock.NewResult("INSERT", 1))
			rows := pgxmock.NewRows([]string{"publication_cursor", "publication_completed"})
			if scenario == "stale cursor" {
				rows.AddRow(uuid.New().String(), false)
			} else {
				rows.AddRow("", false)
			}
			pool.ExpectQuery("SELECT COALESCE").WithArgs(event.ID).WillReturnRows(rows)
			var recipients []publication.AudienceRecipient
			switch scenario {
			case "complete empty":
				pool.ExpectExec("UPDATE notification_event SET publication_cursor").
					WithArgs(pgx.NamedArgs{"event_id": event.ID, "next_cursor": "", "completed": true}).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
				pool.ExpectCommit()
				pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
			case "stale cursor":
				pool.ExpectCommit()
				pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
			case "insert failure":
				pool.ExpectExec("UPDATE notification_event SET publication_cursor").WithArgs(pgx.NamedArgs{"event_id": event.ID, "next_cursor": "", "completed": true}).WillReturnError(errors.New("insert failed"))
				pool.ExpectRollback()
				pool.ExpectRollback().WillReturnError(pgx.ErrTxClosed)
			}
			var delivered []uuid.UUID
			var applied bool
			err := repo.WithinTx(t.Context(), func(tx usecase.EventTx) error {
				var saveErr error
				delivered, applied, saveErr = tx.SavePublicationPage(t.Context(), event, "", "", recipients)
				return saveErr
			})
			if scenario == "insert failure" {
				require.ErrorContains(t, err, "insert failed")
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, scenario == "complete empty", applied)
			require.Empty(t, delivered)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}
