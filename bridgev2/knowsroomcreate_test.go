// Copyright (c) 2026 Knows
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package bridgev2

import (
	"context"
	"runtime"
	"testing"
	"time"
	"weak"

	"github.com/stretchr/testify/require"
)

type knowsBigEvent struct {
	history []byte
}

// The context of a room creation holds the remote event that caused it, with
// its bundled history. The portal lives until the process stops, so it must not
// keep that context once the creation is over.
func TestRoomCreateDoesNotKeepItsContext(t *testing.T) {
	env := newKnowsTestEnv(t)

	create := func() weak.Pointer[knowsBigEvent] {
		evt := &knowsBigEvent{history: make([]byte, 1<<16)}
		ctx := context.WithValue(env.ctx, contextKeyRemoteEvent, evt)
		require.NoError(t, env.portal.createMatrixRoomInLoop(ctx, nil, nil, nil, false))
		return weak.Make(evt)
	}
	evt := create()

	require.Nil(t, env.portal.cancelRoomCreate.Load(), "the finished creation is still cancellable")
	require.Eventually(t, func() bool {
		runtime.GC()
		return evt.Value() == nil
	}, 5*time.Second, 10*time.Millisecond, "the portal keeps the event that created its room")
	runtime.KeepAlive(env)
}
