// Package admissiontest is what a bridge's tests use to prove its login respects customer admission: a real bridge on
// an in-memory database, where a remote account already has a login under Owner and Candidate signs in to it.
//
// Every bridge that signs people in for Knows has such a test: a platform where the sign-in refuses, deletes or moves
// the owner's login leaves people outside their own account.
package admissiontest

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.mau.fi/util/dbutil"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/bridgev2/status"
	"maunium.net/go/mautrix/id"
)

const (
	OwnerMXID     id.UserID = "@user_7:localhost"
	CandidateMXID id.UserID = "@user_99:localhost"
	Proof                   = "admission-proof"
	Room          id.RoomID = "!owners-room:localhost"
)

// Fixture is one remote account whose login belongs to Owner.
type Fixture struct {
	Bridge    *bridgev2.Bridge
	Owner     *bridgev2.User
	Candidate *bridgev2.User
	Existing  *bridgev2.UserLogin
	Old       *OldClient
	Raw       *sql.DB
}

// OldClient is the client of the login Owner already had.
type OldClient struct {
	bridgev2.NetworkAPI
	mu          sync.Mutex
	disconnects int
}

func (c *OldClient) Disconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.disconnects++
}

// LogoutRemote must never run: the session at the platform is still the owner's.
func (c *OldClient) LogoutRemote(context.Context) {
	panic("the owner's login was logged out at the platform")
}

func (c *OldClient) Disconnects() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.disconnects
}

type matrixConnector struct{ bridgev2.MatrixConnector }

func (matrixConnector) Init(*bridgev2.Bridge)         {}
func (matrixConnector) BotIntent() bridgev2.MatrixAPI { return nil }
func (matrixConnector) SendBridgeStatus(context.Context, *status.BridgeState) error {
	return nil
}

type resolver struct{ shard string }

func (r resolver) ResolveLogin(_ context.Context, candidate id.UserID, login networkid.UserLoginID, _ string) (*bridgev2.LoginAdmission, error) {
	if r.shard != "" {
		return nil, bridgev2.OtherShardError(&bridgev2.LoginAdmission{Version: 1, CandidateMXID: candidate, LoginID: login,
			OwnerMXID: OwnerMXID, ShardID: r.shard, Proof: Proof})
	}
	return &bridgev2.LoginAdmission{Version: 1, CandidateMXID: candidate, LoginID: login, OwnerMXID: OwnerMXID, ShardID: "here", Proof: Proof}, nil
}

// New makes the bridge with admission on. metadata is the owner's stored login metadata, of the connector's own type.
func New(t *testing.T, network bridgev2.NetworkConnector, loginID networkid.UserLoginID, metadata any) *Fixture {
	t.Helper()
	ctx := context.Background()
	raw, err := sql.Open("sqlite3", ":memory:?_foreign_keys=on")
	require.NoError(t, err)
	raw.SetMaxOpenConns(1) // an in-memory database lives in its one connection
	t.Cleanup(func() { _ = raw.Close() })
	db, err := dbutil.NewWithDB(raw, "sqlite3")
	require.NoError(t, err)
	br := bridgev2.NewBridge("test", db, zerolog.Nop(), &bridgeconfig.BridgeConfig{
		Permissions: bridgeconfig.PermissionConfig{"*": &bridgeconfig.PermissionLevelUser},
	}, matrixConnector{}, network, func(*bridgev2.Bridge) bridgev2.CommandProcessor { return nil })
	require.NoError(t, br.DB.Upgrade(ctx))
	var cancel context.CancelFunc
	br.BackgroundCtx, cancel = context.WithCancel(ctx)
	t.Cleanup(cancel)

	f := &Fixture{Bridge: br, Old: &OldClient{}, Raw: raw}
	f.Owner, err = br.GetUserByMXID(ctx, OwnerMXID)
	require.NoError(t, err)
	f.Candidate, err = br.GetUserByMXID(ctx, CandidateMXID)
	require.NoError(t, err)
	f.Existing, err = f.Owner.NewLogin(ctx, &database.UserLogin{ID: loginID, RemoteName: "before", Metadata: metadata},
		&bridgev2.NewLoginParams{LoadUserLogin: func(_ context.Context, login *bridgev2.UserLogin) error {
			login.Client = f.Old
			return nil
		}})
	require.NoError(t, err)
	_, err = raw.Exec(`INSERT INTO portal (bridge_id, id, receiver, mxid, name, topic, avatar_id, avatar_hash, avatar_mxc,
		name_set, avatar_set, topic_set, name_is_custom, in_space, room_type, metadata)
		VALUES ('test', 'chat', $1, $2, '', '', '', '', '', false, false, false, false, false, 'dm', '{}')`, string(loginID), string(Room))
	require.NoError(t, err)
	f.SetAdmission(true)
	return f
}

