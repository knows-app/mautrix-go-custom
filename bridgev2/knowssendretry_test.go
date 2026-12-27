package bridgev2

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

type knowsRetryIntent struct {
	MatrixAPI
	fail  []bool
	calls []string
}

func (i *knowsRetryIntent) SendMessage(_ context.Context, _ id.RoomID, _ event.Type, _ *event.Content, extra *MatrixSendExtra) (*mautrix.RespSendEvent, error) {
	n := len(i.calls)
	i.calls = append(i.calls, extra.TransactionID)
	if i.fail[n] {
		return nil, mautrix.HTTPError{
			Response:  &http.Response{StatusCode: 500},
			RespError: &mautrix.RespError{ErrCode: "M_UNKNOWN", Err: "internal error", StatusCode: 500},
		}
	}
	return &mautrix.RespSendEvent{EventID: "$retried:test"}, nil
}
func (*knowsRetryIntent) GetMXID() id.UserID   { return "@ghost:test" }
func (*knowsRetryIntent) IsDoublePuppet() bool { return false }

func TestKnowsRemoteSendRetriesHomeserver500(t *testing.T) {
	old := knowsSendRetryDelay
	knowsSendRetryDelay = 0
	t.Cleanup(func() { knowsSendRetryDelay = old })
	msg := func() *ConvertedMessage {
		return &ConvertedMessage{Parts: []*ConvertedMessagePart{{
			Type:    event.EventMessage,
			Content: &event.MessageEventContent{MsgType: event.MsgText, Body: "x"},
		}}}
	}
	ts := time.Unix(1_700_000_000, 0)

	t.Run("transient", func(t *testing.T) {
		env := newKnowsTestEnv(t)
		intent := &knowsRetryIntent{fail: []bool{true, false}}
		_, res := env.portal.sendConvertedMessage(context.Background(), env.source, "m1", intent, "u", msg(), ts, 0, nil, true)
		require.True(t, res.Success)
		require.Len(t, intent.calls, 2)
		require.NotEmpty(t, intent.calls[0])
		require.Equal(t, intent.calls[0], intent.calls[1])
		rows, err := env.portal.Bridge.DB.Message.GetAllPartsByID(context.Background(), env.portal.Receiver, "m1")
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, id.EventID("$retried:test"), rows[0].MXID)
	})

	t.Run("persistent", func(t *testing.T) {
		env := newKnowsTestEnv(t)
		var buf bytes.Buffer
		ctx := zerolog.New(&buf).Level(zerolog.DebugLevel).WithContext(context.Background())
		intent := &knowsRetryIntent{fail: []bool{true, true}}
		_, res := env.portal.sendConvertedMessage(ctx, env.source, "m1", intent, "u", msg(), ts, 0, nil, true)
		require.False(t, res.Success)
		require.Len(t, intent.calls, 2)
		var level string
		for _, l := range strings.Split(buf.String(), "\n") {
			if strings.Contains(l, "Failed to send message part to Matrix") {
				var line map[string]any
				require.NoError(t, json.Unmarshal([]byte(l), &line))
				level, _ = line["level"].(string)
			}
		}
		require.Equal(t, "error", level, buf.String())
	})
}
