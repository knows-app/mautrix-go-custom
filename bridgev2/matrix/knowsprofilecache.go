package matrix

import (
	"context"

	"github.com/rs/zerolog"

	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
	"maunium.net/go/mautrix/id"
)

// Knows: knows-homeserver (hungry) updates a profile without sending member events, so the
// bridge's cached member rows would keep the old value and the ghost profile check would
// warn forever. After a successful profile write, the cached copy is updated here.
func (as *ASIntent) knowsCacheOwnProfile(ctx context.Context, displayname *string, avatar *id.ContentURIString) {
	if as.Connector.Config.Homeserver.Software != bridgeconfig.SoftwareHungry {
		return
	}
	err := as.Connector.StateStore.KnowsSetCachedProfile(ctx, as.UserID, displayname, avatar)
	if err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Str("step", "update cached profile").Msg("Failed to update cached member profile")
	}
}
