package cost

// fargateSizeTier is one of AWS Fargate's fixed vCPU tiers, paired with
// every memory value (GB) AWS actually lets a task at that vCPU request —
// Fargate doesn't bill an arbitrary declared vCPU/memory pair, only a
// small fixed set of combinations (AWS's own published table). A "k8s_workload"
// resource's real declared PodVCPU/PodMemoryGB (pkg/model.Resource) is
// snapped up to the smallest valid combination that covers both before
// pricing — never down, since under-snapping would understate what AWS
// actually bills.
type fargateSizeTier struct {
	VCPU          float64
	ValidMemoryGB []float64
}

// fargateSizeTiers is AWS Fargate's real, documented vCPU/memory
// combination table (Linux/X86_64, platform version 1.4.0+ for the 8/16
// vCPU tiers) — not invented or approximated. Ordered smallest to largest
// so snapToValidFargateSize can stop at the first tier that fits.
var fargateSizeTiers = []fargateSizeTier{
	{VCPU: 0.25, ValidMemoryGB: []float64{0.5, 1, 2}},
	{VCPU: 0.5, ValidMemoryGB: rangeGB(1, 4, 1)},
	{VCPU: 1, ValidMemoryGB: rangeGB(2, 8, 1)},
	{VCPU: 2, ValidMemoryGB: rangeGB(4, 16, 1)},
	{VCPU: 4, ValidMemoryGB: rangeGB(8, 30, 1)},
	{VCPU: 8, ValidMemoryGB: rangeGB(16, 60, 4)},
	{VCPU: 16, ValidMemoryGB: rangeGB(32, 120, 8)},
}

// rangeGB builds an inclusive [start, end] list stepping by step — a
// compact way to express fargateSizeTiers' larger tiers (e.g. the 4 vCPU
// tier's 23 valid 1GB-incrementing memory values) without spelling out
// every literal.
func rangeGB(start, end, step float64) []float64 {
	var values []float64
	for v := start; v <= end+1e-9; v += step {
		values = append(values, v)
	}
	return values
}

// snapToValidFargateSize rounds a declared (vCPU, memory GB) request up to
// the smallest real Fargate combination that covers both — the honest way
// to price a declared request Fargate would never actually bill exactly as
// stated, rather than linearly scaling an arbitrary value. ok is false
// only when cpu/memGB exceeds every real tier (above 16 vCPU / 120GB, i.e.
// a workload Fargate itself can't run at all), in which case the caller
// should report unpriced rather than silently clamping to the largest
// tier.
// SnapToValidFargateSize is the exported form of snapToValidFargateSize, for
// pkg/finops's Fargate right-sizing rule (ruleFargateOverProvisioned) —
// which needs the real target combination for its message, not just a
// repriced total.
func SnapToValidFargateSize(cpu, memGB float64) (snappedVCPU, snappedMemGB float64, ok bool) {
	return snapToValidFargateSize(cpu, memGB)
}

func snapToValidFargateSize(cpu, memGB float64) (snappedVCPU, snappedMemGB float64, ok bool) {
	if cpu <= 0 {
		cpu = fargateSizeTiers[0].VCPU
	}
	if memGB <= 0 {
		memGB = fargateSizeTiers[0].ValidMemoryGB[0]
	}

	for _, tier := range fargateSizeTiers {
		if tier.VCPU+1e-9 < cpu {
			continue
		}
		for _, mem := range tier.ValidMemoryGB {
			if mem+1e-9 >= memGB {
				return tier.VCPU, mem, true
			}
		}
	}
	return 0, 0, false
}
