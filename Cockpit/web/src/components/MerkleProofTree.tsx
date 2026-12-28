import type { ReactElement } from 'react';
import { formatBytes, formatUint64Grouped } from '../lib/bigint';
import type { MerkleProofDTO } from '../types/api';
import { StatusBadge } from './StatusBadge';

export interface MerkleProofTreeProps {
  proof: MerkleProofDTO;
}

const NODE_W = 220;
const NODE_H = 44;
const ROW_STEP = 76;
const SVG_WIDTH = 600;
const CENTER_X = 300;
const LEFT_X = 150;
const RIGHT_X = 450;
const TOP_PAD = 24;

function shortHash(hex: string): string {
  if (!hex) {
    return '—';
  }
  if (hex.length <= 16) {
    return hex;
  }
  return `${hex.slice(0, 8)}…${hex.slice(-6)}`;
}

/**
 * Pure SVG RFC 6962 Merkle inclusion path inspector (EF-P2-05, SEC-P2-03):
 * - ZERO inline style JSX props (strict style-src 'self' CSP compliance)
 * - Uses semantic @layer components CSS tokens compatible with dark & high-contrast themes
 * - Handles single-chunk trees (0 siblings) and multi-level left/right sibling paths
 */
export function MerkleProofTree({ proof }: MerkleProofTreeProps): ReactElement {
  const siblings = proof.siblings ?? [];
  const levels = siblings.length;
  // Rows from top (y=0 -> root) down to bottom (y=levels -> leaf).
  const totalRows = levels + 1;
  const svgHeight = TOP_PAD * 2 + totalRows * ROW_STEP;

  const rowCenterY = (rowIndex: number): number => TOP_PAD + rowIndex * ROW_STEP + NODE_H / 2;

  const rootY = rowCenterY(0);
  const leafY = rowCenterY(levels);
  const titleText = `Preuve d'inclusion Merkle RFC 6962 pour le bloc #${proof.chunk_index} sur ${proof.total_chunks} (${proof.verified ? 'vérifiée' : 'invalide'})`;

  return (
    <div className="merkle-tree-card" data-testid="merkle-proof-tree">
      <div className="flex-between flex-wrap gap-2">
        <div className="flex-col gap-1">
          <strong className="text-sm">Arbre d&apos;inclusion Merkle RFC 6962</strong>
          <span className="text-xs text-muted mono tabular-nums">
            Bloc #{formatUint64Grouped(proof.chunk_index)} / {formatUint64Grouped(proof.total_chunks)} · Taille bloc{' '}
            {formatBytes(proof.chunk_bytes)} · Profondeur {levels}
          </span>
        </div>
        <StatusBadge
          status={proof.verified ? 'ok' : 'failed'}
          label={proof.verified ? 'Preuve Merkle valide' : 'Preuve Merkle invalide'}
        />
      </div>

      <div className="merkle-svg-wrap">
        <svg
          className="merkle-svg"
          viewBox={`0 0 ${SVG_WIDTH} ${svgHeight}`}
          role="img"
          aria-label={titleText}
        >
          <title>{titleText}</title>

          {/* Edges connecting each level to its parent */}
          {siblings.map((sib, idx) => {
            // idx = 0 is bottom-most sibling paired with leaf; parent is one row higher.
            const childRow = levels - idx;
            const parentRow = childRow - 1;
            const childY = rowCenterY(childRow);
            const parentY = rowCenterY(parentRow);
            const pathOnRight = sib.side === 'left';
            const pathX = pathOnRight ? RIGHT_X : LEFT_X;
            const sibX = pathOnRight ? LEFT_X : RIGHT_X;
            const parentX = parentRow === 0 ? CENTER_X : siblings[idx + 1]?.side === 'left' ? RIGHT_X : LEFT_X;
            return (
              <g key={`edge-${idx}`}>
                <line
                  className="merkle-edge merkle-edge-path"
                  x1={pathX}
                  y1={childY - NODE_H / 2}
                  x2={parentX}
                  y2={parentY + NODE_H / 2}
                />
                <line
                  className="merkle-edge merkle-edge-sibling"
                  x1={sibX}
                  y1={childY - NODE_H / 2}
                  x2={parentX}
                  y2={parentY + NODE_H / 2}
                />
              </g>
            );
          })}

          {/* Root node (row 0) */}
          <g>
            <rect
              className={proof.verified ? 'merkle-node merkle-node-root-ok' : 'merkle-node merkle-node-root-fail'}
              x={CENTER_X - NODE_W / 2}
              y={rootY - NODE_H / 2}
              width={NODE_W}
              height={NODE_H}
              rx={8}
            />
            <text className="merkle-node-label" x={CENTER_X} y={rootY - 5} textAnchor="middle">
              {levels === 0 ? `Racine = Feuille #${proof.chunk_index}` : 'Racine Merkle (root_sha256)'}
            </text>
            <text className="merkle-node-hash" x={CENTER_X} y={rootY + 13} textAnchor="middle">
              {shortHash(proof.root_sha256)}
            </text>
          </g>

          {/* Intermediate path nodes and siblings */}
          {siblings.map((sib, idx) => {
            const row = levels - idx;
            const cy = rowCenterY(row);
            const pathOnRight = sib.side === 'left';
            const pathX = pathOnRight ? RIGHT_X : LEFT_X;
            const sibX = pathOnRight ? LEFT_X : RIGHT_X;
            const isLeafRow = idx === 0;
            const pathLabel = isLeafRow
              ? `Feuille cible #${proof.chunk_index}`
              : `Nœud intermédiaire N${idx}`;
            const pathHash = isLeafRow ? shortHash(proof.leaf_sha256) : `SHA-256(0x01 || …)`;
            const sibSideLabel = sib.side === 'left' ? 'Frère gauche (L)' : 'Frère droit (R)';
            return (
              <g key={`row-${idx}`}>
                <rect
                  className={isLeafRow ? 'merkle-node merkle-node-leaf' : 'merkle-node merkle-node-path'}
                  x={pathX - NODE_W / 2}
                  y={cy - NODE_H / 2}
                  width={NODE_W}
                  height={NODE_H}
                  rx={8}
                />
                <text className="merkle-node-label" x={pathX} y={cy - 5} textAnchor="middle">
                  {pathLabel}
                </text>
                <text className="merkle-node-hash" x={pathX} y={cy + 13} textAnchor="middle">
                  {pathHash}
                </text>

                <rect
                  className="merkle-node merkle-node-sibling"
                  x={sibX - NODE_W / 2}
                  y={cy - NODE_H / 2}
                  width={NODE_W}
                  height={NODE_H}
                  rx={8}
                />
                <text className="merkle-node-label" x={sibX} y={cy - 5} textAnchor="middle">
                  {sibSideLabel} · niv. {idx}
                </text>
                <text className="merkle-node-hash" x={sibX} y={cy + 13} textAnchor="middle">
                  {shortHash(sib.hash)}
                </text>
              </g>
            );
          })}

          {/* Single-chunk caption anchor */}
          {levels === 0 && (
            <text className="merkle-node-hash" x={CENTER_X} y={leafY + NODE_H / 2 + 16} textAnchor="middle">
              Arbre mono-bloc (0 frère requis)
            </text>
          )}
        </svg>
      </div>

      <details className="merkle-details">
        <summary className="text-xs text-secondary">
          Détail complet des empreintes SHA-256 ({siblings.length} frère{siblings.length > 1 ? 's' : ''})
        </summary>
        <div className="flex-col gap-2">
          <div className="hash-box">
            <strong>leaf_sha256:</strong> {proof.leaf_sha256}
          </div>
          {siblings.map((sib, idx) => (
            <div key={`detail-${idx}`} className="hash-box">
              <strong>sibling[{idx}] ({sib.side}):</strong> {sib.hash}
            </div>
          ))}
          <div className="hash-box">
            <strong>root_sha256:</strong> {proof.root_sha256}
          </div>
        </div>
      </details>
    </div>
  );
}
