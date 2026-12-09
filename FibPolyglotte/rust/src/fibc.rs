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
    let version = u32::from_le_bytes(header[4..8].try_into().expect("4 octets"));
    if version != FIBC_VERSION {
        return Err(io::Error::new(ErrorKind::InvalidData, "version FIBC non prise en charge"));
    }
    let n = u64::from_le_bytes(header[8..16].try_into().expect("8 octets"));
    let bitlen = u64::from_le_bytes(header[16..24].try_into().expect("8 octets"));

    if bitlen == 0 {
        return Ok(Some((n, BinaryTerm::zero())));
    }
    let limb_count = usize::try_from((bitlen - 1) / 64 + 1)
        .map_err(|_| io::Error::new(ErrorKind::InvalidData, "bitlen FIBC hors capacité"))?;
    let byte_len = limb_count
        .checked_mul(8)
        .ok_or_else(|| io::Error::new(ErrorKind::InvalidData, "taille payload FIBC hors capacité"))?;
    let mut raw = vec![0u8; byte_len];
    r.read_exact(&mut raw)?;

    let mut limbs = Vec::with_capacity(limb_count);
    for &chunk in raw.as_chunks::<8>().0 {
        limbs.push(u64::from_le_bytes(chunk));
    }
    let top = *limbs.last().expect("au moins un limbe");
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
