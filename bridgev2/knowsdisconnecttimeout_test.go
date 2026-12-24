package bridgev2

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"maunium.net/go/mautrix/bridgev2/database"
)

type disconnectBlockingClient struct {
	NetworkAPI
	block chan struct{}
}

func (c *disconnectBlockingClient) Disconnect() {
	if c.block != nil {
		<-c.block
	}
}

func disconnectLogLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, raw := range bytes.Split(buf.Bytes(), []byte("\n")) {
		if len(bytes.TrimSpace(raw)) == 0 {
			continue
		}
		var line map[string]any
		require.NoError(t, json.Unmarshal(raw, &line))
		lines = append(lines, line)
	}
	return lines
}

func TestKnowsDisconnectTimeoutLogsWarn(t *testing.T) {
	var buf bytes.Buffer
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	ul := &UserLogin{
		UserLogin: &database.UserLogin{ID: "remote-1"},
		Log:       zerolog.New(&buf),
		Client:    &disconnectBlockingClient{block: block},
	}
	ul.DisconnectWithTimeout(50 * time.Millisecond)

	found := false
	for _, line := range disconnectLogLines(t, &buf) {
		if line["message"] == "Client disconnection timed out" {
			found = true
			require.Equal(t, "warn", line["level"])
		}
	}
	require.True(t, found, "timeout line not logged")

	var buf2 bytes.Buffer
	ul2 := &UserLogin{
		UserLogin: &database.UserLogin{ID: "remote-1"},
		Log:       zerolog.New(&buf2),
		Client:    &disconnectBlockingClient{},
	}
	ul2.DisconnectWithTimeout(time.Second)
	for _, line := range disconnectLogLines(t, &buf2) {
		require.NotEqual(t, "error", line["level"])
	}
}
