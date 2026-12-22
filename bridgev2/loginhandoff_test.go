package bridgev2

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/bridgev2/status"
	"maunium.net/go/mautrix/id"
)

const plantedSession = "planted-session-secret"

type handoffMeta struct {
	Cookies string `json:"cookies"`
}

// handoffNetwork is a connector as a bridge has it at startup: LoadUserLogin attaches a client, Connect does the IO.
type handoffNetwork struct {
	NetworkConnector
	loadErr error
	clients []*handoffClient
}

func (n *handoffNetwork) GetDBMetaTypes() database.MetaTypes {
	return database.MetaTypes{UserLogin: func() any { return &handoffMeta{} }}
}

func (n *handoffNetwork) LoadUserLogin(_ context.Context, login *UserLogin) error {
	if n.loadErr != nil {
		return n.loadErr
	}
	client := &handoffClient{connected: make(chan string, 2), cookies: login.Metadata.(*handoffMeta).Cookies}
	n.clients = append(n.clients, client)
	login.Client = client
	return nil
}

type statusMatrix struct{ MatrixConnector }

func (*statusMatrix) SendBridgeStatus(context.Context, *status.BridgeState) error { return nil }

type handoffClient struct {
	NetworkAPI
	connected chan string
	cookies   string
}

func (c *handoffClient) Connect(context.Context) { c.connected <- c.cookies }
func (c *handoffClient) Disconnect()             {}

type replaceableClient struct {
	admissionTestClient
	prepared, cleaned int
}

func (c *replaceableClient) PrepareHandoffReplacement(context.Context) func(context.Context) {
	c.prepared++
	return func(context.Context) { c.cleaned++ }
}

func otherShard(user id.UserID, login networkid.UserLoginID) error {
	return OtherShardError(decisionFor(user, login))
}

func handoffFixture(t *testing.T) (owner *User, existing *UserLogin, raw *sql.DB, network *handoffNetwork) {
	candidate, existing, raw := admissionFixture(t)
	network = &handoffNetwork{}
	candidate.Bridge.Network = network
	candidate.Bridge.DB = database.New("test", network.GetDBMetaTypes(), candidate.Bridge.DB.Database)
	candidate.Bridge.LoginAdmission = admissionResolverFunc(func(_ context.Context, user id.UserID, login networkid.UserLoginID, _ string) (*LoginAdmission, error) {
		return decisionFor(user, login), nil
	})
	return candidate.Bridge.usersByMXID["@user_7:localhost"], existing, raw, network
}

func handoffFor(login networkid.UserLoginID) *LoginHandoff {
	return &LoginHandoff{LoginID: login, RemoteName: "new", RemoteProfile: status.RemoteProfile{Name: "New"},
		Metadata: json.RawMessage(`{"cookies":"` + plantedSession + `"}`)}
}

func waitConnected(t *testing.T, client *handoffClient) string {
	t.Helper()
	select {
	case cookies := <-client.connected:
		return cookies
	case <-time.After(5 * time.Second):
		t.Fatal("the client was never connected")
		return ""
	}
}

func TestOtherShardRefusalCarriesTheSession(t *testing.T) {
	candidate, existing, raw := admissionFixture(t)
	candidate.Bridge.LoginAdmission = admissionResolverFunc(func(_ context.Context, user id.UserID, login networkid.UserLoginID, _ string) (*LoginAdmission, error) {
		return nil, otherShard(user, login)
	})
	_, err := candidate.NewLogin(context.Background(), &database.UserLogin{ID: existing.ID, RemoteName: "new",
		RemoteProfile: status.RemoteProfile{Name: "New"}, Metadata: &handoffMeta{Cookies: plantedSession}},
		&NewLoginParams{DeleteOnConflict: true, LoadUserLogin: func(context.Context, *UserLogin) error {
			t.Fatal("a login of another shard must not be loaded here")
			return nil
		}})
	var refused RespError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, errCodeOtherShard, refused.ErrCode)
	require.Equal(t, "opaque-proof", refused.ExtraData["login_admission"].(*LoginAdmission).Proof)

	body, err := json.Marshal(refused.ExtraData["login_handoff"])
	require.NoError(t, err)
	var handoff LoginHandoff
	require.NoError(t, json.Unmarshal(body, &handoff))
	require.Equal(t, existing.ID, handoff.LoginID)
	require.Equal(t, "new", handoff.RemoteName)
	require.Equal(t, "New", handoff.RemoteProfile.Name)
	require.JSONEq(t, `{"cookies":"`+plantedSession+`"}`, string(handoff.Metadata))

	require.Equal(t, 0, existing.Client.(*admissionTestClient).disconnects)
	var owner string
	require.NoError(t, raw.QueryRow("SELECT user_mxid FROM user_login WHERE id='remote-1'").Scan(&owner))
	require.Equal(t, "@user_7:localhost", owner)
}

