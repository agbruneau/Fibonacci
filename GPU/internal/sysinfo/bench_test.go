package sysinfo

import (
	"testing"
)

func BenchmarkNext15SmoothLen(b *testing.B) {
	inputs := []uint64{1024, 10848, 3 << 20, 3 << 26, 5 << 29}
	b.ReportAllocs()
	b.ResetTimer()
	var sink uint64
	for i := range b.N {
		v, err := Next15SmoothLen(inputs[i%len(inputs)])
		if err != nil {
			b.Fatalf("Next15SmoothLen: %v", err)
		}
		sink ^= v
	}
	if sink == ^uint64(0) {
		b.Log(sink)
	}
}

func BenchmarkSolveOptimalToomChain_2T(b *testing.B) {
	req := ToomPlanRequest{
		OperandLimbs:     10_847_529_901,
		LeafLimbs:        DefaultGPULeafLimbs,
		RAMAvailBytes:    45 << 30,
		PhysFreeBytes:    447 << 30,
		CompactMode:      "auto",
		CheckpointPolicy: "off",
		IsSquare:         true,
		GPUGarner:        true,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		plan, err := SolveOptimalToomChain(req)
		if err != nil || len(plan.Chain) == 0 {
			b.Fatalf("SolveOptimalToomChain: plan=%+v err=%v", plan, err)
		}
	}
}

func BenchmarkPlanExecution_R0_NoProbe(b *testing.B) {
	opts := PlanOptions{
		TargetN: 93,
		Engine:  "auto",
		Format:  "sci",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		plan, err := PlanExecution(opts, nil)
		if err != nil || !plan.OK {
			b.Fatalf("PlanExecution: plan=%+v err=%v", plan, err)
		}
	}
}
