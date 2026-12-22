package sqlstatestore

import (
	"context"
	"fmt"

	"go.mau.fi/util/confusable"

	"maunium.net/go/mautrix/id"
)

// Knows: knows-homeserver (hungry) updates its member rows on a profile change without sending member events,
// so the bridge's cached copy is updated here. Only the non-nil fields are changed, in every room of the user.
func (store *SQLStateStore) KnowsSetCachedProfile(ctx context.Context, userID id.UserID, displayname *string, avatarURL *id.ContentURIString) error {
	if userID == "" {
		return fmt.Errorf("user ID is empty")
	}
	if displayname != nil {
		var nameSkeleton []byte
		if !store.DisableNameDisambiguation && len(*displayname) > 0 {
			arr := confusable.SkeletonHash(*displayname)
			nameSkeleton = arr[:]
		}
		_, err := store.Exec(ctx, "UPDATE mx_user_profile SET displayname=$2, name_skeleton=$3 WHERE user_id=$1", userID, *displayname, nameSkeleton)
		if err != nil {
			return err
		}
	}
	if avatarURL != nil {
		_, err := store.Exec(ctx, "UPDATE mx_user_profile SET avatar_url=$2 WHERE user_id=$1", userID, *avatarURL)
		if err != nil {
			return err
		}
	}
	return nil
}
