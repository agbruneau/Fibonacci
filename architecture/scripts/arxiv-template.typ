// arxiv-template.typ
// Gabarit académique Typst 0.15.1 fidèle à arxiv.sty / LaTeX article (preprint)
// Monorepo agbruneau/Fibonacci — Document d'architecture de solution (SAD)

#let arxiv-ink = rgb("#111111")
#let arxiv-muted = rgb("#334155")
#let arxiv-rule = rgb("#64748B")
#let arxiv-stamp-gray = rgb("#737373")
#let arxiv-link-navy = rgb("#1E3A8A")
#let arxiv-code-bg = rgb("#FAFAFA")
#let arxiv-code-ink = rgb("#1E293B")

// Helper blockquote académique (utilisé par Pandoc #quote(block: true) et appels directs)
#let blockquote(body) = block(
  width: 100%,
  breakable: true,
  above: 0.8em,
  below: 0.9em,
  inset: (left: 10pt, right: 4pt, y: 4pt),
  stroke: (left: 0.85pt + arxiv-muted),
  text(size: 9.3pt, fill: arxiv-ink, body),
)

// Séparateur horizontal discret entre sections majeures (Pandoc 3.14 émet #divider())
#let divider() = v(0.35em)

// Insertion de points de césure invisibles dans les spans de code inline en cellule de tableau
#let breakable-inline-code(raw-elem) = {
  let broken = raw-elem.text
    .replace("/", "/" + sym.zws)
    .replace("\\", "\\" + sym.zws)
    .replace("_", "_" + sym.zws)
    .replace(".", "." + sym.zws)
    .replace("-", "-" + sym.zws)
    .replace(",", "," + sym.zws)
    .replace(":", ":" + sym.zws)
    .replace("|", "|" + sym.zws)
    .replace(regex("\++"), m => m.text + sym.zws)
    .replace(regex("([a-z])([A-Z])"), m => m.captures.at(0) + sym.zws + m.captures.at(1))
  text(
    font: ("DejaVu Sans Mono", "Consolas"),
    size: 0.90em,
    fill: arxiv-code-ink,
    hyphenate: false,
    broken,
  )
}

