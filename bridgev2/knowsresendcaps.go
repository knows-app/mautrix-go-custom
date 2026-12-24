package bridgev2

import (
	"context"

	"github.com/rs/zerolog"
)

// Knows: with cleanup_on_logout off, a removed login's split portals keep their rooms. When capabilities
// are resent they have no login to come from and nobody to tell: Debug. A receiver whose login row still
// exists but isn't loaded is not expected: Warn, with the fact that tells the two cases apart.
func (br *Bridge) knowsNoCapsLoginEvent(ctx context.Context, log *zerolog.Logger, portal *Portal) *zerolog.Event {
	if portal.Receiver == "" {
		return log.Warn()
	}
	dbLogin, err := br.DB.UserLogin.GetByID(ctx, portal.Receiver)
	if err != nil {
		return log.Warn().AnErr("receiver_lookup_error", err)
	} else if dbLogin == nil {
		return log.Debug().Bool("receiver_login_in_db", false)
	}
	return log.Warn().Bool("receiver_login_in_db", true)
}
