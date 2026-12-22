package matrix

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"go.mau.fi/util/dbutil"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/appservice"
	"maunium.net/go/mautrix/bridgev2/bridgeconfig"
	"maunium.net/go/mautrix/id"
	"maunium.net/go/mautrix/sqlstatestore"
)

func TestKnowsHungryProfileSetUpdatesCachedMembers(t *testing.T) {
	const (
		ghost  = id.UserID("@g:test")
		oldURL = "mxc://test/old"
		newURL = "mxc://test/new"
	)
	rooms := []id.RoomID{"!a:test", "!b:test"}

	run := func(t *testing.T, software bridgeconfig.HomeserverSoftware, serverAvatar, serverName string) (*Connector, *ASIntent) {
		ctx := zerolog.Nop().WithContext(context.Background())
		raw, err := sql.Open("sqlite3", ":memory:")
		require.NoError(t, err)
		raw.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = raw.Close() })
		db, err := dbutil.NewWithDB(raw, "sqlite3")
		require.NoError(t, err)
		store := sqlstatestore.NewSQLStateStore(db, dbutil.ZeroLogger(zerolog.Nop()), false)
		require.NoError(t, store.Upgrade(ctx))
		for _, room := range rooms {
			_, err = raw.Exec(`INSERT INTO mx_user_profile (room_id, user_id, membership, displayname, avatar_url) VALUES (?, ?, 'join', 'old', ?)`, room, ghost, oldURL)
			require.NoError(t, err)
			require.NoError(t, store.MarkMembersFetched(ctx, room))
		}
		require.NoError(t, store.MarkRegistered(ctx, ghost))

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPut {
				_, _ = w.Write([]byte("{}"))
			} else if strings.HasSuffix(r.URL.Path, "/avatar_url") {
				_ = json.NewEncoder(w).Encode(map[string]string{"avatar_url": serverAvatar})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]string{"displayname": serverName})
			}
		}))
		t.Cleanup(srv.Close)

		as := appservice.Create()
		require.NoError(t, as.SetHomeserverURL(srv.URL))
		as.HomeserverDomain = "test"
		as.Registration = &appservice.Registration{SenderLocalpart: "bot"}
		as.StateStore = store
		as.SpecVersions = &mautrix.RespVersions{UnstableFeatures: map[string]bool{"com.beeper.hungry": true}}
		conn := &Connector{AS: as, StateStore: store, Config: &bridgeconfig.Config{}}
		conn.Bot = as.BotIntent()
		conn.Config.Homeserver.Software = software
		return conn, &ASIntent{Connector: conn, UserID: ghost, getIntent: as.Intent}
	}
	check := func(t *testing.T, conn *Connector, wantAvatar id.ContentURIString, wantName string) {
		ctx := zerolog.Nop().WithContext(context.Background())
		for _, room := range rooms {
			members, err := conn.GetMembers(ctx, room)
			require.NoError(t, err)
			require.Equal(t, wantAvatar, members[ghost].AvatarURL, string(room))
			require.Equal(t, wantName, members[ghost].Displayname, string(room))
		}
	}

	t.Run("hungry updates the cache", func(t *testing.T) {
		ctx := context.Background()
		conn, intent := run(t, bridgeconfig.SoftwareHungry, oldURL, "old")
		require.NoError(t, intent.SetAvatarURL(ctx, newURL))
		require.NoError(t, intent.SetDisplayName(ctx, "new"))
		check(t, conn, newURL, "new")
	})
	t.Run("hungry updates the cache when the server already has the value", func(t *testing.T) {
		ctx := context.Background()
		conn, intent := run(t, bridgeconfig.SoftwareHungry, newURL, "new")
		require.NoError(t, intent.SetAvatarURL(ctx, newURL))
		require.NoError(t, intent.SetDisplayName(ctx, "new"))
		check(t, conn, newURL, "new")
	})
	t.Run("standard homeserver leaves the cache alone", func(t *testing.T) {
		ctx := context.Background()
		conn, intent := run(t, bridgeconfig.SoftwareStandard, oldURL, "old")
		require.NoError(t, intent.SetAvatarURL(ctx, newURL))
		require.NoError(t, intent.SetDisplayName(ctx, "new"))
		check(t, conn, oldURL, "old")
	})
}
