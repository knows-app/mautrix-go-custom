package bridgev2

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

type reactionSendFailsBot struct{ knowsFakeBot }

func (reactionSendFailsBot) SendMessage(context.Context, id.RoomID, event.Type, *event.Content, *MatrixSendExtra) (*mautrix.RespSendEvent, error) {
	return nil, knowsMatrixError(500, "M_UNKNOWN")
}

// A failed reaction send that handleSingleEvent reports is one issue: the log line next to the report is a
// warning. Callers that report nothing keep the error line.
func TestKnowsRemoteReactionSendFailureIsReportedOnce(t *testing.T) {
	const msg = "Failed to send reaction to Matrix"
	target := &database.Message{ID: "m1", MXID: "$m1:test"}
	send := func(env *knowsTestEnv, ctx context.Context, logContext func(*zerolog.Event) *zerolog.Event) EventHandlingResult {
		return env.portal.sendConvertedReaction(ctx, "u1", reactionSendFailsBot{}, target, "", "👍", time.Now(), nil, nil, logContext)
	}
	lineWith := func(logs string) string {
		for _, l := range strings.Split(logs, "\n") {
			if strings.Contains(l, msg) {
				return l
			}
		}
		return ""
	}

	t.Run("remote reaction", func(t *testing.T) {
		env := newKnowsTestEnv(t)
		rec := recordFailures(t)
		ctx := rec.ctx()
		res := send(env, ctx, nil)
		reportReceiveFailure(ctx, RemoteEventReaction, res)
		require.False(t, res.Success)
		require.Error(t, res.Error)
		require.Len(t, rec.got, 1)
		require.Equal(t, "receive_failed", rec.got[0].event)
		require.Equal(t, "reaction", rec.got[0].attrs["step"])
		require.Equal(t, "M_UNKNOWN", rec.got[0].attrs["errcode"])
		require.Contains(t, lineWith(rec.logs.String()), `"level":"warn"`)
		require.NotContains(t, rec.logs.String(), `"level":"error"`)
	})

	t.Run("reaction sync", func(t *testing.T) {
		env := newKnowsTestEnv(t)
		rec := recordFailures(t)
		res := send(env, rec.ctx(), func(e *zerolog.Event) *zerolog.Event { return e.Str("sync", "x") })
		require.False(t, res.Success)
		require.Contains(t, lineWith(rec.logs.String()), `"level":"error"`)
	})
}
