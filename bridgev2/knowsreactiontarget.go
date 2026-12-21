// Copyright (c) 2026 Knows
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package bridgev2

import (
	"context"

	"github.com/rs/zerolog"
)

// Knows patch: diagnostic fields on the "Target message for reaction not found"
// warning (KNOWS-BRIDGES-C2).
//
// The line alone cannot tell a reaction to history older than the backfill
// window from a race with backfill or a real gap in the bridged messages. The
// counts and flags below tell them apart. No ids or user data are added, and a
// failed lookup is only noted: it never changes how the reaction is handled.
func (portal *Portal) knowsLogReactionTargetNotFound(ctx context.Context, source *UserLogin, evt RemoteEventWithTargetMessage) {
	ev := zerolog.Ctx(ctx).Warn()
	if count, err := portal.Bridge.DB.Message.CountMessagesInPortal(ctx, portal.PortalKey); err != nil {
		ev = ev.Bool("count_err", true)
	} else {
		ev = ev.Int("portal_messages", count)
	}
	task, err := portal.Bridge.DB.BackfillTask.GetNextForPortal(ctx, portal.PortalKey, true)
	if err != nil {
		ev = ev.Bool("backfill_err", true)
	} else {
		ev = ev.Bool("backfill_task", task != nil).Bool("backfill_done", task != nil && task.IsDone)
	}
	_, altLookup := source.Client.(AltTargetFindingNetworkAPI)
	_, targetPart := evt.(RemoteEventWithTargetPart)
	ev.Bool("alt_target_lookup", altLookup).
		Bool("target_part", targetPart).
		Bool("portal_has_room", portal.MXID != "").
		Msg("Target message for reaction not found")
}
