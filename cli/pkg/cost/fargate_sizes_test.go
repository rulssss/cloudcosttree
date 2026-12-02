package cost

import "testing"

func TestSnapToValidFargateSizeExactMatch(t *testing.T) {
	vcpu, mem, ok := snapToValidFargateSize(0.25, 0.5)
	if !ok || vcpu != 0.25 || mem != 0.5 {
		t.Errorf("got (%v, %v, %v), want (0.25, 0.5, true)", vcpu, mem, ok)
	}
}

func TestSnapToValidFargateSizeRoundsUpMemoryWithinSameTier(t *testing.T) {
	// 0.25 vCPU supports 0.5/1/2 GB -- a declared 0.7GB must snap up to 1,
	// never down to 0.5 (which would understate what Fargate actually
	// bills).
	vcpu, mem, ok := snapToValidFargateSize(0.25, 0.7)
	if !ok || vcpu != 0.25 || mem != 1 {
		t.Errorf("got (%v, %v, %v), want (0.25, 1, true)", vcpu, mem, ok)
	}
}

func TestSnapToValidFargateSizeMemoryForcesLargerVCPUTier(t *testing.T) {
	// 0.25 vCPU's memory ceiling is 2GB -- a declared 10GB request (even at
	// a small declared cpu) must move up to a vCPU tier that actually
	// supports 10GB, not just whatever tier the cpu alone would pick.
	vcpu, mem, ok := snapToValidFargateSize(0.25, 10)
	if !ok {
		t.Fatal("expected ok=true, got false")
	}
	if mem < 10 {
		t.Errorf("snapped memory %v is below the declared 10GB request", mem)
	}
	if vcpu <= 0.25 {
		t.Errorf("snapped vCPU %v should have moved up from 0.25 to cover 10GB", vcpu)
	}
}

func TestSnapToValidFargateSizeZeroDefaultsToSmallestTier(t *testing.T) {
	vcpu, mem, ok := snapToValidFargateSize(0, 0)
	if !ok || vcpu != 0.25 || mem != 0.5 {
		t.Errorf("got (%v, %v, %v), want the smallest real tier (0.25, 0.5, true)", vcpu, mem, ok)
	}
}

func TestSnapToValidFargateSizeExceedsLargestTier(t *testing.T) {
	_, _, ok := snapToValidFargateSize(32, 200)
	if ok {
		t.Error("expected ok=false for a request beyond every real Fargate tier, got true")
	}
}

func TestSnapToValidFargateSizeLargestTierBoundary(t *testing.T) {
	vcpu, mem, ok := snapToValidFargateSize(16, 120)
	if !ok || vcpu != 16 || mem != 120 {
		t.Errorf("got (%v, %v, %v), want (16, 120, true) -- the real documented ceiling", vcpu, mem, ok)
	}
}
