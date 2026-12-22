package bridgev2

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"

	"github.com/rs/zerolog"

	"maunium.net/go/mautrix/bridgev2/database"
	"maunium.net/go/mautrix/bridgev2/networkid"
	"maunium.net/go/mautrix/bridgev2/status"
)

const (
	errCodeOtherShard  = "FI.MAU.BRIDGE.LOGIN_ADMISSION_OTHER_SHARD"
	loginHandoffExtra  = "login_handoff"
	loginHandoffHidden = "[login handoff]"
)

// LoginHandoff is a session made on one shard for an account whose login lives on another one: what the owner's shard
// needs to make the login there. Metadata is the connector's own, as the database stores it, so the owner's shard brings
// the login up the way it does after a restart. It holds the session's secrets: it only travels in the refusal's body,
// to the authenticated gateway, and never prints.
type LoginHandoff struct {
	LoginID       networkid.UserLoginID `json:"login_id"`
	RemoteName    string                `json:"remote_name"`
	RemoteProfile status.RemoteProfile  `json:"remote_profile"`
	Metadata      json.RawMessage       `json:"metadata"`
}

func (LoginHandoff) String() string                          { return loginHandoffHidden }
func (LoginHandoff) GoString() string                        { return loginHandoffHidden }
func (LoginHandoff) MarshalZerologObject(evt *zerolog.Event) { evt.Bool("login_handoff", true) }

// LoginHandoffReplacer is implemented by a client that holds something outside the login's own row (a runtime session).
// The returned function runs once the login was replaced by a handed-over one, never when the handoff failed.
type LoginHandoffReplacer interface {
	PrepareHandoffReplacement(ctx context.Context) func(context.Context)
}

var ErrBadLoginHandoff = RespError{
	ErrCode:    "FI.MAU.BRIDGE.BAD_LOGIN_HANDOFF",
	Err:        "The login could not be handed over.",
	StatusCode: http.StatusBadRequest,
}

// ErrLoginHandoffOff is answered while this shard has no admission yet: the caller then goes on as with an image that
// does not know the route (404), using the login that is already here.
var ErrLoginHandoffOff = RespError{
	ErrCode:    "FI.MAU.BRIDGE.LOGIN_HANDOFF_OFF",
	Err:        "This server does not take logins over.",
	StatusCode: http.StatusNotFound,
}

// OtherShardError is the refusal of a login whose permanent owner lives on another shard.
func OtherShardError(decision *LoginAdmission) RespError {
	return RespError{
		ErrCode:    errCodeOtherShard,
		Err:        "Continue signing in on the account's original server.",
		StatusCode: http.StatusConflict,
		ExtraData:  map[string]any{"login_admission": decision},
	}
}

// withLoginHandoff adds the session just made to an other-shard refusal. Any other error is returned as it is.
func withLoginHandoff(ctx context.Context, err error, data *database.UserLogin) error {
	var refused RespError
	if !errors.As(err, &refused) || refused.ErrCode != errCodeOtherShard || refused.ExtraData == nil {
		return err
	}
	metadata, marshalErr := json.RawMessage("{}"), error(nil)
	if data.Metadata != nil { // a login can be nothing but its ID (iMessage: the phone's install)
		metadata, marshalErr = json.Marshal(data.Metadata)
	}
	if marshalErr != nil {
		// The error could echo a value of the session.
		zerolog.Ctx(ctx).Error().Msg("Failed to marshal the login to hand over to its own shard")
		return err
	}
	refused.ExtraData = maps.Clone(refused.ExtraData)
	refused.ExtraData[loginHandoffExtra] = &LoginHandoff{
		LoginID: data.ID, RemoteName: data.RemoteName, RemoteProfile: data.RemoteProfile, Metadata: metadata,
	}
	return refused
}

// AcceptLoginHandoff makes this user's login from a session another shard made for it. The user is the permanent owner
// that admission named; admission is asked again, so a handoff can neither take over nor misplace a login. The login
// keeps its ID, Matrix user and rooms, and is connected as at startup.
func (user *User) AcceptLoginHandoff(ctx context.Context, handoff *LoginHandoff) (*UserLogin, error) {
	if user.Bridge.LoginAdmission == nil && (user.Bridge.Config == nil || user.Bridge.Config.LoginAdmission == nil) {
		return nil, ErrLoginHandoffOff
	}
	if handoff == nil || handoff.LoginID == "" || len(handoff.Metadata) == 0 || bytes.Equal(bytes.TrimSpace(handoff.Metadata), []byte("null")) {
		return nil, ErrBadLoginHandoff
	}
	var metadata any
	if metaTypes := user.Bridge.Network.GetDBMetaTypes(); metaTypes.UserLogin != nil {
		metadata = metaTypes.UserLogin()
		if json.Unmarshal(handoff.Metadata, metadata) != nil {
			return nil, ErrBadLoginHandoff
		}
	}
	existing, err := user.Bridge.GetExistingUserLoginByID(ctx, handoff.LoginID)
	if err != nil {
		return nil, err
	}
	var cleanup func(context.Context)
	if existing != nil { // this user's own, or the one admission lets it replace (NewLogin refuses any other)
		if replacer, ok := existing.Client.(LoginHandoffReplacer); ok {
			cleanup = replacer.PrepareHandoffReplacement(ctx)
		}
	}
	login, err := user.NewLogin(ctx, &database.UserLogin{
		ID: handoff.LoginID, RemoteName: handoff.RemoteName, RemoteProfile: handoff.RemoteProfile, Metadata: metadata,
	}, &NewLoginParams{requireOwner: true})
	if err != nil {
		var refused RespError
		if errors.As(err, &refused) && refused.ExtraData[loginHandoffExtra] != nil {
			refused.ExtraData = maps.Clone(refused.ExtraData)
			delete(refused.ExtraData, loginHandoffExtra)
			return nil, refused
		}
		return nil, err
	}
	if cleanup != nil {
		cleanup(context.WithoutCancel(ctx))
	}
	go login.Client.Connect(login.Log.WithContext(login.Bridge.BackgroundCtx))
	return login, nil
}
