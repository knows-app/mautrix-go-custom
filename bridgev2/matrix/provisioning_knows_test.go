package matrix

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
)

func TestExplicitLoginNotFoundSaysWhy(t *testing.T) {
	prov := &ProvisioningAPI{br: &Connector{Bridge: &bridgev2.Bridge{}}}
	var buf bytes.Buffer
	logger := zerolog.New(&buf)
	r := httptest.NewRequest(http.MethodGet, "/v3/knows/contact_activity?login_id=fake-login", nil)
	r.Pattern = "GET /v3/knows/contact_activity"
	user := &bridgev2.User{User: &database.User{MXID: "@fake:example.invalid"}}
	ctx := context.WithValue(r.Context(), provisioningUserKey, user)
	r = r.WithContext(logger.WithContext(ctx))
	w := httptest.NewRecorder()

	login, failed := prov.GetExplicitLoginForRequest(w, r)
	require.Nil(t, login)
	require.True(t, failed)
	require.Equal(t, http.StatusNotFound, w.Code)

	var line map[string]any
	require.NoError(t, json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &line))
	require.Equal(t, "warn", line["level"])
	require.Equal(t, false, line["login_cached"])
	require.Equal(t, false, line["same_owner"])
	require.Equal(t, "GET /v3/knows/contact_activity", line["route"])
}

func TestKnowsCreateDMFirstBatchIsOptIn(t *testing.T) {
	for _, tc := range []struct {
		url        string
		createChat bool
		want       bool
	}{
		{"/v3/create_dm/someone", true, false},
		{"/v3/create_dm/someone?first_batch=1", true, true},
		{"/v3/create_dm/someone?first_batch=0", true, false},
		{"/v3/resolve_identifier/someone?first_batch=1", false, false},
	} {
		r := httptest.NewRequest(http.MethodPost, tc.url, nil)
		require.Equal(t, tc.want, bridgev2.KnowsWantsFirstBatch(knowsResolveContext(r, tc.createChat)), tc.url)
	}
}
