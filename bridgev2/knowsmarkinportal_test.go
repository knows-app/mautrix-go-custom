package bridgev2

import (
	"bytes"
	"context"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.mau.fi/util/exsync"

	"maunium.net/go/mautrix/bridgev2/networkid"
)

func knowsUserPortalRows(t *testing.T, env *knowsTestEnv) int {
	t.Helper()
	var n int
	require.NoError(t, env.raw.QueryRow(`SELECT COUNT(*) FROM user_portal`).Scan(&n))
	return n
}

func TestKnowsMarkInPortalOfDeletedPortalIsNotAnError(t *testing.T) {
	env := newKnowsTestEnv(t)
	env.source.inPortalCache = exsync.NewSet[networkid.PortalKey]()
	env.portal.cancelBackground()
	var buf bytes.Buffer
	log := zerolog.New(&buf)
	ctx := log.WithContext(env.portal.backgroundCtx)

	env.source.MarkInPortal(ctx, env.portal)

	require.NotContains(t, buf.String(), `"level":"error"`)
	require.False(t, env.source.inPortalCache.Has(env.portal.PortalKey))
	require.Equal(t, 0, knowsUserPortalRows(t, env))
}

func TestKnowsMarkInPortalOfLivePortalCreatesRow(t *testing.T) {
	env := newKnowsTestEnv(t)
	env.source.inPortalCache = exsync.NewSet[networkid.PortalKey]()
	_, err := env.raw.Exec(`INSERT INTO "user" (bridge_id, mxid) VALUES ('test', '@user:test')`)
	require.NoError(t, err)
	_, err = env.raw.Exec(`INSERT INTO user_login (bridge_id, user_mxid, id, remote_name, metadata) VALUES ('test', '@user:test', 'login-1', '', '{}')`)
	require.NoError(t, err)
	env.portal.MXID = ""
	var buf bytes.Buffer
	ctx := zerolog.New(&buf).WithContext(context.Background())

	env.source.MarkInPortal(ctx, env.portal)

	require.NotContains(t, buf.String(), `"level":"error"`)
	require.True(t, env.source.inPortalCache.Has(env.portal.PortalKey))
	require.Equal(t, 1, knowsUserPortalRows(t, env))
}
