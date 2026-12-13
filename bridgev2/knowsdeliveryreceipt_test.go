// Copyright (c) 2026 Knows
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package bridgev2

import (
	"bytes"
	"testing"

	"github.com/rs/zerolog"

	"maunium.net/go/mautrix/bridgev2/networkid"
)

type knowsFakeReceipt struct {
	key     networkid.PortalKey
	targets []networkid.MessageID
}

func (r *knowsFakeReceipt) GetType() RemoteEventType                        { return RemoteEventDeliveryReceipt }
func (r *knowsFakeReceipt) GetPortalKey() networkid.PortalKey               { return r.key }
func (r *knowsFakeReceipt) AddLogContext(c zerolog.Context) zerolog.Context { return c }
func (r *knowsFakeReceipt) GetSender() EventSender                          { return EventSender{} }
func (r *knowsFakeReceipt) GetReceiptTargets() []networkid.MessageID        { return r.targets }

func TestKnowsDeliveryReceiptAfterPortalDeletedIsIgnored(t *testing.T) {
	env := newKnowsTestEnv(t)
	var buf bytes.Buffer
	log := zerolog.New(&buf)
	env.portal.cancelBackground()
	ctx := log.WithContext(env.portal.backgroundCtx)
	evt := &knowsFakeReceipt{key: env.portal.PortalKey, targets: []networkid.MessageID{"msg-1"}}
	res := env.portal.handleRemoteDeliveryReceipt(ctx, env.source, evt)
	if !res.Ignored {
		t.Errorf("Ignored = false, want true (result %+v)", res)
	}
	if res.Error != nil {
		t.Errorf("Error = %v, want nil", res.Error)
	}
	if bytes.Contains(buf.Bytes(), []byte("\"level\":\"error\"")) {
		t.Errorf("error-level log written: %s", buf.String())
	}
}
