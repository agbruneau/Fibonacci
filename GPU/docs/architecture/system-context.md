# Contexte système — C4 Niveau 1 (`GPU/` FibTitan)

`FibTitan` vu de l'extérieur : l'opérateur (ou un orchestrateur boîte noire du monorepo), le noyau OS / stockage NVMe, l'accélérateur GPU NVIDIA et le navigateur hors-ligne du vérificateur public.

```mermaid
C4Context
    title Diagramme de contexte système — FibTitan (C4 Niveau 1)

    Person(user, "Opérateur / Chercheur", "Exécute fibtitan en CLI locale ou inspecte des preuves TitanCert / FIBC / LUCC hors-ligne")
    System_Ext(orch, "Orchestrateurs boîte noire", "FibColab (Colab/) et FibCockpit (Cockpit/) pilotant fibtitan uniquement par CLI --json (0 import Go)")

    System(fibtitan, "FibTitan (GPU/)", "Moteur autonome Fibonacci & Lucas R0..R3 (Go 0-dep + workers C++20 / CUDA + vérificateur WASM hors-ligne, 0 CU local)")

    System_Ext(osfs, "OS Linux / WSL2 / Windows & NVMe", "Signaux OS, sonde RAM/statfs, ext4 VHDX SparseFile, io_uring / O_DIRECT, perforation PUNCH_HOLE et purge zéro résidu (D-08)")
    System_Ext(gpu, "GPU NVIDIA (sm_80..sm_120)", "Accélérateur CUDA pour feuilles NTT 15-smooth 3×64 bits et CRT GPU-Garner 192 bits")
    System_Ext(browser, "Navigateur Web local (100 % hors-ligne)", "Exécute titancert.wasm + File.slice() 16 MiB en RAM O(1) (0 CDN, 0 requête externe)")

    Rel(user, fibtitan, "Invoque calc, list, verify, plan, doctor, campaign, version, help")
    Rel(orch, fibtitan, "Invoque CLI --json et lit les rapports/certificats")
    Rel(fibtitan, osfs, "Sonde RAM/disque, gère les dalles OOC SlabFile et purge 100 % des fichiers temporaires (D-08)")
    Rel(fibtitan, gpu, "Exécute les 12 kernels CUDA 0-spill et sonde nvidia-smi")
    Rel(user, browser, "Vérifie localement .cert.json, .fibc et .lucc via build/verifier/")
```

---
[← Retour au hub d'architecture](./README.md) · Légende narrative : [`ARCH.md` §1](../ARCH.md#1-vue-densemble-du-module).
