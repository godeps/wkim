// Modified for wkim: relocated pinned WuKongIM Go imports.
package channelappend

import "github.com/godeps/wkim/pkg/protocol/publication"

// validSendPublication rejects malformed content before routing/allocation,
// including transient sends that will never reach durable storage validation.
func validSendPublication(value []byte) bool {
	return publication.ValidateSend(value) == nil
}
