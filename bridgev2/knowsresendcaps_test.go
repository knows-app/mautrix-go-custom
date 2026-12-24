package bridgev2

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResendCapsWithoutLoginIsDebugOnlyWhenTheLoginIsGone(t *testing.T) {
	run := func(t *testing.T, withRow bool) map[string]any {
		env := newKnowsTestEnv(t)
		if withRow {
			_, err := env.raw.Exec(`INSERT INTO "user" (bridge_id, mxid) VALUES ('test', '@user:test')`)
			require.NoError(t, err)
			_, err = env.raw.Exec(`INSERT INTO user_login (bridge_id, user_mxid, id, remote_name, remote_profile, space_room, metadata)
				VALUES ('test', '@user:test', 'login-1', '', NULL, NULL, '{}')`)
			require.NoError(t, err)
		}
		var buf bytes.Buffer
		logger := zerolog.New(&buf).Level(zerolog.DebugLevel)
		ctx := logger.WithContext(context.Background())
		env.br.ResendBridgeInfo(ctx, false, true)
		for _, line := range bytes.Split(buf.Bytes(), []byte("\n")) {
			if len(line) == 0 {
				continue
			}
			var m map[string]any
			require.NoError(t, json.Unmarshal(line, &m))
			if m["message"] == "No user login found to update capabilities" {
				return m
			}
		}
		t.Fatalf("line not logged: %s", buf.String())
		return nil
	}
	t.Run("login removed", func(t *testing.T) {
		m := run(t, false)
		assert.Equal(t, "debug", m["level"])
		assert.Equal(t, false, m["receiver_login_in_db"])
	})
	t.Run("login in db but not loaded", func(t *testing.T) {
		m := run(t, true)
		assert.Equal(t, "warn", m["level"])
		assert.Equal(t, true, m["receiver_login_in_db"])
	})
}
