# Flux de sonde matérielle et de planification pré-vol (`doctor` & `plan`)

Résolution paresseuse des ressources hôtes et sélection déterministe du régime $\mathcal{R}_0..\mathcal{R}_3$ dans [`internal/sysinfo/probe.go`](../../../internal/sysinfo/probe.go), [`plan.go`](../../../internal/sysinfo/plan.go) et [`toom.go`](../../../internal/sysinfo/toom.go).

```mermaid
flowchart TD
    A["PlanExecution(opts, host) : validation TargetN <= 2,5e18 et Sequence in {fib, lucas, pair}"] --> B["Calcul exact Q128 (estimateBitlenExact / estimateLucasBitlenExact) -> ResultBytes"]
    B --> C{"ShouldUseInproc(engine, TargetN, LeafLimbsOverride) ?"}
    C -- "oui (inproc ou auto <= 50M sans --leaf-limbs)" --> D{"TargetN <= 93 (fib) ou <= 92 (lucas/pair) ?"}
    D -- "oui" --> E["Régime R0 : uint64-registers (4 KiB RAM, 0 o disque, 0 sonde OS)"]
    D -- "non" --> F["Régime R1 : inproc-big-int (max(64 KiB, 6 × ResultBytes) ; ProbeRAMOnly si TargetN > 50M)"]
    F --> F2{"TargetN <= 50M ou PeakRAM <= RAMAvail ?"}
    F2 -- "oui" --> M["ExecutionPlan OK (DiskProfile A ou B si natif, EstimatedCostSec, EstimatedTBWGiB)"]
    F2 -- "non" --> N["Rejet fail-closed ERR_PREFLIGHT_RAM / ERR_PREFLIGHT_DISK (ExitRuntimeIO = 4)"]
    C -- "non (R2 / R3 ou engine cpu/cuda)" --> G["sysinfo.Probe : RAMAvail, SpillFSSafe, min(statfs(spill), statfs(/mnt/c)) - 35 GiB, io_backend_mode, nvidia-smi"]
    G --> H["Résolution moteur (cuda si GPU et fibtitan-cuda disponible, sinon repli cpu) & calibration feuille (GPU VRAM D-02 : 1,50..10,00 GiB ou CPU 45 % RAMAvail)"]
    H --> I{"parentLimbs <= LeafLimbs ?"}
    I -- "oui (R2 direct-15smooth)" --> J["Régime R2 : Next15SmoothLen, 100%_RAM, PeakDiskBytes = 0 (4× CUDA GPU-Garner ou 10× CPU)"]
    J --> J2{"PeakRAM <= RAMAvail ?"}
    J2 -- "oui" --> M
    J2 -- "non" --> N
    I -- "non (R3)" --> K["Régime R3 : contrôle SpillFSSafe + SolveOptimalToomChain (off/sb2/sb3 + chaînes {6,5,4,3,2} min(T_GPU + T_NVMe) ; mode 100%_RAM ou spill NVMe)"]
    K --> L{"SpillFSSafe, PeakRAM <= RAMAvail - 6 GiB et PeakDisk <= DiskUsable ?"}
    L -- "oui" --> M
    L -- "non" --> N
```

---
[← Retour au hub d'architecture](../README.md) · Légende narrative : [`ARCH.md` §8](../../ARCH.md#8-planification-pré-vol-et-profils-matériels).
