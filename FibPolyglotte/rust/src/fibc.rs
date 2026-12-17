//! Format binaire canonique `"FIBC"` v1 et représentation binaire normalisée `BinaryTerm`.
//!
//! Trame `"FIBC"` v1 little-endian :
//! - `[0..4]`   : `"FIBC"`
//! - `[4..8]`   : version `u32` LE (`1`)
//! - `[8..16]`  : indice `n` (`u64` LE)
//! - `[16..24]` : `bitlen` (`u64` LE ; `0` pour `F(0) = 0`)
//! - `[24..]`   : `L = if bitlen == 0 { 0 } else { (bitlen - 1) / 64 + 1 }` limbes `u64` LE normalisés.
use num_bigint::BigUint;
use std::io::{self, ErrorKind, Read, Write};

pub const FIBC_MAGIC: [u8; 4] = *b"FIBC";
pub const FIBC_VERSION: u32 = 1;
pub const FIBC_HEADER_LEN: usize = 24;
/// Borne maximale canonique de `bitlen` (`2^61` bits) : empêche tout débordement `u64` sur `24 + 8*L` (ARC-03).
pub const FIBC_MAX_BITLEN: u64 = 1u64 << 61;

/// Entier non signé exact en limbes `u64` (poids faible d'abord), normalisé : aucun limbe de tête nul, vide pour `0`.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct BinaryTerm {
    limbs: Vec<u64>,
}

impl BinaryTerm {
    /// Terme nul `0` (aucune allocation).
    pub const fn zero() -> Self {
        Self { limbs: Vec::new() }
    }

    /// Construit un `BinaryTerm` à partir d'un `u64`.
    pub fn from_u64(v: u64) -> Self {
        if v == 0 { Self::zero() } else { Self { limbs: vec![v] } }
    }

    /// Construit un `BinaryTerm` normalisé à partir de limbes `u64` (poids faible d'abord).
    pub fn from_limbs(mut limbs: Vec<u64>) -> Self {
        while limbs.last() == Some(&0) {
            limbs.pop();
        }
        Self { limbs }
    }

    /// Construit un `BinaryTerm` directement depuis des limbes `u32` (poids faible d'abord) en `O(N)`,
    /// sans détour par `BigUint`.
    pub fn from_u32_limbs(mut limbs: Vec<u32>) -> Self {
        while limbs.last() == Some(&0) {
            limbs.pop();
        }
        if limbs.is_empty() {
            return Self::zero();
        }
        let mut out = Vec::with_capacity(limbs.len().div_ceil(2));
        let (pairs, rem) = limbs.as_chunks::<2>();
        for &[lo, hi] in pairs {
            out.push((lo as u64) | ((hi as u64) << 32));
        }
        if let &[last] = rem {
            out.push(last as u64);
        }
        Self { limbs: out }
    }

    /// Convertit un `BigUint` en `BinaryTerm` normalisé.
    pub fn from_biguint(x: &BigUint) -> Self {
        Self::from_limbs(x.to_u64_digits())
    }

    /// Convertit en `BigUint` (utile pour les tests de bibliothèque et vérifications algébriques).
    pub fn to_biguint(&self) -> BigUint {
        if self.limbs.is_empty() {
            return BigUint::ZERO;
        }
        let mut digits = Vec::with_capacity(self.limbs.len() * 2);
        for &w in &self.limbs {
            digits.push(w as u32);
            digits.push((w >> 32) as u32);
        }
        BigUint::new(digits)
    }

    /// Consomme `self` et rend le vecteur de limbes `u64` normalisés.
    pub fn into_limbs(self) -> Vec<u64> {
        self.limbs
    }

    /// Tranche des limbes `u64` normalisés (vide pour `0`).
    #[inline]
    pub fn limbs(&self) -> &[u64] {
        &self.limbs
    }

    /// Vrai ssi la valeur vaut `0`.
    #[inline]
    pub fn is_zero(&self) -> bool {
        self.limbs.is_empty()
    }

    /// Nombre exact de bits significatifs (`0` pour `0`).
    #[inline]
    pub fn bit_len(&self) -> u64 {
        bit_len_limbs(&self.limbs)
    }

    /// Écrit une trame `"FIBC"` v1 complète dans `w` avec zéro allocation sur le tas.
    pub fn write_fibc<W: Write>(&self, n: u64, w: &mut W) -> io::Result<()> {
        write_fibc_limbs(n, &self.limbs, w)
    }
}

/// Retire les limbes de tête nuls sur une tranche en lecture seule.
#[inline]
pub(crate) fn trim_limbs(limbs: &[u64]) -> &[u64] {
    let mut len = limbs.len();
    while len > 0 && limbs[len - 1] == 0 {
        len -= 1;
    }
    &limbs[..len]
}

