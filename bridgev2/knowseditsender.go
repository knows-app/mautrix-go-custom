package bridgev2

import (
	"github.com/rs/zerolog"

	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/id"
)

// Knows: say which kind of sender mismatch dropped a remote edit
func knowsLogEditSenderMismatch(
	log *zerolog.Logger,
	portal *Portal,
	source *UserLogin,
	sender EventSender,
	editMXID id.UserID,
	orig *database.Message,
) {
	_, origIsGhost := portal.Bridge.Matrix.ParseGhostMXID(orig.SenderMXID)
	log.Warn().
		Stringer("edit_sender_mxid", editMXID).
		Stringer("original_sender_mxid", orig.SenderMXID).
		Bool("edit_from_me", sender.IsFromMe).
		Bool("edit_sender_is_user", editMXID == source.UserMXID).
		Bool("original_sender_is_user", orig.SenderMXID == source.UserMXID).
		Bool("original_sender_is_ghost", origIsGhost).
		Bool("original_sender_is_bot", orig.SenderMXID == portal.Bridge.Bot.GetMXID()).
		Bool("same_network_sender", orig.SenderID == sender.Sender).
		Bool("original_sent_from_matrix", orig.SendTxnID != "").
		Bool("portal_has_relay", portal.Relay != nil).
		Msg("Not bridging edit: sender doesn't match original message sender")
}
