package bridgev2

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

type knowsDupIntent struct{ MatrixAPI }

func (knowsDupIntent) SendMessage(context.Context, id.RoomID, event.Type, *event.Content, *MatrixSendExtra) (*mautrix.RespSendEvent, error) {
	return &mautrix.RespSendEvent{EventID: "$m001-second:test"}, nil
}
func (knowsDupIntent) GetMXID() id.UserID   { return "@ghost:test" }
func (knowsDupIntent) IsDoublePuppet() bool { return false }

func TestKnowsSavePartDuplicateLogsExistingRow(t *testing.T) {
	env := newKnowsTestEnv(t)
	var buf bytes.Buffer
	ctx := zerolog.New(&buf).Level(zerolog.DebugLevel).WithContext(context.Background())
	_, err := env.raw.Exec(`INSERT INTO message (bridge_id, id, part_id, mxid, room_id, room_receiver, sender_id, sender_mxid, timestamp, edit_count, metadata)
		VALUES ('test', 'm001', '', '$m001-first:test', 'thread-1', 'login-1', 'u', '', 1000000000, 0, '{}')`)
	require.NoError(t, err)

	_, res := env.portal.sendConvertedMessage(ctx, env.source, "m001", knowsDupIntent{}, "u", &ConvertedMessage{
		Parts: []*ConvertedMessagePart{{
			Type:    event.EventMessage,
			Content: &event.MessageEventContent{MsgType: event.MsgText, Body: "x"},
		}},
	}, time.Unix(1_700_000_000, 0), 0, nil, true)
	require.False(t, res.Success)

	var line map[string]any
	for _, l := range strings.Split(buf.String(), "\n") {
		if strings.Contains(l, "Failed to save message part to database") {
			require.NoError(t, json.Unmarshal([]byte(l), &line))
		}
	}
	require.NotNil(t, line, buf.String())
	require.Equal(t, "warn", line["level"])
	require.NotEmpty(t, line["error"])
	require.Equal(t, true, line["existing_found"])
	require.Equal(t, true, line["existing_same_portal"])
	require.Equal(t, false, line["existing_empty_receiver"])
	require.Equal(t, false, line["existing_fake"])
	require.Equal(t, false, line["existing_same_event"])
	require.Equal(t, true, line["sent_to_matrix"])
}
