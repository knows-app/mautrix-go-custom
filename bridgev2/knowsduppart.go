// Knows: when saving a bridged message part fails (typically a duplicate key after the
// part was already sent to Matrix), say what the row that already holds the key looks
// like. Only booleans are logged, never ids, timestamps or text, so the next events show
// which path wrote the clashing row.

package bridgev2

import (
	"context"

	"github.com/rs/zerolog"

	"maunium.net/go/mautrix/bridgev2/database"
)

func (portal *Portal) knowsLogPartSaveFailure(
	ctx context.Context,
	logContext func(*zerolog.Event) *zerolog.Event,
	dbMessage *database.Message,
	sent bool,
	err error,
) {
	existing, lookupErr := portal.Bridge.DB.Message.GetPartByID(ctx, portal.Receiver, dbMessage.ID, dbMessage.PartID)
	evt := logContext(zerolog.Ctx(ctx).Warn().Err(err)).
		Str("part_id", string(dbMessage.PartID)).
		Bool("sent_to_matrix", sent).
		Bool("existing_lookup_failed", lookupErr != nil).
		Bool("existing_found", existing != nil)
	if existing != nil {
		evt = evt.
			Bool("existing_same_portal", existing.Room == dbMessage.Room).
			Bool("existing_empty_receiver", existing.Room.Receiver == "").
			Bool("existing_fake", existing.HasFakeMXID()).
			Bool("existing_same_event", existing.MXID == dbMessage.MXID).
			Bool("existing_same_sender", existing.SenderID == dbMessage.SenderID).
			Bool("existing_same_ts", existing.Timestamp.Equal(dbMessage.Timestamp))
	}
	evt.Msg("Failed to save message part to database")
}
