import { useEffect, useState, type ReactElement } from 'react';
import { ContrastIcon } from './Icons';

export type CockpitTheme = 'dark' | 'high-contrast';

const STORAGE_KEY = 'fibcockpit-theme';

function readInitialTheme(): CockpitTheme {
  if (typeof document !== 'undefined') {
    const current = document.documentElement.dataset['theme'];
    if (current === 'high-contrast') {
      return 'high-contrast';
    }
  }
  try {
    const saved = window.localStorage.getItem(STORAGE_KEY);
    if (saved === 'high-contrast') {
      return 'high-contrast';
    }
  } catch {
    // Ignore storage restriction errors.
  }
  return 'dark';
}

export interface ThemeToggleProps {
  onAnnounce?: (message: string) => void;
}

export function ThemeToggle({ onAnnounce }: ThemeToggleProps): ReactElement {
  const [theme, setTheme] = useState<CockpitTheme>(readInitialTheme);

  useEffect(() => {
    document.documentElement.dataset['theme'] = theme;
    try {
      window.localStorage.setItem(STORAGE_KEY, theme);
    } catch {
      // Ignore storage errors in locked-down contexts.
    }
  }, [theme]);

  const toggle = (): void => {
    const next: CockpitTheme = theme === 'dark' ? 'high-contrast' : 'dark';
    setTheme(next);
    onAnnounce?.(
      next === 'high-contrast'
        ? 'Thème Contraste élevé activé.'
        : 'Thème Black Dark Orange Brûlé activé.',
    );
  };

  const isHighContrast = theme === 'high-contrast';

  return (
    <button
      type="button"
      className="btn btn-ghost btn-sm"
      onClick={toggle}
      aria-pressed={isHighContrast}
      title="Basculer entre Black Dark Orange Brûlé et Contraste élevé"
    >
      <ContrastIcon />
      <span>{isHighContrast ? 'Contraste élevé' : 'Orange Brûlé'}</span>
    </button>
  );
}