func TestOtherRefusalsCarryNoSession(t *testing.T) {
	candidate, existing, _ := admissionFixture(t)
	candidate.Bridge.LoginAdmission = admissionResolverFunc(func(context.Context, id.UserID, networkid.UserLoginID, string) (*LoginAdmission, error) {
		return nil, ErrLoginAdmissionUnavailable
	})
	_, err := candidate.NewLogin(context.Background(), &database.UserLogin{ID: existing.ID,
		Metadata: &handoffMeta{Cookies: plantedSession}}, nil)
	var refused RespError
	require.ErrorAs(t, err, &refused)
	require.NotContains(t, refused.ExtraData, "login_handoff")
	require.NotContains(t, ErrLoginAdmissionUnavailable.ExtraData, "login_handoff")
}

func TestHandoffIsNeverLogged(t *testing.T) {
	handoff := handoffFor("remote-1")
	refused := OtherShardError(decisionFor("@user_99:localhost", "remote-1"))
	refused.ExtraData["login_handoff"] = handoff
	var out bytes.Buffer
	log := zerolog.New(&out).Level(zerolog.TraceLevel)
	log.Err(refused).Msg("refused")
	log.Err(fmt.Errorf("wrapped: %w", refused)).Msg("refused")
	log.Info().Any("handoff", handoff).Object("object", handoff).Stringer("text", handoff).Msg("handoff")
	fmt.Fprintf(&out, "%v %+v %#v %s", handoff, handoff, handoff, handoff)
	fmt.Fprintf(&out, "%v %+v", *handoff, *handoff)
	require.NotContains(t, out.String(), plantedSession)
}

func TestAcceptHandoffRenewsTheOwnersLogin(t *testing.T) {
	owner, existing, raw, network := handoffFixture(t)
	oldClient := existing.Client.(*admissionTestClient)
	login, err := owner.AcceptLoginHandoff(context.Background(), handoffFor(existing.ID))
	require.NoError(t, err)
	require.Same(t, existing, login)
	require.Equal(t, owner.MXID, login.UserMXID)
	require.Equal(t, "new", login.RemoteName)
	require.Equal(t, 1, oldClient.disconnects)
	require.Len(t, network.clients, 1)
	require.Equal(t, plantedSession, waitConnected(t, network.clients[0]))
	var mxid, metadata, room string
	require.NoError(t, raw.QueryRow("SELECT user_mxid, metadata FROM user_login WHERE id='remote-1'").Scan(&mxid, &metadata))
	require.Equal(t, "@user_7:localhost", mxid)
	require.Contains(t, metadata, plantedSession)
	require.NoError(t, raw.QueryRow("SELECT room_id FROM user_portal WHERE login_id='remote-1'").Scan(&room))
	require.Equal(t, "!encrypted-history:localhost", room)
}

func TestAcceptHandoffMakesALoginThatWasLoggedOut(t *testing.T) {
	owner, existing, raw, network := handoffFixture(t)
	_, err := raw.Exec("DELETE FROM user_login")
	require.NoError(t, err)
	delete(owner.logins, existing.ID)
	delete(owner.Bridge.userLoginsByID, existing.ID)

	login, err := owner.AcceptLoginHandoff(context.Background(), handoffFor(existing.ID))
	require.NoError(t, err)
	require.Equal(t, plantedSession, waitConnected(t, network.clients[0]))
	require.Same(t, login, owner.logins[existing.ID])
	var mxid string
	require.NoError(t, raw.QueryRow("SELECT user_mxid FROM user_login WHERE id='remote-1'").Scan(&mxid))
	require.Equal(t, "@user_7:localhost", mxid)
}

func TestAcceptHandoffRefusesAnotherUsersLogin(t *testing.T) {
	owner, existing, raw, _ := handoffFixture(t)
	stranger := owner.Bridge.usersByMXID["@user_99:localhost"]
	owner.Bridge.LoginAdmission = admissionResolverFunc(func(_ context.Context, user id.UserID, login networkid.UserLoginID, _ string) (*LoginAdmission, error) {
		decision := decisionFor(user, login)
		decision.OwnerMXID = user
		return decision, nil
	})
	_, err := stranger.AcceptLoginHandoff(context.Background(), handoffFor(existing.ID))
	require.ErrorIs(t, err, ErrLoginAdmissionConflict)
	require.Equal(t, 0, existing.Client.(*admissionTestClient).disconnects)
	var count int
	require.NoError(t, raw.QueryRow("SELECT COUNT(*) FROM user_login WHERE user_mxid='@user_7:localhost'").Scan(&count))
	require.Equal(t, 1, count)
}

