import type { ReactElement } from 'react';
import type { ProofStatus } from '../types/api';

export interface ProofBadgeProps {
  status: ProofStatus | string | undefined;
  showDetail?: boolean;
}

interface ProofPresentation {
  cssClass: string;
  shortLabel: string;
  description: string;
}

const PROOF_MAP: Readonly<Record<ProofStatus, ProofPresentation>> = {
  LOCAL_FIBC_VERIFIED_END_TO_END: {
    cssClass: 'proof-e2e',
    shortLabel: 'FIBC local vérifié E2E',
    description: 'Trame binaire .fibc locale vérifiée de bout en bout (résidus + SHA-256 + Merkle).',
  },
  VERIFIED_END_TO_END: {
    cssClass: 'proof-e2e',
    shortLabel: 'Vérifié E2E',
    description: 'Preuve cryptographique complète vérifiée de bout en bout sur la trame FIBC.',
  },
  REMOTE_DUAL_ENGINE_AGREEMENT: {
    cssClass: 'proof-dual',
    shortLabel: 'Accord double moteur distant',
    description: 'Concordance indépendante CPU × GPU confirmée sur la session distante Colab.',
  },
  CERT_CONSISTENT_NOT_E2E_PROOF: {
    cssClass: 'proof-consistent',
    shortLabel: 'Cert cohérent (≠ preuve E2E)',
    description: 'TitanCert v1.1 cohérent en métadonnées (politique D-08 sans .fibc local conservé).',
  },
  REMOTE_CERT_CONSISTENT: {
    cssClass: 'proof-consistent',
    shortLabel: 'Cert distant cohérent',
    description: 'Attestation TitanCert distante cohérente (sans rapatriement .fibc local).',
  },
  NONE: {
    cssClass: 'proof-unknown',
    shortLabel: 'Aucune attestation',
    description: 'Aucune preuve cryptographique attachée à cette exécution.',
  },
};

export function ProofBadge({ status, showDetail = false }: ProofBadgeProps): ReactElement {
  if (!status) {
    return (
      <span className="proof-badge proof-unknown" title="Aucun statut de preuve disponible">
        Non attesté
      </span>
    );
  }

  const info = (PROOF_MAP as Readonly<Record<string, ProofPresentation>>)[status];
  if (!info) {
    return (
      <span className="proof-badge proof-unknown" title={status}>
        {status}
      </span>
    );
  }

  return (
    <span className="flex-col gap-1">
      <span className={`proof-badge ${info.cssClass}`} title={`${status} — ${info.description}`}>
        {info.shortLabel}
      </span>
      {showDetail && (
        <span className="text-xs text-muted">
          <code>{status}</code> — {info.description}
        </span>
      )}
    </span>
  );
}