// SetAdmission turns customer admission on (the owner's login is on this shard) or off.
func (f *Fixture) SetAdmission(on bool) {
	f.Bridge.LoginAdmission, f.Bridge.Config.LoginAdmission = nil, nil
	if on {
		f.Bridge.LoginAdmission, f.Bridge.Config.LoginAdmission = resolver{}, &bridgeconfig.LoginAdmissionConfig{}
	}
}

// SetOwnerElsewhere makes admission name another shard.
func (f *Fixture) SetOwnerElsewhere() {
	f.SetAdmission(true)
	f.Bridge.LoginAdmission = resolver{shard: "other"}
}

// Context is the context a login step runs with in the provisioning API, and what captures its admission proof.
func Context(t *testing.T) (context.Context, *bridgev2.LoginAdmissionCapture) {
	ctx, cancel := context.WithCancel(zerolog.Nop().WithContext(context.Background()))
	t.Cleanup(cancel)
	return bridgev2.WithLoginAdmissionCapture(ctx)
}

// RequireOwnerKept checks what a completed sign-in must leave: the same login under Owner, renewed once, its room, the
// proof the gateway needs, and nothing under Candidate.
func (f *Fixture) RequireOwnerKept(t *testing.T, step *bridgev2.LoginStep, capture *bridgev2.LoginAdmissionCapture) {
	t.Helper()
	require.NotNil(t, step)
	require.Equal(t, bridgev2.LoginStepTypeComplete, step.Type)
	require.Equal(t, f.Existing.ID, step.CompleteParams.UserLoginID)
	require.Same(t, f.Existing, step.CompleteParams.UserLogin, "the owner's own login must be the one renewed")
	require.Equal(t, OwnerMXID, step.CompleteParams.UserLogin.UserMXID)
	require.Equal(t, 1, f.Old.Disconnects(), "the previous client must stop once")
	require.NotSame(t, f.Old, f.Existing.Client)
	require.Empty(t, f.Candidate.GetUserLoginIDs())
	decision := capture.ForLogin(f.Existing.ID)
	require.NotNil(t, decision, "the proof must reach the login step's context")
	require.Equal(t, Proof, decision.Proof)
	f.requireRows(t)
}

// RequireHandedOver checks a sign-in whose owner lives on another shard: refused here with the session attached, and
// this shard's own rows left alone.
func (f *Fixture) RequireHandedOver(t *testing.T, err error) *bridgev2.LoginHandoff {
	t.Helper()
	var refused bridgev2.RespError
	require.True(t, errors.As(err, &refused), "want the other-shard refusal to reach the provisioning API, got %v", err)
	handoff, ok := refused.ExtraData["login_handoff"].(*bridgev2.LoginHandoff)
	require.True(t, ok, "the refusal must carry the session")
	require.Equal(t, f.Existing.ID, handoff.LoginID)
	require.Equal(t, 0, f.Old.Disconnects())
	f.requireRows(t)
	return handoff
}

func (f *Fixture) requireRows(t *testing.T) {
	t.Helper()
	var owner, room string
	var logins int
	require.NoError(t, f.Raw.QueryRow("SELECT COUNT(*) FROM user_login").Scan(&logins))
	require.Equal(t, 1, logins)
	require.NoError(t, f.Raw.QueryRow("SELECT user_mxid FROM user_login WHERE id=$1", string(f.Existing.ID)).Scan(&owner))
	require.Equal(t, string(OwnerMXID), owner)
	require.NoError(t, f.Raw.QueryRow("SELECT mxid FROM portal WHERE receiver=$1", string(f.Existing.ID)).Scan(&room))
	require.Equal(t, string(Room), room)
}
