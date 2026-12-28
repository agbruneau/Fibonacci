import type { JobDTO } from '../types/api';

function csvCell(value: string): string {
  if (/[",\r\n]/.test(value)) {
    return `"${value.replaceAll('"', '""')}"`;
  }
  return value;
}

export function jobsToCsv(jobs: readonly JobDTO[]): string {
  const header = [
    'job_id',
    'created_at',
    'status',
    'sequence',
    'n',
    'elapsed_ms',
    'targets',
    'proof_statuses',
    'sci',
    'fibc_sha256',
  ];
  const rows = [header.join(',')];
  for (const job of jobs) {
    const targets = job.targets.map((t) => t.target_id).join(';');
    const proofs = job.targets.map((t) => t.proof_status ?? '').filter(Boolean).join(';');
    const sci = job.targets.map((t) => t.sci || t.lucas_sci || '').filter(Boolean).join(';');
    const hashes = job.targets.map((t) => t.fibc_sha256 || t.lucc_sha256 || '').filter(Boolean).join(';');
    rows.push(
      [
        csvCell(job.job_id),
        csvCell(job.created_at),
        csvCell(job.status),
        csvCell(job.sequence ?? 'fib'),
        csvCell(job.n),
        csvCell(job.elapsed_ms),
        csvCell(targets),
        csvCell(proofs),
        csvCell(sci),
        csvCell(hashes),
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