func TestAcceptHandoffNeedsAdmission(t *testing.T) {
	owner, existing, _, _ := handoffFixture(t)
	owner.Bridge.LoginAdmission = nil
	_, err := owner.AcceptLoginHandoff(context.Background(), handoffFor(existing.ID))
	require.ErrorIs(t, err, ErrLoginHandoffOff)
	require.Equal(t, 404, ErrLoginHandoffOff.StatusCode, "the gateway goes on as with an older image")
	require.Equal(t, 0, existing.Client.(*admissionTestClient).disconnects)
}

func TestAcceptHandoffNeverGivesTheCallersSessionToTheOwner(t *testing.T) {
	owner, existing, raw, network := handoffFixture(t) // admission names @user_7 whoever asks
	stranger := owner.Bridge.usersByMXID["@user_99:localhost"]
	_, err := stranger.AcceptLoginHandoff(context.Background(), handoffFor(existing.ID))
	require.ErrorIs(t, err, ErrLoginAdmissionConflict)
	require.Equal(t, 0, existing.Client.(*admissionTestClient).disconnects)
	require.Empty(t, network.clients)
	var metadata string
	require.NoError(t, raw.QueryRow("SELECT metadata FROM user_login WHERE id='remote-1'").Scan(&metadata))
	require.NotContains(t, metadata, plantedSession)
}

func TestALoginThatIsOnlyItsIDIsHandedOver(t *testing.T) {
	candidate, existing, _ := admissionFixture(t)
	candidate.Bridge.LoginAdmission = admissionResolverFunc(func(_ context.Context, user id.UserID, login networkid.UserLoginID, _ string) (*LoginAdmission, error) {
		return nil, otherShard(user, login)
	})
	candidate.Bridge.Network = &handoffNetwork{}
	_, err := candidate.NewLogin(context.Background(), &database.UserLogin{ID: existing.ID}, nil)
	var refused RespError
	require.ErrorAs(t, err, &refused)
	require.JSONEq(t, `{}`, string(refused.ExtraData["login_handoff"].(*LoginHandoff).Metadata))
}

// The account was removed and its bridge logout never went through: the person can still sign in again.
func TestALeftOverLoginIsReplacedOnlyWhenNamed(t *testing.T) {
	for replaces, want := range map[id.UserID]bool{"@user_7:localhost": true, "": false, "@user_8:localhost": false} {
		t.Run("replaces "+string(replaces), func(t *testing.T) {
			candidate, existing, raw := admissionFixture(t)
			network := &handoffNetwork{}
			candidate.Bridge.Network = network
			existing.BridgeState = candidate.Bridge.NewBridgeStateQueue(existing)
			candidate.Bridge.Matrix = &statusMatrix{}
			existing.SpaceRoom = ""
			candidate.Bridge.LoginAdmission = admissionResolverFunc(func(_ context.Context, user id.UserID, login networkid.UserLoginID, _ string) (*LoginAdmission, error) {
				decision := decisionFor(user, login)
				decision.OwnerMXID, decision.ReplacesMXID = user, replaces
				return decision, nil
			})
			login, err := candidate.NewLogin(context.Background(), &database.UserLogin{ID: existing.ID, Metadata: &handoffMeta{Cookies: "new"}}, nil)
			var owner string
			require.NoError(t, raw.QueryRow("SELECT user_mxid FROM user_login WHERE id='remote-1'").Scan(&owner))
			if want {
				require.NoError(t, err)
				require.Equal(t, candidate.MXID, login.UserMXID)
				require.Equal(t, "@user_99:localhost", owner)
				require.Equal(t, 1, existing.Client.(*admissionTestClient).disconnects)
			} else {
				require.ErrorIs(t, err, ErrLoginAdmissionConflict)
				require.Equal(t, "@user_7:localhost", owner)
				require.Equal(t, 0, existing.Client.(*admissionTestClient).disconnects)
			}
		})
	}
}

func TestALeftOverLoginsRuntimeSessionIsCleanedOnlyWhenReplaced(t *testing.T) {
	for _, named := range []bool{true, false} {
		t.Run(fmt.Sprintf("named %t", named), func(t *testing.T) {
			_, existing, _, _ := handoffFixture(t)
			old := &replaceableClient{}
			existing.Client = old
			existing.BridgeState = existing.Bridge.NewBridgeStateQueue(existing)
			existing.Bridge.Matrix = &statusMatrix{}
			existing.SpaceRoom = ""
			existing.Bridge.LoginAdmission = admissionResolverFunc(func(_ context.Context, user id.UserID, login networkid.UserLoginID, _ string) (*LoginAdmission, error) {
				decision := decisionFor(user, login)
				decision.OwnerMXID = user
				if named {
					decision.ReplacesMXID = existing.UserMXID
				}
				return decision, nil
			})
			caller := existing.Bridge.usersByMXID["@user_99:localhost"]
			_, err := caller.AcceptLoginHandoff(context.Background(), handoffFor(existing.ID))
			if named {
				require.NoError(t, err)
				require.Equal(t, 1, old.cleaned)
			} else {
				require.ErrorIs(t, err, ErrLoginAdmissionConflict)
				require.Equal(t, 0, old.cleaned)
			}
		})
	}
}

