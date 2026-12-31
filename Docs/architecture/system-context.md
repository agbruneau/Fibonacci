# Contexte système global — C4 Niveau 1 (Plateforme `Fib`)

Vue externe de la plateforme `Fib` illustrant sa souveraineté locale (`0 CU / 0 USD`, `100 %` hors-ligne par défaut, HTTP loopback strict) et ses deux extensions périphériques strictement opt-in (débordement GPU distant éphémère et vérification publique hors-ligne en navigateur).

```mermaid
C4Context
    title Contexte système — Plateforme Fib (C4 Niveau 1)

    Person(researcher, "Chercheur HPC / Opérateur", "Pilote les calculs F(N) et L(N), compare les moteurs et vérifie les certificats TitanCert via FibCockpit Web ou CLI")
    Person(auditor, "Auditeur tiers / Vérificateur", "Vérifie hors-ligne des certificats TitanCert ou des trames .fibc / .lucc sans installer la chaîne de calcul")

    System(fib_platform, "Plateforme Fib (Monorepo agbruneau/Fibonacci)", "Fédération déterministe de 4 modules Go 1.26.1 isolés (FibCalc CPU, FibTitan GPU/OOC, FibColab, FibCockpit) + preuves formelles Z3/TLA+")

    System_Ext(local_hw, "Station locale Windows 11 + WSL2 ou Linux natif + GPU NVIDIA", "CPU multi-cœurs, RAM DDR5, GPU CUDA (WDDM ou Linux), stockage NVMe ext4 VHDX SparseFile (0 CU / 0 USD)")
    System_Ext(cloud_burst, "Cloud GPU éphémère opt-in (Google Colab & VMs SSH)", "Exécution distante ponctuelle gardée par double barrière FinOps (--yes-spend-cu / --yes-spend-usd) et purge D-08")
    System_Ext(offline_browser, "Navigateur Web hors-ligne (Portail WASM)", "Exécute titancert.wasm sur File.slice() 16 MiB en RAM O(1) (0 serveur distant, 0 CDN, 0 télémétrie)")

    Rel(researcher, fib_platform, "Pilote sur http://127.0.0.1:8787 (HTTP loopback strict, 0 TLS) ou en CLI locale")
    Rel(fib_platform, local_hw, "Exécute les calculs RAM/VRAM/NVMe OOC et purge 100 % du spill (D-08)")
    Rel(fib_platform, cloud_burst, "Provisionne (Colab ADC) ou connecte (OpenSSH durci), certifie (Ed25519 /dev/shm) et libère sur opt-in explicite")
    Rel(auditor, offline_browser, "Inspecte .cert.json, .fibc et .lucc localement")
    Rel(fib_platform, offline_browser, "Génère le bundle autonome GPU/build/verifier/")
```

### Repères de périmètre

- **Souveraineté locale (`0 CU / 0 USD`)** : l'interface `FibCockpit` n'écoute qu'en HTTP loopback (`127.0.0.1`, `localhost` ou `::1` ; défaut `127.0.0.1:8787`, `0` TLS) et aucun calcul local ni aucune porte qualité ne requiert d'accès Internet.
- **Débordement cloud opt-in** : `--provider colab` (Compute Units `CU`, arrêt automatique `SessionLease` + `leases.json`) et `--provider ssh` (facturation `USD/h` sur VM GPU NVMe tierce, purge `D-08` automatique mais résiliation manuelle de la VM dans la console fournisseur rappelée par `teardown_notice`).
- **Vérification publique décentralisée** : `make -C GPU build-wasm` assemble le bundle autonome `GPU/build/verifier/` (`titancert.wasm`, `wasm_exec.js`, `web/verifier/*`) utilisable sans backend ni CDN.

---
[← Retour au hub des vues](./README.md) · Synthèse associée : [`SAD.md` §1 et §3](../SAD.md#3-vue-conceptuelle-de-la-solution).
