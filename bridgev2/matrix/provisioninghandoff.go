package matrix

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/rs/zerolog"
	"go.mau.fi/util/exhttp"
	"go.mau.fi/util/exstrings"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/bridgev2"
	"maunium.net/go/mautrix/bridgev2/networkid"
)

// A session's metadata can be larger than the 64 KiB every other route takes (a Snapchat login's state).
const maxLoginHandoffBody = 4 * 1024 * 1024

type respLoginHandoff struct {
	LoginID networkid.UserLoginID `json:"login_id"`
}

// PostLoginHandoff takes a login another shard made for an account whose login lives here (bridgev2.LoginHandoff).
// Its caller is the gateway, with this bridge's provisioning secret; user_id is the permanent owner.
func (prov *ProvisioningAPI) PostLoginHandoff(w http.ResponseWriter, r *http.Request) {
	log := zerolog.Ctx(r.Context())
	// The gateway only. The other routes also take a Matrix user's own token (allow_matrix_auth).
	secret := prov.br.Config.Provisioning.SharedSecret
	if !exstrings.ConstantTimeEqual(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), secret) {
		mautrix.MForbidden.WithMessage("Only the provisioning secret can hand a login over").Write(w)
		return
	}
	body := r.Body
	if r.GetBody != nil {
		if original, err := r.GetBody(); err == nil {
			body = original
		}
	}
	var handoff bridgev2.LoginHandoff
	data, err := io.ReadAll(http.MaxBytesReader(w, body, maxLoginHandoffBody))
	if err != nil {
		mautrix.MTooLarge.WithMessage("Login handoff is too large").Write(w)
		return
	} else if json.Unmarshal(data, &handoff) != nil {
		// Never the decoder's error: it can quote the session.
		mautrix.MNotJSON.WithMessage("Failed to decode request body").Write(w)
		return
	}
	login, err := prov.GetUser(r).AcceptLoginHandoff(r.Context(), &handoff)
	if err != nil {
		log.Err(err).Msg("Failed to take over a login made on another shard")
		RespondWithError(w, err, "Internal error taking over login")
		return
	}
	log.Info().Str("login_id", string(login.ID)).Msg("Took over a login made on another shard")
	exhttp.WriteJSONResponse(w, http.StatusOK, &respLoginHandoff{LoginID: login.ID})
}
