import type { JobDTO } from '../types/api';

function sanitizeCSVCell(value: string): string {
  if (value === '') {
    return value;
  }
  const first = value[0];
  if (first === '=' || first === '+' || first === '-' || first === '@' || first === '\t' || first === '\r') {
    return `'${value}`;
  }
  const trimmed = value.replace(/^[ \t\r\n]+/, '');
  if (trimmed !== '') {
    const lead = trimmed[0];
    if (lead === '=' || lead === '+' || lead === '-' || lead === '@') {
      return `'${value}`;
    }
  }
  return value;
}

function csvCell(value: string): string {
  const safe = sanitizeCSVCell(value);
  if (/[",\r\n]/.test(safe)) {
    return `"${safe.replaceAll('"', '""')}"`;
  }
  return safe;
}

export function jobsToCsv(jobs: readonly JobDTO[]): string {
  const header = [
    'job_id',
    'status',
    'sequence',
    'n',
    'list',
    'range',
    'targets',
    'sci',
    'fibc_sha256',
    'lucas_sci',
    'lucc_sha256',
    'lucas_identity_ok',
    'proof_status',
    'elapsed_ms',
    'created_at',
    'finished_at',
    'error',
  ];
  const rows = [header.join(',')];
  for (const job of jobs) {
    const targets = job.targets.map((t) => t.target_id).join(';');
    const scis = job.targets.map((t) => t.sci ?? '').filter(Boolean).join(';');
    const fibHashes = job.targets.map((t) => t.fibc_sha256 ?? '').filter(Boolean).join(';');
    const lucasScis = job.targets.map((t) => t.lucas_sci ?? '').filter(Boolean).join(';');
    const lucasHashes = job.targets.map((t) => t.lucc_sha256 ?? '').filter(Boolean).join(';');
    const lucasIds = job.targets
      .filter((t) => t.lucas_identity_ok !== undefined)
      .map((t) => String(t.lucas_identity_ok))
      .join(';');
    const proofs = job.targets.map((t) => t.proof_status ?? '').filter(Boolean).join(';');
    rows.push(
      [
        csvCell(job.job_id),
        csvCell(job.status),
        csvCell(job.sequence ?? 'fib'),
        csvCell(job.n),
        csvCell(job.list ?? ''),
        csvCell(job.range ?? ''),
        csvCell(targets),
        csvCell(scis),
        csvCell(fibHashes),
        csvCell(lucasScis),
        csvCell(lucasHashes),
        csvCell(lucasIds),
        csvCell(proofs),
        csvCell(job.elapsed_ms),
        csvCell(job.created_at),
        csvCell(job.finished_at ?? ''),
        csvCell(job.error ?? ''),
      ].join(','),
    );
  }
  return `${rows.join('\n')}\n`;
}

export function triggerTextDownload(filename: string, content: string, mimeType: string): void {
  const blob = new Blob([content], { type: mimeType });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.rel = 'noopener';
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  URL.revokeObjectURL(url);
}

export async function copyToClipboard(text: string): Promise<boolean> {
  if (typeof navigator !== 'undefined' && navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      return false;
    }
  }
  return false;
}