/// Longueur en bits d'une tranche de limbes `u64` little-endian (`0` si tous les limbes sont nuls).
#[inline]
pub fn bit_len_limbs(limbs: &[u64]) -> u64 {
    let trimmed = trim_limbs(limbs);
    match trimmed.last() {
        None => 0,
        Some(&top) => ((trimmed.len() as u64 - 1) * 64) + u64::from(u64::BITS - top.leading_zeros()),
    }
}

/// Écrit directement une trame `"FIBC"` v1 depuis des limbes `u64` (tampons roulants) sans aucune allocation.
pub fn write_fibc_limbs<W: Write>(n: u64, limbs: &[u64], w: &mut W) -> io::Result<()> {
    let trimmed = trim_limbs(limbs);
    let bitlen = match trimmed.last() {
        None => 0u64,
        Some(&top) => ((trimmed.len() as u64 - 1) * 64) + u64::from(u64::BITS - top.leading_zeros()),
    };
    if (n == 0) != (bitlen == 0) {
        return Err(io::Error::new(ErrorKind::InvalidInput, "invariant FIBC bitlen==0 ssi n==0 violé"));
    }
    if bitlen > FIBC_MAX_BITLEN {
        return Err(io::Error::new(ErrorKind::InvalidInput, "bitlen FIBC hors limite (> 2^61)"));
    }

    let mut header = [0u8; FIBC_HEADER_LEN];
    header[0..4].copy_from_slice(&FIBC_MAGIC);
    header[4..8].copy_from_slice(&FIBC_VERSION.to_le_bytes());
    header[8..16].copy_from_slice(&n.to_le_bytes());
    header[16..24].copy_from_slice(&bitlen.to_le_bytes());
    w.write_all(&header)?;

    if trimmed.is_empty() {
        return Ok(());
    }

    // Tampon de pile de 512 × 8 = 4 096 octets : portable, 100 % sûr et zéro allocation sur le tas.
    const CHUNK_LIMBS: usize = 512;
    let mut buf = [0u8; CHUNK_LIMBS * 8];
    for chunk in trimmed.chunks(CHUNK_LIMBS) {
        for (slot, &limb) in buf.as_chunks_mut::<8>().0.iter_mut().zip(chunk) {
            *slot = limb.to_le_bytes();
        }
        w.write_all(&buf[..chunk.len() * 8])?;
    }
    Ok(())
}

/// Lit une trame `"FIBC"` v1 depuis `r`. Rend `Ok(None)` sur EOF propre au début d'une trame.
pub fn read_fibc_frame<R: Read>(r: &mut R) -> io::Result<Option<(u64, BinaryTerm)>> {
    let mut header = [0u8; FIBC_HEADER_LEN];
    let mut read = 0usize;
    while read < FIBC_HEADER_LEN {
        match r.read(&mut header[read..]) {
            Ok(0) if read == 0 => return Ok(None),
            Ok(0) => return Err(io::Error::new(ErrorKind::UnexpectedEof, "en-tête FIBC tronqué")),
            Ok(k) => read += k,
            Err(e) if e.kind() == ErrorKind::Interrupted => continue,
            Err(e) => return Err(e),
        }
    }

    if header[0..4] != FIBC_MAGIC {
        return Err(io::Error::new(ErrorKind::InvalidData, "magique FIBC invalide"));
    }
    let version = u32::from_le_bytes([header[4], header[5], header[6], header[7]]);
    if version != FIBC_VERSION {
        return Err(io::Error::new(ErrorKind::InvalidData, "version FIBC non prise en charge"));
    }
    let n = u64::from_le_bytes([
        header[8], header[9], header[10], header[11], header[12], header[13], header[14], header[15],
    ]);
    let bitlen = u64::from_le_bytes([
        header[16], header[17], header[18], header[19], header[20], header[21], header[22], header[23],
    ]);
    if (n == 0) != (bitlen == 0) {
        return Err(io::Error::new(ErrorKind::InvalidData, "invariant FIBC bitlen==0 ssi n==0 violé"));
    }
    if bitlen > FIBC_MAX_BITLEN {
        return Err(io::Error::new(ErrorKind::InvalidData, "bitlen FIBC hors limite (> 2^61)"));
    }

    if bitlen == 0 {
        return Ok(Some((0, BinaryTerm::zero())));
    }
    let limb_count = usize::try_from((bitlen - 1) / 64 + 1)
        .map_err(|_| io::Error::new(ErrorKind::InvalidData, "bitlen FIBC hors capacité"))?;

    // Lecture incrémentale par blocs bornés de 64 Kio : aucune pré-allocation aveugle sur un en-tête non fiable.
    const READ_CHUNK_LIMBS: usize = 8192;
    let mut buf = [0u8; READ_CHUNK_LIMBS * 8];
    let mut limbs = Vec::with_capacity(limb_count.min(READ_CHUNK_LIMBS));
    while limbs.len() < limb_count {
        let take = (limb_count - limbs.len()).min(READ_CHUNK_LIMBS);
        let slice = &mut buf[..take * 8];
        r.read_exact(slice)?;
        for &chunk in slice.as_chunks::<8>().0 {
            limbs.push(u64::from_le_bytes(chunk));
        }
    }

    let Some(&top) = limbs.last() else {
        return Err(io::Error::new(ErrorKind::InvalidData, "trame FIBC sans limbe"));
    };
    if top == 0 {
        return Err(io::Error::new(ErrorKind::InvalidData, "trame FIBC non normalisée (limbe de tête nul)"));
    }
    let actual_bitlen = ((limb_count as u64 - 1) * 64) + u64::from(u64::BITS - top.leading_zeros());
    if actual_bitlen != bitlen {
        return Err(io::Error::new(ErrorKind::InvalidData, "bitlen FIBC incohérent avec le payload"));
    }
    Ok(Some((n, BinaryTerm { limbs })))
}

