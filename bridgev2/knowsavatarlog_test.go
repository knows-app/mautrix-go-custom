package bridgev2

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

type knowsFailingUploadIntent struct{ MatrixAPI }

func (knowsFailingUploadIntent) UploadMedia(context.Context, id.RoomID, []byte, string, string) (id.ContentURIString, *event.EncryptedFileInfo, error) {
	return "", nil, errors.New("homeserver upload refused")
}

func knowsAvatarRun(t *testing.T, ghost *Ghost, avatar *Avatar) (level string, changed, mxcChanged bool) {
	t.Helper()
	var buf bytes.Buffer
	log := zerolog.New(&buf)
	changed, mxcChanged = ghost.prepareAvatar(log.WithContext(context.Background()), avatar)
	var entry struct {
		Level string `json:"level"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &entry))
	return entry.Level, changed, mxcChanged
}

func TestKnowsAvatarFetchFailureIsWarning(t *testing.T) {
	ghost := &Ghost{Ghost: &database.Ghost{}}
	level, changed, mxcChanged := knowsAvatarRun(t, ghost, &Avatar{
		ID:  "a1",
		Get: func(context.Context) ([]byte, error) { return nil, errors.New("avatar source unavailable") },
	})
	assert.Equal(t, "warn", level)
	assert.True(t, changed)
	assert.False(t, mxcChanged)
	assert.False(t, ghost.AvatarSet)
}

func TestKnowsAvatarUploadFailureStaysError(t *testing.T) {
	ghost := &Ghost{Ghost: &database.Ghost{}, Intent: knowsFailingUploadIntent{}}
	level, changed, mxcChanged := knowsAvatarRun(t, ghost, &Avatar{
		ID:  "a1",
		Get: func(context.Context) ([]byte, error) { return []byte("some avatar bytes"), nil },
	})
	assert.Equal(t, "error", level)
	assert.True(t, changed)
	assert.False(t, mxcChanged)
}
