export default {
  handSort: {
    grip: 'Glissez pour changer l’ordre',
    hint: 'Au clavier, {keys} déplace la colonne qui a le focus.',
    place: '{name} : place {n} sur {total}',
  },
  choiceFigure: {
    title: 'Un exemple',
    again: 'Revoir',
    left: 'Gauche',
    right: 'Droite',
    there: 'Déjà là',
    coming: 'À l’arrivée',
    rows: 'ligne | lignes',
    how: {
      inner: 'inner : les lignes qui se correspondent',
      left: 'left : toutes les lignes de gauche',
      right: 'right : toutes les lignes de droite',
      full: 'full : toutes les lignes des deux côtés',
      semi: 'semi : avec correspondance, sans la droite',
      anti: 'anti : gauche sans correspondance',
      cross: 'cross : chaque ligne avec toutes les autres',
    },
    join: {
      inner: 'Seules restent les lignes dont la clé est dans les deux tables.',
      left: 'Toutes les lignes de gauche restent. Sans la clé à droite, les colonnes de droite sont vides.',
      right: 'Toutes les lignes de droite restent. Sans la clé à gauche, les colonnes de gauche sont vides.',
      full: 'Toutes les lignes des deux tables restent. Sans correspondance, l’autre côté est vide.',
      semi: 'Restent les lignes de gauche dont la clé est aussi à droite. Aucune colonne de droite n’entre.',
      anti: 'Seules restent les lignes de gauche dont la clé n’est pas à droite.',
      cross: 'Chaque ligne de gauche va avec chaque ligne de droite : elles se multiplient, aucune clé ne compte.',
    },
    write: {
      append: 'Les lignes déjà là restent et celles qui arrivent s’ajoutent, même à clé égale (ici la 2).',
      replace: 'Toutes les lignes déjà là sont supprimées, puis celles qui arrivent entrent.',
      delete_insert: 'Les lignes dont la clé arrive sont supprimées (ici la 2), puis toutes celles qui arrivent entrent.',
    },
  },
}
