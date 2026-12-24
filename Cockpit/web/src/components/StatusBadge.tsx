import type { ReactElement } from 'react';
import type { JobStatus } from '../types/api';

export type BadgeTone = 'ok' | 'warn' | 'danger' | 'info' | 'accent' | 'muted';

export interface StatusBadgeProps {
  status: JobStatus | 'ok' | 'ready' | 'missing' | 'warning' | 'error' | 'open' | 'connecting' | 'reconnecting' | 'closed' | string;
  label?: string;
}

interface StatusPresentation {
  tone: BadgeTone;
  text: string;
}

const STATUS_MAP: Readonly<Record<string, StatusPresentation>> = {
  completed: { tone: 'ok', text: 'Terminé' },
  ok: { tone: 'ok', text: 'Opérationnel' },
  ready: { tone: 'ok', text: 'Prêt' },
  open: { tone: 'ok', text: 'SSE en direct' },
  running: { tone: 'accent', text: 'En cours' },
  queued: { tone: 'info', text: 'En file' },
  connecting: { tone: 'info', text: 'Connexion SSE…' },
  reconnecting: { tone: 'warn', text: 'Reconnexion SSE…' },
  warning: { tone: 'warn', text: 'Attention' },
  missing: { tone: 'warn', text: 'Absent' },
  canceled: { tone: 'muted', text: 'Annulé' },
  closed: { tone: 'muted', text: 'SSE hors ligne' },
  failed: { tone: 'danger', text: 'Échec' },
  error: { tone: 'danger', text: 'Erreur' },
};

export function StatusBadge({ status, label }: StatusBadgeProps): ReactElement {
  const presentation = STATUS_MAP[status] ?? { tone: 'muted' as BadgeTone, text: status };
  return (
    <span className={`badge badge-${presentation.tone}`}>
      <span className="status-dot" aria-hidden="true" />
      <span>{label ?? presentation.text}</span>
    </span>
  );
}
