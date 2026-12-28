import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { MerkleProofTree } from './MerkleProofTree';

describe('MerkleProofTree (pure SVG RFC 6962)', () => {
  it('renders a single-chunk verified tree with 0 siblings and zero inline style props', () => {
    const { container } = render(
      <MerkleProofTree
        proof={{
          chunk_index: '0',
          total_chunks: '1',
          chunk_bytes: '1048576',
          leaf_sha256: 'a'.repeat(64),
          root_sha256: 'a'.repeat(64),
          siblings: [],
          verified: true,
        }}
      />,
    );

    const svg = screen.getByRole('img', { name: /Preuve d'inclusion Merkle RFC 6962/i });
    expect(svg).toBeInTheDocument();
    expect(svg.querySelector('title')?.textContent).toContain('bloc #0 sur 1');
    expect(screen.getByText(/Preuve Merkle valide/i)).toBeInTheDocument();
    expect(screen.getByText(/Arbre mono-bloc/i)).toBeInTheDocument();

    // Strict CSP compliance: zero style attributes anywhere in the component tree.
    expect(container.querySelectorAll('[style]')).toHaveLength(0);
  });

  it('renders a multi-chunk tree with left and right siblings and displays failure state cleanly', () => {
    const { container } = render(
      <MerkleProofTree
        proof={{
          chunk_index: '1',
          total_chunks: '5',
          chunk_bytes: '16777216',
          leaf_sha256: '1'.repeat(64),
          root_sha256: '9'.repeat(64),
          siblings: [
            { hash: '2'.repeat(64), side: 'left' },
            { hash: '3'.repeat(64), side: 'right' },
            { hash: '4'.repeat(64), side: 'right' },
          ],
          verified: false,
        }}
      />,
    );

    expect(screen.getByText(/Preuve Merkle invalide/i)).toBeInTheDocument();
    expect(screen.getByText(/Frère gauche \(L\)/i)).toBeInTheDocument();
    expect(screen.getAllByText(/Frère droit \(R\)/i)).toHaveLength(2);
    expect(screen.getByText(/Feuille cible #1/i)).toBeInTheDocument();
    expect(container.querySelector('.merkle-node-root-fail')).not.toBeNull();
    expect(container.querySelectorAll('[style]')).toHaveLength(0);
  });
});
