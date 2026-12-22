package matrix

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.mau.fi/util/dbutil"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/id"
)

const handoffSecret = "provisioning-secret-of-this-shard"
const handoffSession = "planted-session-secret"

type handoffMatrix struct{ bridgev2.MatrixConnector }

func (handoffMatrix) Init(*bridgev2.Bridge)         {}
func (handoffMatrix) BotIntent() bridgev2.MatrixAPI { return nil }

type handoffMeta struct {
	Cookies string `json:"cookies"`
	State   string `json:"state"`
}

type handoffNetwork struct {
	bridgev2.NetworkConnector
	connected chan string
}

func (handoffNetwork) Init(*bridgev2.Bridge) {}
func (handoffNetwork) GetDBMetaTypes() database.MetaTypes {
	return database.MetaTypes{UserLogin: func() any { return &handoffMeta{} }}
}
func (n handoffNetwork) LoadUserLogin(_ context.Context, login *bridgev2.UserLogin) error {
	login.Client = &handoffClient{login: login, connected: n.connected}
	return nil
}

type handoffClient struct {
	bridgev2.NetworkAPI
	login     *bridgev2.UserLogin
	connected chan string
}

func (c *handoffClient) Connect(context.Context) {
	c.connected <- c.login.Metadata.(*handoffMeta).Cookies
}
func (c *handoffClient) Disconnect() {}

type keepOwner struct{}

func (keepOwner) ResolveLogin(_ context.Context, user id.UserID, login networkid.UserLoginID, _ string) (*bridgev2.LoginAdmission, error) {
	return &bridgev2.LoginAdmission{Version: 1, CandidateMXID: user, LoginID: login, OwnerMXID: user, ShardID: "tt02", Proof: "proof"}, nil
}

func handoffServer(t *testing.T) (http.Handler, *bridgev2.Bridge, chan string, *bytes.Buffer) {
	raw, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	db, err := dbutil.NewWithDB(raw, "sqlite3")
	require.NoError(t, err)
	logs := &bytes.Buffer{}
	log := zerolog.New(zerolog.SyncWriter(logs)).Level(zerolog.TraceLevel)
	connected := make(chan string, 2)
	br := bridgev2.NewBridge("test", db, log, &bridgeconfig.BridgeConfig{
		Permissions: bridgeconfig.PermissionConfig{"*": &bridgeconfig.PermissionLevelUser},
	}, handoffMatrix{}, handoffNetwork{connected: connected}, func(*bridgev2.Bridge) bridgev2.CommandProcessor { return nil })
	require.NoError(t, br.DB.Upgrade(context.Background()))
	br.BackgroundCtx = context.Background()
	br.LoginAdmission = keepOwner{}

	conn := &Connector{Bridge: br, Config: &bridgeconfig.Config{Provisioning: bridgeconfig.ProvisioningConfig{SharedSecret: handoffSecret}}}
	prov := &ProvisioningAPI{br: conn, net: br.Network, log: log}
	router := http.NewServeMux()
	router.HandleFunc("POST /v3/knows/login/handoff", prov.PostLoginHandoff)
	auth := prov.AuthMiddleware(router)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.ServeHTTP(w, r.WithContext(log.WithContext(r.Context())))
	}), br, connected, logs
}

func postHandoff(h http.Handler, secret, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/v3/knows/login/handoff?user_id=@user_7:localhost", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+secret)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func handoffBody(stateSize int) string {
	return `{"login_id":"remote-1","remote_name":"me","remote_profile":{"name":"Me"},"metadata":{"cookies":"` + handoffSession +
		`","state":"` + strings.Repeat("s", stateSize) + `"}}`
}

func TestLoginHandoffRouteMakesTheOwnersLogin(t *testing.T) {
	// 200 KB: more than the 64 KiB every other route takes.
	h, br, connected, logs := handoffServer(t)
	w := postHandoff(h, handoffSecret, handoffBody(200*1024))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.JSONEq(t, `{"login_id":"remote-1"}`, w.Body.String())
	select {
	case cookies := <-connected:
		require.Equal(t, handoffSession, cookies)
	case <-time.After(5 * time.Second):
		t.Fatal("not connected")
	}
	login, err := br.GetExistingUserLoginByID(context.Background(), "remote-1")
	require.NoError(t, err)
	require.Equal(t, id.UserID("@user_7:localhost"), login.UserMXID)
	require.NotContains(t, logs.String(), handoffSession)
	require.NotContains(t, w.Body.String(), handoffSession)
}

// allow_matrix_auth is on for every shard: a Matrix user's own token passes the middleware, never this route.
func TestLoginHandoffRouteRefusesAMatrixUsersOwnToken(t *testing.T) {
	_, br, _, _ := handoffServer(t)
	conn := &Connector{Bridge: br, Config: &bridgeconfig.Config{Provisioning: bridgeconfig.ProvisioningConfig{SharedSecret: handoffSecret}}}
	prov := &ProvisioningAPI{br: conn, net: br.Network}
	user, err := br.GetUserByMXID(context.Background(), "@user_7:localhost")
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodPost, "/v3/knows/login/handoff", strings.NewReader(handoffBody(1)))
	r.Header.Set("Authorization", "Bearer a-matrix-access-token")
	w := httptest.NewRecorder()
	prov.PostLoginHandoff(w, r.WithContext(context.WithValue(r.Context(), provisioningUserKey, user)))
	require.Equal(t, http.StatusForbidden, w.Code)
	login, err := br.GetExistingUserLoginByID(context.Background(), "remote-1")
	require.NoError(t, err)
	require.Nil(t, login)
}

func TestLoginHandoffRouteRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		secret, body string
		status       int
	}{
		"another secret": {"provisioning-secret-of-another-one", handoffBody(1), http.StatusUnauthorized},
		"no secret":      {"", handoffBody(1), http.StatusUnauthorized},
		"too large":      {handoffSecret, handoffBody(5 * 1024 * 1024), http.StatusRequestEntityTooLarge},
		"not json":       {handoffSecret, `{"metadata":"` + handoffSession, http.StatusBadRequest},
		"wrong shape":    {handoffSecret, `{"login_id":"remote-1","metadata":{"cookies":["` + handoffSession + `"]}}`, http.StatusBadRequest},
		"no login":       {handoffSecret, `{}`, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			h, br, _, logs := handoffServer(t)
			w := postHandoff(h, tc.secret, tc.body)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			require.True(t, json.Valid(w.Body.Bytes()))
			require.NotContains(t, w.Body.String(), handoffSession)
			require.NotContains(t, logs.String(), handoffSession)
			login, err := br.GetExistingUserLoginByID(context.Background(), "remote-1")
			require.NoError(t, err)
			require.Nil(t, login)
		})
	}
}
