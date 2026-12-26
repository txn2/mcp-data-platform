package storagecap

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
)

// Worst is the fullest store and the one that fills up first, by the name each
// one's levels have in the settings (#3514). A store with no known capacity is
// in neither.
func Worst(r Report) levelalert.Readings {
	out := levelalert.Readings{}
	for _, s := range r.Stores {
		if s.PercentUsed != nil {
			out.Add("used_percent", levelalert.Reading{Value: *s.PercentUsed, Of: s.Name}, false)
		}
		if s.DaysLeft != nil {
			out.Add("days_left", levelalert.Reading{Value: *s.DaysLeft, Of: s.Name}, true)
		}
	}
	return out
}

// Installed is the bucket budgets the platform was installed with, which one
// saved in Settings replaces.
func (s *Service) Installed() map[string]int64 { return s.d.EnvBudgets }

// CheckCluster reads the disks of a cluster that may not be saved yet, through
// the client the samples are read with, and keeps nothing. The error is an
// InvalidClusterError for an address that is none.
func (s *Service) CheckCluster(ctx context.Context, cfg SeaweedFS) (ClusterCapacity, error) {
	cfg, err := validSeaweedFS(cfg)
	if err != nil {
		return ClusterCapacity{}, &InvalidClusterError{Msg: err.Error()}
	}
	if cfg.MasterURL == "" {
		return ClusterCapacity{}, &InvalidClusterError{Msg: "Type the address of the SeaweedFS master."}
	}
	return ReadSeaweedFS(ctx, s.d.HTTP, cfg)
}

// InvalidClusterError is a cluster's address that cannot be asked.
type InvalidClusterError struct{ Msg string }

func (e *InvalidClusterError) Error() string { return e.Msg }
