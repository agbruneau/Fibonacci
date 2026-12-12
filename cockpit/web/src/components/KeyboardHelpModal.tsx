import { ModalDialog } from "./ModalDialog";

export interface KeyboardHelpModalProps {
  open: boolean;
  onClose: () => void;
}

const SHORTCUT_ITEMS: ReadonlyArray<{ keys: string; description: string }> = [
  { keys: "g d / g 1", description: "Aller au Tableau de bord" },
  { keys: "g s / g 2", description: "Aller au Studio de calcul" },
  { keys: "g e / g 3", description: "Aller aux vues Experts" },
  { keys: "g b / g 4", description: "Aller aux Benchmarks" },
  { keys: "g i / g 5", description: "Aller à Conformité & .fibc" },
  { keys: "g h / g 6", description: "Aller à l'Historique" },
  { keys: "g a / g 7", description: "Aller à Architecture & Atlas" },
  {
    keys: "Espace",
    description: "Mettre en pause / reprendre les logs (uniquement si un journal est affiché)",
  },
  {
    keys: "Ctrl + Entrée",
    description: "Soumettre le formulaire actif de la vue courante",
  },
  {
    keys: "p",
    description:
      "Activer / désactiver le mode Projecteur (typographie et graphiques agrandis)",
  },
  { keys: "?", description: "Ouvrir cette aide des raccourcis clavier" },
  { keys: "Échap", description: "Fermer le tiroir, la modale ou le plein écran actif" },
];

export function KeyboardHelpModal({ open, onClose }: KeyboardHelpModalProps) {
  return (
    <ModalDialog open={open} title="Raccourcis clavier" onClose={onClose}>
      <p className="text-sm text-secondary m-0">
        Les raccourcis de navigation sont ignorés dans les champs de saisie et
        pendant la composition IME.
      </p>
      <div className="table-wrap" tabIndex={0} role="region" aria-label="Liste des raccourcis clavier">
        <table className="data-table">
          <thead>
            <tr>
              <th scope="col">Raccourci</th>
              <th scope="col">Action</th>
            </tr>
          </thead>
          <tbody>
            {SHORTCUT_ITEMS.map((item) => (
              <tr key={item.keys}>
                <th scope="row">
                  <kbd className="kbd-chip">{item.keys}</kbd>
                </th>
                <td>{item.description}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </ModalDialog>
  );
}