/// Décode un flux concaténé de trames `"FIBC"` v1 (par exemple `contracts/oracle.fibc`).
pub fn decode_fibc_stream<R: Read>(r: &mut R) -> io::Result<Vec<(u64, BinaryTerm)>> {
    let mut frames = Vec::new();
    while let Some(frame) = read_fibc_frame(r)? {
        frames.push(frame);
    }
    Ok(frames)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn make_header(n: u64, bitlen: u64) -> Vec<u8> {
        let mut h = Vec::with_capacity(FIBC_HEADER_LEN);
        h.extend_from_slice(&FIBC_MAGIC);
        h.extend_from_slice(&FIBC_VERSION.to_le_bytes());
        h.extend_from_slice(&n.to_le_bytes());
        h.extend_from_slice(&bitlen.to_le_bytes());
        h
    }

    #[test]
    fn fibc_rejette_trames_invalides_sans_allocation_demesuree() {
        let mut good = Vec::new();
        write_fibc_limbs(10, &[55], &mut good).expect("trame valide");

        let mut bad_magic = good.clone();
        bad_magic[0..4].copy_from_slice(b"NOPE");

        let mut bad_ver = good.clone();
        bad_ver[4..8].copy_from_slice(&2u32.to_le_bytes());

        let mut high_bitlen = good.clone();
        high_bitlen[16..24].copy_from_slice(&64u64.to_le_bytes());

        let mut excess_bits = good.clone();
        excess_bits[16..24].copy_from_slice(&5u64.to_le_bytes());

        let mut zero_top = make_header(10, 65);
        zero_top.extend_from_slice(&55u64.to_le_bytes());
        zero_top.extend_from_slice(&0u64.to_le_bytes());

        let mut n0_bit1 = make_header(0, 1);
        n0_bit1.extend_from_slice(&1u64.to_le_bytes());

        let bad_cases: [(&str, Vec<u8>); 12] = [
            ("en-tête tronqué", good[..12].to_vec()),
            ("payload absent", good[..24].to_vec()),
            ("payload tronqué", good[..28].to_vec()),
            ("magic invalide", bad_magic),
            ("version invalide", bad_ver),
            ("bitlen surestimé", high_bitlen),
            ("bits excédentaires au-dessus de bitlen", excess_bits),
            ("limbe de tête nul", zero_top),
            ("n non nul avec bitlen nul", make_header(5, 0)),
            ("n nul avec bitlen non nul", n0_bit1),
            ("bitlen > 2^61", make_header(1, FIBC_MAX_BITLEN + 1)),
            ("bitlen = 2^61 tronqué sans OOM", make_header(1, FIBC_MAX_BITLEN)),
        ];
        for (label, raw) in bad_cases {
            assert!(read_fibc_frame(&mut raw.as_slice()).is_err(), "read_fibc_frame({label}) devait échouer");
            assert!(decode_fibc_stream(&mut raw.as_slice()).is_err(), "decode_fibc_stream({label}) devait échouer");
        }
        assert!(read_fibc_frame(&mut make_header(1, u64::MAX).as_slice()).is_err());

        // Encodeur rejette les trames non canoniques (bijection n==0 <=> bitlen==0).
        let mut sink = Vec::new();
        assert_eq!(write_fibc_limbs(5, &[], &mut sink).unwrap_err().kind(), ErrorKind::InvalidInput);
        assert_eq!(write_fibc_limbs(0, &[1], &mut sink).unwrap_err().kind(), ErrorKind::InvalidInput);
        assert!(sink.is_empty());
    }
}