#let arxiv-article(
  title: [Document d'architecture de solution (SAD) exhaustif],
  subtitle: [Monorepo `agbruneau/Fibonacci` — Quatre laboratoires autonomes, convergence binaire `"FIBC"` v1 et certification locale $F(10^11)$],
  running-title: [A.-G. Bruneau — Document d'Architecture de Solution (SAD)],
  author: [André-Guy Bruneau],
  affiliation: [Monorepo de référence agbruneau/Fibonacci — Architecture logicielle & calcul multiprécision],
  repo-url: "https://github.com/agbruneau/Fibonacci",
  license-label: [Licence Apache-2.0],
  date-fr: [15 décembre 2026],
  running-right: [Preprint · 15 décembre 2026],
  arxiv-stamp: [arXiv:2612.00025v1  \[cs.DC\]  15 Dec 2026  —  Solution Architecture Monograph (Preprint)],
  abstract: none,
  keywords: none,
  categories: [cs.DC · cs.MS · cs.SE · cs.PF],
  show-toc: true,
  toc-depth: 3,
  doc,
) = {
  set document(
    title: title,
    author: "André-Guy Bruneau",
  )

  // ======================== MISE EN PAGE A4 & ESTAMPILLE ARXIV ========================
  set page(
    paper: "a4",
    margin: (top: 24mm, bottom: 24mm, left: 23mm, right: 23mm),
    header-ascent: 35%,
    footer-descent: 35%,
    background: context {
      if counter(page).get().first() == 1 {
        place(
          left + horizon,
          dx: 8mm,
          rotate(
            -90deg,
            reflow: true,
            text(
              font: "New Computer Modern",
              size: 9pt,
              fill: arxiv-stamp-gray,
              tracking: 0.03em,
              arxiv-stamp,
            ),
          ),
        )
      }
    },
    header: context {
      if counter(page).get().first() > 1 {
        set text(font: "New Computer Modern", size: 8.5pt, fill: arxiv-muted)
        stack(
          spacing: 3.5pt,
          grid(
            columns: (1fr, auto),
            column-gutter: 8pt,
            align: (left + bottom, right + bottom),
            running-title,
            smallcaps(running-right),
          ),
          line(length: 100%, stroke: 0.4pt + arxiv-rule),
        )
      }
    },
    footer: context {
      align(
        center,
        text(font: "New Computer Modern", size: 9.5pt, fill: arxiv-ink)[
          #counter(page).display()
        ],
      )
    },
  )

  // ======================== POLICES, CORPS, MATH & CODE ========================
  set text(
    font: "New Computer Modern",
    size: 10pt,
    lang: "fr",
    region: "CA",
    hyphenate: true,
    fill: arxiv-ink,
  )

  set par(
    justify: true,
    leading: 0.62em,
    spacing: 1.05em,
    first-line-indent: 0pt,
  )

  show math.equation: set text(font: "New Computer Modern Math", size: 10pt)

  show raw: set text(font: ("DejaVu Sans Mono", "Consolas"))

  show raw.where(block: false): it => text(
    font: ("DejaVu Sans Mono", "Consolas"),
    size: 0.82em,
    fill: arxiv-code-ink,
    it,
  )

  show raw.where(block: true): it => block(
    width: 100%,
    breakable: true,
    fill: arxiv-code-bg,
    stroke: (
      top: 0.45pt + arxiv-rule,
      bottom: 0.45pt + arxiv-rule,
    ),
    inset: (x: 8pt, y: 7pt),
    above: 0.85em,
    below: 0.95em,
    {
      set par(justify: false, leading: 0.52em)
      set text(font: ("DejaVu Sans Mono", "Consolas"), size: 7.8pt, fill: arxiv-ink)
      it
    },
  )

  // ======================== LIENS, CITATIONS & LISTES ========================
  show link: set text(fill: arxiv-link-navy)

  show quote.where(block: true): it => blockquote(it.body)

  set list(indent: 1.0em, body-indent: 0.5em, spacing: 0.45em)
  set enum(indent: 1.0em, body-indent: 0.5em, spacing: 0.45em)

  // ======================== HIÉRARCHIE DES TITRES (SANS DOUBLE NUMÉRO) ========================
  set heading(numbering: none)

  show heading: it => {
    set text(font: "New Computer Modern", weight: "bold", fill: arxiv-ink, hyphenate: false)
    set par(justify: false)
    let (sz, ab, bl, stl, clr) = if it.level == 1 {
      (13.5pt, 1.75em, 0.72em, "normal", arxiv-ink)
    } else if it.level == 2 {
      (11.5pt, 1.40em, 0.58em, "normal", arxiv-ink)
    } else if it.level == 3 {
      (10.5pt, 1.18em, 0.48em, "normal", arxiv-ink)
    } else if it.level == 4 {
      (10.0pt, 0.98em, 0.40em, "normal", rgb("#1E293B"))
    } else {
      (9.5pt, 0.85em, 0.34em, "italic", rgb("#1E293B"))
    }
    block(
      sticky: true,
      above: ab,
      below: bl,
      text(size: sz, style: stl, fill: clr, it.body),
    )
  }

  // ======================== TABLEAUX ACADÉMIQUES BOOKTABS ========================
  show figure.where(kind: table): set block(
    breakable: true,
    width: 100%,
    above: 0.95em,
    below: 1.15em,
  )

  set table(
    stroke: none,
    fill: none,
    align: left + top,
    inset: (x: 4pt, y: 3.8pt),
  )

  set table.cell(breakable: false)

  show table.cell.where(y: 0): set text(weight: "bold", fill: arxiv-ink)

  show table.cell: it => {
    show raw.where(block: false): r => breakable-inline-code(r)
    it
  }

  show table: it => {
    let ncols = if type(it.columns) == int {
      it.columns
    } else if type(it.columns) == array {
      it.columns.len()
    } else {
      1
    }
    let sz = if ncols <= 3 {
      8.5pt
    } else if ncols <= 5 {
      7.8pt
    } else {
      7.2pt
    }
    set text(size: sz, hyphenate: true, fill: arxiv-ink)
    set par(justify: false, leading: 0.46em)
    show math.equation: set text(font: "New Computer Modern Math", size: sz)
    show regex("C\+\+[0-9]*"): box
    it
  }

  // ======================== FIGURES VECTORIELLES ACADÉMIQUES ========================
  show figure.where(kind: image): set block(
    breakable: false,
    above: 1.15em,
    below: 1.35em,
  )
  show figure.where(kind: image): set figure(supplement: [Figure])

  show figure.caption: it => {
    set text(size: 8.8pt, fill: rgb("#1F2937"))
    set par(justify: true, leading: 0.50em)
    block(
      width: 96%,
      above: 0.55em,
      align(left)[
        #strong[#it.supplement #context it.counter.display(it.numbering) — ]#it.body
      ],
    )
  }

  // ======================== PAGE 1 : BANDEAU ARXIV.STY ========================
  block(width: 100%, above: 0pt, below: 0.85em)[
    #line(length: 100%, stroke: 1.8pt + black)
    #v(0.75em)
    #align(center)[
      #set par(justify: false, leading: 0.48em)
      #text(size: 16.5pt, weight: "bold", hyphenate: false, fill: black, title)
      #if subtitle != none [
        #v(0.45em)
        #text(size: 11pt, weight: "regular", hyphenate: false, fill: rgb("#1F2937"), subtitle)
      ]
    ]
    #v(0.75em)
    #line(length: 100%, stroke: 1.0pt + black)
  ]

  // ======================== BLOC AUTEUR CENTRÉ ========================
  align(center)[
    #set par(justify: false, leading: 0.52em, spacing: 0.35em)
    #text(size: 11.5pt, weight: "bold", fill: arxiv-ink, author)

    #text(size: 9.4pt, fill: arxiv-muted, affiliation)

    #text(size: 8.8pt, fill: arxiv-muted)[
      #link(repo-url)[#text(font: ("DejaVu Sans Mono", "Consolas"), size: 8.3pt)[#repo-url]]
      #h(0.4em)·#h(0.4em)
      #license-label
    ]

    #v(0.25em)
    #text(size: 9.4pt, fill: arxiv-muted, date-fr)
  ]

  // ======================== RÉSUMÉ (ABSTRACT), MOTS-CLÉS & CATÉGORIES ========================
  if abstract != none [
    #v(1.05em)
    #pad(x: 16mm)[
      #align(center)[
        #text(size: 10.2pt, weight: "bold", fill: arxiv-ink)[Résumé]
      ]
      #v(0.42em)
      #block[
        #set text(size: 9.2pt, fill: arxiv-ink)
        #set par(justify: true, leading: 0.58em, spacing: 0.80em)
        #show math.equation: set text(font: "New Computer Modern Math", size: 9.2pt)
        #show raw.where(block: false): it => text(
          font: ("DejaVu Sans Mono", "Consolas"),
          size: 7.8pt,
          fill: arxiv-code-ink,
          it,
        )
        #abstract
      ]
      #if keywords != none or categories != none [
        #v(0.65em)
        #block[
          #set text(size: 8.6pt, fill: rgb("#1F2937"))
          #set par(justify: true, leading: 0.50em, spacing: 0.40em)
          #if keywords != none [
            #strong[Mots-clés :] #keywords
            #parbreak()
          ]
          #if categories != none [
            #strong[Catégories :] #text(font: ("DejaVu Sans Mono", "Consolas"), size: 8.0pt, fill: arxiv-code-ink)[#categories]
          ]
        ]
      ]
    ]
  ]

  // ======================== TABLE DES MATIÈRES PAGINÉE ========================
  if show-toc [
    #v(1.25em)
    #block[
      #show link: set text(fill: arxiv-ink)
      #show heading: it => block(
        sticky: true,
        above: 0.4em,
        below: 0.65em,
        text(size: 11.5pt, weight: "bold", fill: arxiv-ink, it.body),
      )
      #show outline.entry.where(level: 1): it => {
        v(0.32em, weak: true)
        text(size: 9.3pt, weight: "bold", it)
      }
      #show outline.entry.where(level: 2): it => {
        text(size: 8.9pt, weight: "regular", it)
      }
      #show outline.entry.where(level: 3): it => {
        text(size: 8.4pt, fill: arxiv-muted, it)
      }
      #set par(leading: 0.44em)
      #outline(
        title: [Table des matières],
        indent: 1.4em,
        depth: toc-depth,
      )
    ]
    #pagebreak()
  ]

  // ======================== CORPS DU DOCUMENT ========================
  doc
}
