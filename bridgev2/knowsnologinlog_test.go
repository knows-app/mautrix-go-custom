// Copyright (c) 2026 Knows
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.

package bridgev2

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/rs/zerolog"
)

func knowsNoLoginLogLevel(t *testing.T, err error) string {
	t.Helper()
	var buf bytes.Buffer
	log := zerolog.New(&buf)
	knowsLogNoLoginForMatrixEvent(&log, err)
	var entry struct {
		Level string `json:"level"`
	}
	if jsonErr := json.Unmarshal(buf.Bytes(), &entry); jsonErr != nil {
		t.Fatalf("decode log entry %q: %v", buf.String(), jsonErr)
	}
	return entry.Level
}

func TestKnowsMatrixEventWithoutLoginIsWarning(t *testing.T) {
	for _, err := range []error{
		ErrNotLoggedIn,
		fmt.Errorf("%w (receiver login is not logged in)", ErrNotLoggedIn),
		fmt.Errorf("%w (no usable logins found)", ErrNotLoggedIn),
	} {
		if level := knowsNoLoginLogLevel(t, err); level != "warn" {
			t.Errorf("%v: level = %q, want warn", err, level)
		}
	}
}

func TestKnowsMatrixEventLoginLookupFailureStaysError(t *testing.T) {
	err := fmt.Errorf("failed to get user portals: %w", errors.New("database is locked"))
	if level := knowsNoLoginLogLevel(t, err); level != "error" {
		t.Fatalf("level = %q, want error", level)
	}
}
