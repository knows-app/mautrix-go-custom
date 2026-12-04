// Copyright (c) 2026 Knows
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package bridgev2

import (
	"errors"

	"github.com/rs/zerolog"
)

// Knows patch: a Matrix event from a user with no usable login is logged at
// warning, not error.
//
// Portal.handleMatrixEvent logs "Failed to get user login to handle Matrix
// event" when FindPreferredLogin finds no connected login for the sender
// (ErrNotLoggedIn). That is the user's login state, not a bridge fault: the
// user is told they are not logged in and a send-failed report is filed. Any
// other error from FindPreferredLogin (a database error, ...) stays an error.
func knowsLogNoLoginForMatrixEvent(log *zerolog.Logger, err error) {
	if errors.Is(err, ErrNotLoggedIn) {
		log.Warn().Err(err).Msg("Failed to get user login to handle Matrix event")
		return
	}
	log.Err(err).Msg("Failed to get user login to handle Matrix event")
}
