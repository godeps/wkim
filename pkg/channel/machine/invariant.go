// Modified for wkim: relocated pinned WuKongIM Go imports.
package machine

import ch "github.com/godeps/wkim/pkg/channel"

// CheckInvariants validates cheap runtime ordering invariants.
func (s *ChannelState) CheckInvariants() error {
	if s.CheckpointHW > s.HW || s.HW > s.LEO {
		return ch.ErrInvalidConfig
	}
	return nil
}
