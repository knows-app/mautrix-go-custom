package admissiontest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/database"
)

type meta struct {
	Cookies string `json:"cookies"`
}

type network struct{ bridgev2.NetworkConnector }

func (network) Init(*bridgev2.Bridge) {}
func (network) GetDBMetaTypes() database.MetaTypes {
	return database.MetaTypes{UserLogin: func() any { return &meta{} }}
}
func (network) LoadUserLogin(_ context.Context, login *bridgev2.UserLogin) error {
	login.Client = &OldClient{}
	return nil
}

func signIn(ctx context.Context, f *Fixture) (*bridgev2.LoginStep, error) {
	login, err := f.Candidate.NewLogin(ctx, &database.UserLogin{ID: f.Existing.ID, Metadata: &meta{Cookies: "new"}},
		&bridgev2.NewLoginParams{DeleteOnConflict: true})
	if err != nil {
		return nil, err
	}
	return &bridgev2.LoginStep{Type: bridgev2.LoginStepTypeComplete,
		CompleteParams: &bridgev2.LoginCompleteParams{UserLoginID: login.ID, UserLogin: login}}, nil
}

func TestFixtureHoldsForAStockLogin(t *testing.T) {
	f := New(t, network{}, "remote-1", &meta{Cookies: "old"})
	ctx, capture := Context(t)
	step, err := signIn(ctx, f)
	require.NoError(t, err)
	f.RequireOwnerKept(t, step, capture)
	require.Equal(t, "new", f.Existing.Metadata.(*meta).Cookies)
}

func TestFixtureHoldsForAnotherShard(t *testing.T) {
	f := New(t, network{}, "remote-1", &meta{Cookies: "old"})
	f.SetOwnerElsewhere()
	ctx, _ := Context(t)
	_, err := signIn(ctx, f)
	require.JSONEq(t, `{"cookies":"new"}`, string(f.RequireHandedOver(t, err).Metadata))
}
