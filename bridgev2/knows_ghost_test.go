package bridgev2

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/rs/zerolog"

	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/id"
)

// knowsCancelIntent fails every profile call with err.
type knowsCancelIntent struct {
	MatrixAPI
	err error
}

func (i *knowsCancelIntent) SetDisplayName(context.Context, string) error { return i.err }
func (i *knowsCancelIntent) SetAvatarURL(context.Context, id.ContentURIString) error {
	return i.err
}
func (i *knowsCancelIntent) SetExtraProfileMeta(context.Context, any) error { return i.err }

type knowsNameNetwork struct{ NetworkConnector }

func (knowsNameNetwork) GetName() BridgeName { return BridgeName{} }

func TestPushProfileChangesCanceledContextIsNotAnError(t *testing.T) {
	run := func(err error) (*Ghost, string) {
		var buf bytes.Buffer
		log := zerolog.New(&buf)
		ctx := log.WithContext(context.Background())
		ghost := &Ghost{
			Ghost:  &database.Ghost{Name: "n", AvatarMXC: "mxc://test/a"},
			Bridge: &Bridge{Matrix: &knowsFakeMatrix{}, Network: knowsNameNetwork{}},
			Intent: &knowsCancelIntent{err: err},
		}
		ghost.pushProfileChanges(ctx, true, true, true)
		return ghost, buf.String()
	}

	t.Run("canceled context", func(t *testing.T) {
		ghost, out := run(fmt.Errorf("failed to check if user is registered: %w", context.Canceled))
		if bytes.Contains([]byte(out), []byte(`"level":"error"`)) {
			t.Errorf("canceled context logged at error level: %s", out)
		}
		if !bytes.Contains([]byte(out), []byte(`"level":"debug"`)) {
			t.Errorf("expected a debug line: %s", out)
		}
		if ghost.NameSet || ghost.AvatarSet || ghost.ContactInfoSet {
			t.Errorf("fields must stay unset for a retry")
		}
	})
	t.Run("real fault still logged", func(t *testing.T) {
		_, out := run(errors.New("boom"))
		if !bytes.Contains([]byte(out), []byte(`"level":"error"`)) || !bytes.Contains([]byte(out), []byte("Failed to set display name")) {
			t.Errorf("real fault not logged as error: %s", out)
		}
	})
}
