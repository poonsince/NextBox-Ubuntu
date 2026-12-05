package app

import (
	"net"
	"testing"
)

func TestExclusionAdapterEligibility(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags net.Flags
		want  bool
	}{
		{"nextbox0", net.FlagUp, false},
		{"NextBox", net.FlagUp, false},
		{"lo", net.FlagUp | net.FlagLoopback, false},
		{"ens33", net.FlagUp, true},
		{"tailscale0", net.FlagUp, true},
		{"wg0", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := exclusionAdapterEligible(net.Interface{Name: tc.name, Flags: tc.flags}); got != tc.want {
				t.Fatalf("exclusion picker eligibility = %v, want %v", got, tc.want)
			}
		})
	}
}
