package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Set MIGRATION_TEST_DSN only for a disposable PostgreSQL database.
func TestDeviceTokensMigrationIntegration(t *testing.T) {
	dsn := os.Getenv("MIGRATION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires a disposable PostgreSQL database via MIGRATION_TEST_DSN")
	}
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer admin.Close()

	schema := fmt.Sprintf("device_tokens_test_%d", time.Now().UnixNano())
	_, err = admin.Exec("CREATE SCHEMA " + pq.QuoteIdentifier(schema))
	require.NoError(t, err)
	defer admin.Exec("DROP SCHEMA " + pq.QuoteIdentifier(schema) + " CASCADE")
	db, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, Up(context.Background(), db))

	script, err := files.ReadFile("sql/00011_device_tokens.sql")
	require.NoError(t, err)
	upAndDown := strings.Split(string(script), "-- +goose Down")
	require.Len(t, upAndDown, 2)
	up := strings.SplitN(upAndDown[0], "-- +goose Up", 2)[1]
	down := upAndDown[1]

	t.Run("new shape", func(t *testing.T) {
		requireDeviceTokenShape(t, db)
	})

	t.Run("deleting a carepartner deletes only their device tokens", func(t *testing.T) {
		gone, kept := newCarepartnerForTokenTest(t, db), newCarepartnerForTokenTest(t, db)
		for _, tc := range []struct {
			hash string
			id   int
		}{{"dt-hash-gone-1", gone}, {"dt-hash-gone-2", gone}, {"dt-hash-kept", kept}} {
			_, err := db.Exec(`INSERT INTO "DeviceToken" (carepartner_id, token_hash) VALUES ($1, $2)`, tc.id, tc.hash)
			require.NoError(t, err)
		}
		_, err := db.Exec(`DELETE FROM "Carepartner" WHERE id = $1`, gone)
		require.NoError(t, err)
		require.Equal(t, 0, deviceTokensOf(t, db, gone))
		require.Equal(t, 1, deviceTokensOf(t, db, kept))
	})

	t.Run("rejects a token for a carepartner that does not exist", func(t *testing.T) {
		_, err := db.Exec(`INSERT INTO "DeviceToken" (carepartner_id, token_hash) VALUES (-1, 'dt-hash-orphan')`)
		require.Error(t, err)
	})

	t.Run("rejects a repeated token hash", func(t *testing.T) {
		id := newCarepartnerForTokenTest(t, db)
		_, err := db.Exec(`INSERT INTO "DeviceToken" (carepartner_id, token_hash) VALUES ($1, 'dt-hash-dup')`, id)
		require.NoError(t, err)
		_, err = db.Exec(`INSERT INTO "DeviceToken" (carepartner_id, token_hash) VALUES ($1, 'dt-hash-dup')`, id)
		require.Error(t, err)
	})

	t.Run("allows at most one active token per carepartner", func(t *testing.T) {
		id := newCarepartnerForTokenTest(t, db)
		// Multiple pending tokens for the same carepartner are allowed.
		_, err := db.Exec(`INSERT INTO "DeviceToken" (carepartner_id, token_hash) VALUES ($1, 'dt-pending-1'), ($1, 'dt-pending-2')`, id)
		require.NoError(t, err)

		// One active token succeeds; a second active unrevoked token is rejected.
		_, err = db.Exec(`INSERT INTO "DeviceToken" (carepartner_id, token_hash, activated_at) VALUES ($1, 'dt-active-1', now())`, id)
		require.NoError(t, err)
		_, err = db.Exec(`INSERT INTO "DeviceToken" (carepartner_id, token_hash, activated_at) VALUES ($1, 'dt-active-2', now())`, id)
		require.Error(t, err)

		// Once the first active token is revoked, a new active token succeeds.
		_, err = db.Exec(`UPDATE "DeviceToken" SET revoked_at = now() WHERE token_hash = 'dt-active-1'`)
		require.NoError(t, err)
		_, err = db.Exec(`INSERT INTO "DeviceToken" (carepartner_id, token_hash, activated_at) VALUES ($1, 'dt-active-2', now())`, id)
		require.NoError(t, err)
	})

	t.Run("DevicePairing.device_token_id references DeviceToken and clears on delete", func(t *testing.T) {
		id := newCarepartnerForTokenTest(t, db)
		var tokenID int
		require.NoError(t, db.QueryRow(
			`INSERT INTO "DeviceToken" (carepartner_id, token_hash) VALUES ($1, 'dt-hash-paired') RETURNING id`,
			id,
		).Scan(&tokenID))

		// Valid token ID succeeds.
		var pairingID int
		require.NoError(t, db.QueryRow(
			`INSERT INTO "DevicePairing" (carepartner_id, pairing_code, expires_at, device_token_id)
			 VALUES ($1, 'DTPAIR', now() + interval '10 minutes', $2) RETURNING id`,
			id, tokenID,
		).Scan(&pairingID))

		// Non-existent token ID is rejected by the foreign key.
		_, err := db.Exec(
			`INSERT INTO "DevicePairing" (carepartner_id, pairing_code, expires_at, device_token_id)
			 VALUES ($1, 'DTBAD1', now() + interval '10 minutes', -1)`,
			id,
		)
		require.Error(t, err)

		// Deleting the DeviceToken sets DevicePairing.device_token_id to NULL.
		_, err = db.Exec(`DELETE FROM "DeviceToken" WHERE id = $1`, tokenID)
		require.NoError(t, err)
		var after sql.NullInt64
		require.NoError(t, db.QueryRow(`SELECT device_token_id FROM "DevicePairing" WHERE id = $1`, pairingID).Scan(&after))
		require.False(t, after.Valid)
	})

	t.Run("down drops the table and up restores it", func(t *testing.T) {
		_, err := db.Exec(down)
		require.NoError(t, err)
		var tables int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM information_schema.tables
			WHERE table_schema = $1 AND table_name = 'DeviceToken'`, schema).Scan(&tables))
		require.Equal(t, 0, tables)
		var cols int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM information_schema.columns
			WHERE table_schema = $1 AND table_name = 'DevicePairing' AND column_name = 'device_token_id'`, schema).Scan(&cols))
		require.Equal(t, 0, cols)

		_, err = db.Exec(up)
		require.NoError(t, err)
		requireDeviceTokenShape(t, db)
	})
}

