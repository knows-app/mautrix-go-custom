// Copyright (c) 2026 Knows
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package bridgev2

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"
)

type knowsFakeReaction struct {
	key networkid.PortalKey
}

func (r *knowsFakeReaction) GetType() RemoteEventType { return RemoteEventReaction }
func (r *knowsFakeReaction) GetPortalKey() networkid.PortalKey {
	return r.key
}
func (r *knowsFakeReaction) AddLogContext(c zerolog.Context) zerolog.Context { return c }
func (r *knowsFakeReaction) GetSender() EventSender                          { return EventSender{Sender: "someone"} }
func (r *knowsFakeReaction) GetTargetMessage() networkid.MessageID           { return "missing" }
func (r *knowsFakeReaction) GetReactionEmoji() (string, networkid.EmojiID)   { return "x", "" }

func knowsRunReactionNotFound(t *testing.T, env *knowsTestEnv) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	ctx := zerolog.New(&buf).WithContext(env.ctx)
	res := env.portal.handleRemoteReaction(ctx, env.source, &knowsFakeReaction{key: env.portal.PortalKey})
	assert.Equal(t, EventHandlingResultIgnored, res)
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	require.Len(t, lines, 1)
	var line map[string]any
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &line))
	assert.Equal(t, "warn", line["level"])
	assert.Equal(t, "Target message for reaction not found", line["message"])
	assert.NotContains(t, line, "target")
	assert.NotContains(t, line, "target_message_id")
	return line
}

func TestKnowsReactionTargetNotFoundLogsDiagnostics(t *testing.T) {
	t.Run("history backfilled", func(t *testing.T) {
		env := newKnowsTestEnv(t)
		for i, mid := range []networkid.MessageID{"m1", "m2"} {
			require.NoError(t, env.br.DB.Message.Insert(env.ctx, &database.Message{
				ID: mid, PartID: "", MXID: id.EventID(fmt.Sprintf("$e%d:test", i)), Room: env.portal.PortalKey,
				SenderID: "someone", Timestamp: time.Unix(int64(1000+i), 0),
			}))
		}
		require.NoError(t, env.br.DB.BackfillTask.Upsert(env.ctx, &database.BackfillTask{
			PortalKey: env.portal.PortalKey, UserLoginID: "login-1", IsDone: true,
		}))
		line := knowsRunReactionNotFound(t, env)
		assert.EqualValues(t, 2, line["portal_messages"])
		assert.Equal(t, true, line["backfill_task"])
		assert.Equal(t, true, line["backfill_done"])
		assert.Equal(t, false, line["alt_target_lookup"])
		assert.Equal(t, false, line["target_part"])
		assert.Equal(t, true, line["portal_has_room"])
	})
	t.Run("empty portal", func(t *testing.T) {
		env := newKnowsTestEnv(t)
		line := knowsRunReactionNotFound(t, env)
		assert.EqualValues(t, 0, line["portal_messages"])
		assert.Equal(t, false, line["backfill_task"])
		assert.Equal(t, false, line["backfill_done"])
	})
}
