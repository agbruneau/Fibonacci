# Contexte système global — C4 Niveau 1 (Plateforme `Fib`)

Vue externe de la plateforme `Fib` illustrant sa souveraineté locale (`0 CU / 0 USD`, `100 %` hors-ligne par défaut) et ses deux extensions périphériques strictement opt-in (débordement GPU distant éphémère et vérification publique hors-ligne en navigateur).

```mermaid
C4Context
    title Contexte système — Plateforme Fib (C4 Niveau 1)

    Person(researcher, "Chercheur HPC / Opérateur", "Pilote les calculs F(N) et L(N), compare les moteurs et vérifie les certificats TitanCert via Cockpit Web ou CLI")
    Person(auditor, "Auditeur tiers / Vérificateur", "Vérifie hors-ligne des certificats TitanCert ou des trames .fibc / .lucc sans installer la chaîne de calcul")

    System(fib_platform, "Plateforme Fib (Monorepo agbruneau/Fibonacci)", "Fédération déterministe de 4 modules Go isolés (FibCalc CPU, FibTitan GPU/OOC, FibColab, FibCockpit) + preuves formelles Z3/TLA+")

    System_Ext(local_hw, "Station locale Windows 11 + WSL2 + GPU NVIDIA", "CPU multi-cœurs, RAM DDR5, GPU CUDA sous WDDM, stockage NVMe ext4 VHDX SparseFile (0 CU / 0 USD)")
    System_Ext(cloud_burst, "Cloud GPU éphémère opt-in (Google Colab & VMs SSH)", "Exécution distante ponctuelle gardée par double barrière FinOps (--yes-spend-cu / --yes-spend-usd) et purge D-08")
    System_Ext(offline_browser, "Navigateur Web hors-ligne (Portail WASM)", "Exécute titancert.wasm sur File.slice() 16 MiB en RAM O(1) (0 serveur, 0 CDN, 0 télémétrie)")

    Rel(researcher, fib_platform, "Pilote sur 127.0.0.1:8787 (HTTPS/HTTP loopback) ou en CLI locale")
    Rel(fib_platform, local_hw, "Exécute les calculs RAM/VRAM/NVMe OOC et purge 100 % du spill (D-08)")
    Rel(fib_platform, cloud_burst, "Provisionne, certifie (Ed25519 /dev/shm) et libère (SessionLease) sur opt-in explicite")
    Rel(auditor, offline_browser, "Inspecte .cert.json, .fibc et .lucc localement")
    Rel(fib_platform, offline_browser, "Génère le bundle autonome GPU/build/verifier/")
```

---
[← Retour au hub des vues](./README.md) · Synthèse associée : [`SAD.md` §1 & §3](../SAD.md#3-vue-conceptuelle-de-la-solution).
