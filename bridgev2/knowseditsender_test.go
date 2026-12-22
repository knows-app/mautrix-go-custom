package bridgev2

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"
)

type knowsGhostParsingMatrix struct{ *knowsFakeMatrix }

func (knowsGhostParsingMatrix) ParseGhostMXID(userID id.UserID) (networkid.UserID, bool) {
	s := string(userID)
	if strings.HasPrefix(s, "@ghost_") && strings.HasSuffix(s, ":test") {
		return networkid.UserID(strings.TrimSuffix(strings.TrimPrefix(s, "@ghost_"), ":test")), true
	}
	return "", false
}

func TestKnowsRemoteEditSenderMismatchLogsWhy(t *testing.T) {
	env := newKnowsTestEnv(t)
	env.br.Matrix = knowsGhostParsingMatrix{env.matrix}

	newFields := []string{
		"edit_from_me", "edit_sender_is_user", "original_sender_is_user", "original_sender_is_ghost",
		"original_sender_is_bot", "same_network_sender", "original_sent_from_matrix", "portal_has_relay",
	}
	cases := []struct {
		name   string
		sender EventSender
		editAs id.UserID
		orig   *database.Message
		want   map[string]bool
	}{
		{
			name:   "own edit as user on message stored under own ghost",
			sender: EventSender{IsFromMe: true, Sender: "net-1"},
			editAs: "@user:test",
			orig:   &database.Message{SenderID: "net-1", SenderMXID: "@ghost_a:test"},
			want: map[string]bool{
				"edit_from_me": true, "edit_sender_is_user": true, "original_sender_is_ghost": true,
				"same_network_sender": true,
			},
		},
		{
			name:   "own edit as ghost on message sent from matrix",
			sender: EventSender{IsFromMe: true, Sender: "net-1"},
			editAs: "@ghost_a:test",
			orig:   &database.Message{SenderID: "net-1", SenderMXID: "@user:test", SendTxnID: "txn"},
			want: map[string]bool{
				"edit_from_me": true, "original_sender_is_user": true, "original_sent_from_matrix": true,
				"same_network_sender": true,
			},
		},
		{
			name:   "edit by another ghost",
			sender: EventSender{Sender: "net-2"},
			editAs: "@ghost_b:test",
			orig:   &database.Message{SenderID: "net-1", SenderMXID: "@ghost_a:test"},
			want:   map[string]bool{"original_sender_is_ghost": true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			log := zerolog.New(&buf)
			knowsLogEditSenderMismatch(&log, env.portal, env.source, tc.sender, tc.editAs, tc.orig)

			var out map[string]any
			require.NoError(t, json.Unmarshal(buf.Bytes(), &out))
			require.Equal(t, "warn", out["level"])
			require.Equal(t, "Not bridging edit: sender doesn't match original message sender", out["message"])
			for _, f := range newFields {
				v, ok := out[f]
				require.True(t, ok, "missing field %s", f)
				b, isBool := v.(bool)
				require.True(t, isBool, "field %s is not a boolean", f)
				require.Equal(t, tc.want[f], b, "field %s", f)
			}
		})
	}
}
