// Knows: our homeserver sometimes answers a send with a short-lived HTTP 500, and the
// Matrix client never retries that. Without a retry the remote message is lost (no
// database row, and backfill starts after newer messages). The send is retried once with
// the same transaction id, which the homeserver deduplicates, so it cannot duplicate.

package bridgev2

import (
	"context"
	"errors"
	"net/http"
	"time"

	"go.mau.fi/util/random"

	"maunium.net/go/mautrix"
)

var knowsSendRetryDelay = 2 * time.Second

func knowsIsHomeserverInternalError(err error) bool {
	var httpErr mautrix.HTTPError
	if errors.As(err, &httpErr) && httpErr.Response != nil && httpErr.Response.StatusCode == http.StatusInternalServerError {
		return true
	}
	var httpErrPtr *mautrix.HTTPError
	if errors.As(err, &httpErrPtr) && httpErrPtr != nil && httpErrPtr.Response != nil && httpErrPtr.Response.StatusCode == http.StatusInternalServerError {
		return true
	}
	var respErr *mautrix.RespError
	return errors.As(err, &respErr) && respErr != nil && respErr.StatusCode == http.StatusInternalServerError
}

func knowsEnsureTxnID(extra *MatrixSendExtra) {
	if extra != nil && extra.TransactionID == "" {
		extra.TransactionID = "knows_" + random.String(24)
	}
}

func knowsWaitRetry(ctx context.Context) bool {
	timer := time.NewTimer(knowsSendRetryDelay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}
