package sqlstatestore_test

import (
	"bytes"
	"context"
	"database/sql"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.mau.fi/util/dbutil"

	"maunium.net/go/mautrix/sqlstatestore"
)

func newKnowsTestStore(t *testing.T, upgrade bool) *sqlstatestore.SQLStateStore {
	t.Helper()
	raw, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	// In-memory sqlite loses its schema on a second connection.
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	db, err := dbutil.NewWithDB(raw, "sqlite3")
	require.NoError(t, err)
	store := sqlstatestore.NewSQLStateStore(db, dbutil.NoopLogger, true)
	if upgrade {
		require.NoError(t, store.Upgrade(context.Background()))
	}
	return store
}

func TestIsMembershipCanceledContextIsNotAnError(t *testing.T) {
	const errorLevel = `"level":"error"`

	t.Run("canceled context", func(t *testing.T) {
		store := newKnowsTestStore(t, true)
		var buf bytes.Buffer
		log := zerolog.New(&buf)
		ctx, cancel := context.WithCancel(log.WithContext(context.Background()))
		cancel()

		require.False(t, store.IsInRoom(ctx, "!room:example.com", "@user:example.com"))
		require.NotContains(t, buf.String(), errorLevel)
	})

	t.Run("real fault still logged", func(t *testing.T) {
		store := newKnowsTestStore(t, false)
		var buf bytes.Buffer
		log := zerolog.New(&buf)
		ctx := log.WithContext(context.Background())

		require.False(t, store.IsInRoom(ctx, "!room:example.com", "@user:example.com"))
		out := buf.String()
		require.True(t, strings.Contains(out, errorLevel) && strings.Contains(out, "Failed to get membership"), out)
	})
}
