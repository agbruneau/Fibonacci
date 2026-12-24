import type { ReactElement } from 'react';
import { AlertIcon } from './Icons';

export interface ErrorBannerProps {
  title: string;
  message: string;
  severity?: 'danger' | 'warn' | 'info' | 'ok';
  onDismiss?: () => void;
  actionLabel?: string;
  onAction?: () => void;
}

export function ErrorBanner({
  title,
  message,
  severity = 'danger',
  onDismiss,
  actionLabel,
  onAction,
}: ErrorBannerProps): ReactElement {
  const role = severity === 'danger' ? 'alert' : 'status';
  return (
    <div className={`banner banner-${severity}`} role={role}>
      <div className="flex-row gap-3">
        <AlertIcon />
        <div className="banner-body">
          <strong className="banner-title">{title}</strong>
          <span className="text-sm text-secondary">{message}</span>
        </div>
      </div>

      <div className="flex-row gap-2">
        {actionLabel && onAction && (
          <button type="button" className="btn btn-secondary btn-sm" onClick={onAction}>
            {actionLabel}
          </button>
        )}
        {onDismiss && (
          <button type="button" className="btn btn-ghost btn-sm" onClick={onDismiss}>
            Fermer
          </button>
        )}
      </div>
    </div>
  );
}
