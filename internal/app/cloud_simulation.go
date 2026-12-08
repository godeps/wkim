// Modified for wkim: relocated pinned WuKongIM Go imports.
package app

import (
	"time"

	cloudsimfake "github.com/godeps/wkim/internal/infra/cloudsim/fake"
	cloudsim "github.com/godeps/wkim/internal/usecase/cloudsim"
)

// NewFakeCloudSimulationControlPlane composes the persistent fake inventory adapter.
func NewFakeCloudSimulationControlPlane(statePath string, now func() time.Time) (*cloudsim.ControlPlane, error) {
	provider, err := cloudsimfake.Open(cloudsimfake.Options{StatePath: statePath, Now: now})
	if err != nil {
		return nil, err
	}
	return cloudsim.NewControlPlane(provider, now), nil
}