// slowLogoutClient answers its remote logout only once the login has been made again by another user.
type slowLogoutClient struct {
	admissionTestClient
	logout func()
}

func (c *slowLogoutClient) LogoutRemote(context.Context) { c.logout() }

func TestALateLogoutLeavesTheLoginMadeSinceAlone(t *testing.T) {
	candidate, existing, raw := admissionFixture(t)
	candidate.Bridge.Network = &handoffNetwork{}
	candidate.Bridge.Matrix = &statusMatrix{}
	existing.BridgeState = candidate.Bridge.NewBridgeStateQueue(existing)
	existing.SpaceRoom = ""
	replacement := &UserLogin{
		UserLogin: &database.UserLogin{BridgeID: existing.BridgeID, UserMXID: candidate.MXID, ID: existing.ID, Metadata: &handoffMeta{}},
		Bridge:    candidate.Bridge, User: candidate, Log: existing.Log,
	}
	existing.Client = &slowLogoutClient{logout: func() {
		_, err := raw.Exec("DELETE FROM user_login WHERE id='remote-1'")
		require.NoError(t, err)
		require.NoError(t, candidate.Bridge.DB.UserLogin.Insert(context.Background(), replacement.UserLogin))
		candidate.Bridge.userLoginsByID[existing.ID] = replacement
		candidate.logins[existing.ID] = replacement
	}}
	existing.Logout(context.Background())
	var owner string
	require.NoError(t, raw.QueryRow("SELECT user_mxid FROM user_login WHERE id='remote-1'").Scan(&owner))
	require.Equal(t, "@user_99:localhost", owner)
	require.Same(t, replacement, candidate.Bridge.userLoginsByID[existing.ID])
	require.Same(t, replacement, candidate.logins[existing.ID])
	require.NotContains(t, existing.User.logins, existing.ID)
}

func TestAcceptHandoffSentToTheWrongShardGivesTheSessionToNobody(t *testing.T) {
	owner, existing, _, _ := handoffFixture(t)
	owner.Bridge.LoginAdmission = admissionResolverFunc(func(_ context.Context, user id.UserID, login networkid.UserLoginID, _ string) (*LoginAdmission, error) {
		return nil, otherShard(user, login)
	})
	_, err := owner.AcceptLoginHandoff(context.Background(), handoffFor(existing.ID))
	var refused RespError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, errCodeOtherShard, refused.ErrCode)
	require.NotContains(t, refused.ExtraData, "login_handoff")
	require.Equal(t, 0, existing.Client.(*admissionTestClient).disconnects)
}

func TestAcceptHandoffRefusesBadInput(t *testing.T) {
	for name, handoff := range map[string]*LoginHandoff{
		"nothing":        nil,
		"no login id":    {Metadata: json.RawMessage(`{}`)},
		"no metadata":    {LoginID: "remote-1"},
		"null metadata":  {LoginID: "remote-1", Metadata: json.RawMessage(`null`)},
		"wrong metadata": {LoginID: "remote-1", Metadata: json.RawMessage(`{"cookies":["` + plantedSession + `"]}`)},
	} {
		t.Run(name, func(t *testing.T) {
			owner, existing, _, _ := handoffFixture(t)
			_, err := owner.AcceptLoginHandoff(context.Background(), handoff)
			require.ErrorIs(t, err, ErrBadLoginHandoff)
			require.NotContains(t, err.Error(), plantedSession)
			require.Equal(t, 0, existing.Client.(*admissionTestClient).disconnects)
		})
	}
}

func TestHandoffReplacerRunsOnlyAfterSuccess(t *testing.T) {
	for _, fails := range []bool{false, true} {
		t.Run(fmt.Sprintf("load fails %t", fails), func(t *testing.T) {
			owner, existing, _, network := handoffFixture(t)
			old := &replaceableClient{}
			existing.Client = old
			if fails {
				network.loadErr = errors.New("load failed")
			}
			_, err := owner.AcceptLoginHandoff(context.Background(), handoffFor(existing.ID))
			require.Equal(t, fails, err != nil)
			require.Equal(t, 1, old.prepared)
			require.Equal(t, map[bool]int{false: 1, true: 0}[fails], old.cleaned)
		})
	}
}
