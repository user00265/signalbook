// Package lease provides distributed lease coordination and instance heartbeat tracking.
package lease

import (
	"context"
	"errors"
	"time"

	"github.com/user00265/signalbook/internal/store/model"
)

var (
	errEmptyLeaseName  = errors.New("lease name is required")
	errEmptyHolderID   = errors.New("lease holder ID is required")
	errEmptyInstanceID = errors.New("instance ID is required")
	errNonPositiveTTL  = errors.New("ttl must be positive")
)

// Store coordinates exclusive leases and replica liveness heartbeats.
type Store interface {
	Acquire(ctx context.Context, name, holderID string, ttl time.Duration) (bool, error)
	Renew(ctx context.Context, name, holderID string, ttl time.Duration) (bool, error)
	Release(ctx context.Context, name, holderID string) error
	Heartbeat(ctx context.Context, hb model.InstanceHeartbeat, ttl time.Duration) error
	ListInstances(ctx context.Context) ([]model.InstanceHeartbeat, error)
}

func validateLeaseArgs(name, holderID string, ttl time.Duration) error {
	if name == "" {
		return errEmptyLeaseName
	}
	if holderID == "" {
		return errEmptyHolderID
	}
	if ttl <= 0 {
		return errNonPositiveTTL
	}
	return nil
}