func requireDeviceTokenShape(t *testing.T, db *sql.DB) {
	t.Helper()
	rows, err := db.Query(`SELECT column_name, data_type, is_nullable FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'DeviceToken' ORDER BY column_name`)
	require.NoError(t, err)
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var name, dataType, nullable string
		require.NoError(t, rows.Scan(&name, &dataType, &nullable))
		got[name] = dataType + "/" + nullable
	}
	require.NoError(t, rows.Err())
	require.Equal(t, map[string]string{
		"id":             "integer/NO",
		"carepartner_id": "integer/NO",
		"token_hash":     "text/NO",
		"created_at":     "timestamp with time zone/NO",
		"activated_at":   "timestamp with time zone/YES",
		"last_seen_at":   "timestamp with time zone/YES",
		"revoked_at":     "timestamp with time zone/YES",
	}, got)

	var indexes int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM pg_indexes WHERE schemaname = current_schema()
		AND tablename = 'DeviceToken' AND indexname IN (
			'DeviceToken_carepartner_id_idx',
			'DeviceToken_token_hash_key',
			'DeviceToken_one_active_per_carepartner_idx'
		)`).Scan(&indexes))
	require.Equal(t, 3, indexes, "lookups by carepartner, token hash, and single-active constraint need their indexes")

	var dataType, nullable string
	require.NoError(t, db.QueryRow(`SELECT data_type, is_nullable FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'DevicePairing' AND column_name = 'device_token_id'`).
		Scan(&dataType, &nullable))
	require.Equal(t, "integer/YES", dataType+"/"+nullable)
}

func newCarepartnerForTokenTest(t *testing.T, db *sql.DB) int {
	t.Helper()
	var id int
	require.NoError(t, db.QueryRow(`INSERT INTO "Carepartner" (name) VALUES ('DeviceToken test') RETURNING id`).Scan(&id))
	return id
}

func deviceTokensOf(t *testing.T, db *sql.DB, carepartnerID int) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM "DeviceToken" WHERE carepartner_id = $1`, carepartnerID).Scan(&n))
	return n
}
