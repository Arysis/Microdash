package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Lien est un lien d'un projet : son site, son dépôt, son tableau Stripe…
type Lien struct {
	Nom string `json:"nom"`
	URL string `json:"url"`
}

// Projet est un projet de la section Projets. Ordre : 1 = le plus prioritaire.
// Les tâches du projet portent son code dans Tache.Projet.
type Projet struct {
	ID          int64  `json:"id"`
	Code        string `json:"code"`
	Nom         string `json:"nom"`
	Couleur     string `json:"couleur"`
	Description string `json:"description"`
	Notes       string `json:"notes"`
	Liens       []Lien `json:"liens"`
	Statut      string `json:"statut"` // en_cours, pause ou termine
	Ordre       int    `json:"ordre"`
}

const colonnesProjet = `id, code, nom, couleur, description, notes, liens, statut, ordre`

func scanProjet(row pgx.Row) (*Projet, error) {
	p := &Projet{}
	err := row.Scan(&p.ID, &p.Code, &p.Nom, &p.Couleur, &p.Description, &p.Notes, &p.Liens, &p.Statut, &p.Ordre)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if p.Liens == nil {
		p.Liens = []Lien{}
	}
	return p, err
}

// Projets renvoie les projets du compte, du plus prioritaire au moins prioritaire.
func (s *Store) Projets(ctx context.Context, userID int64) ([]Projet, error) {
	rows, err := s.db.Query(ctx, `SELECT `+colonnesProjet+` FROM projets WHERE user_id = $1 ORDER BY ordre, id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := []Projet{}
	for rows.Next() {
		p, err := scanProjet(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, *p)
	}
	return res, rows.Err()
}

func (s *Store) Projet(ctx context.Context, userID, id int64) (*Projet, error) {
	return scanProjet(s.db.QueryRow(ctx, `SELECT `+colonnesProjet+` FROM projets WHERE id = $1 AND user_id = $2`, id, userID))
}

// NomsProjets renvoie le nom de chaque projet du compte, par code.
func (s *Store) NomsProjets(ctx context.Context, userID int64) (map[string]string, error) {
	ps, err := s.Projets(ctx, userID)
	if err != nil {
		return nil, err
	}
	res := make(map[string]string, len(ps))
	for _, p := range ps {
		res[p.Code] = p.Nom
	}
	return res, nil
}

// CreateProjet ajoute un projet en dernier. Le code doit être libre pour ce compte.
func (s *Store) CreateProjet(ctx context.Context, userID int64, p Projet) (*Projet, error) {
	return scanProjet(s.db.QueryRow(ctx, `INSERT INTO projets (user_id, code, nom, couleur, description, notes, liens, statut, ordre)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, (SELECT COALESCE(MAX(ordre), 0) + 1 FROM projets WHERE user_id = $1))
		RETURNING `+colonnesProjet,
		userID, p.Code, p.Nom, p.Couleur, p.Description, p.Notes, p.Liens, p.Statut))
}

// UpdateProjet change le nom, la couleur, la description, les notes, les liens et le statut
// (le code et l'ordre ne changent pas ici).
func (s *Store) UpdateProjet(ctx context.Context, userID int64, p Projet) (*Projet, error) {
	return scanProjet(s.db.QueryRow(ctx, `UPDATE projets SET nom = $3, couleur = $4, description = $5, notes = $6, liens = $7, statut = $8
		WHERE id = $1 AND user_id = $2 RETURNING `+colonnesProjet,
		p.ID, userID, p.Nom, p.Couleur, p.Description, p.Notes, p.Liens, p.Statut))
}

// NotesProjet enregistre seulement le bloc-notes du projet.
func (s *Store) NotesProjet(ctx context.Context, userID, id int64, notes string) error {
	tag, err := s.db.Exec(ctx, `UPDATE projets SET notes = $3 WHERE id = $1 AND user_id = $2`, id, userID, notes)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// OrdonnerProjets range les projets dans l'ordre des ids donnés (le premier en haut).
// Les projets absents de la liste passent après, dans leur ordre d'avant.
func (s *Store) OrdonnerProjets(ctx context.Context, userID int64, ids []int64) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `WITH voulu AS (SELECT id, n FROM unnest($2::bigint[]) WITH ORDINALITY AS v(id, n)),
			rang AS (
				SELECT p.id, row_number() OVER (ORDER BY v.n NULLS LAST, p.ordre, p.id) AS r
				FROM projets p LEFT JOIN voulu v ON v.id = p.id WHERE p.user_id = $1
			)
			UPDATE projets p SET ordre = rang.r FROM rang WHERE p.id = rang.id`, userID, ids)
		return err
	})
}

// DeleteProjet supprime le projet et ses fonctionnalités. Ses tâches restent, sans projet.
func (s *Store) DeleteProjet(ctx context.Context, userID, id int64) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var code string
		err := tx.QueryRow(ctx, `DELETE FROM projets WHERE id = $1 AND user_id = $2 RETURNING code`, id, userID).Scan(&code)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE taches SET projet = '' WHERE user_id = $1 AND projet = $2`, userID, code); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE taches_recurrentes SET projet = '' WHERE user_id = $1 AND projet = $2`, userID, code)
		return err
	})
}

// TachesProjet renvoie toutes les tâches d'un projet, à faire puis faites (les plus récentes d'abord).
func (s *Store) TachesProjet(ctx context.Context, userID int64, code string) ([]Tache, error) {
	return s.listerTaches(ctx, `WHERE user_id = $1 AND projet = $2
		ORDER BY faite_le DESC NULLS FIRST, debut NULLS LAST, echeance NULLS LAST, created_at, id`, userID, code)
}

// CompteProjet résume les tâches d'un projet : à faire, et prochaine période datée.
type CompteProjet struct {
	Ouvertes          int    `json:"taches_ouvertes"`
	ProchaineTache    string `json:"prochaine_tache,omitempty"`
	ProchaineDebut    string `json:"prochaine_debut,omitempty"`
	Fonctionnalites   int    `json:"fonctionnalites_restantes"`
	FonctionnalitesOK int    `json:"fonctionnalites_faites"`
}

// ComptesProjets résume chaque projet du compte, par code.
func (s *Store) ComptesProjets(ctx context.Context, userID int64) (map[string]CompteProjet, error) {
	res := map[string]CompteProjet{}
	rows, err := s.db.Query(ctx, `SELECT projet, count(*),
			COALESCE((array_agg(titre ORDER BY debut, id) FILTER (WHERE debut IS NOT NULL))[1], ''),
			COALESCE(to_char(min(debut), 'YYYY-MM-DD'), '')
		FROM taches WHERE user_id = $1 AND projet <> '' AND faite_le IS NULL GROUP BY projet`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var code string
		var c CompteProjet
		if err := rows.Scan(&code, &c.Ouvertes, &c.ProchaineTache, &c.ProchaineDebut); err != nil {
			rows.Close()
			return nil, err
		}
		res[code] = c
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.db.Query(ctx, `SELECT p.code, count(*) FILTER (WHERE f.statut <> 'fait'), count(*) FILTER (WHERE f.statut = 'fait')
		FROM fonctionnalites f JOIN projets p ON p.id = f.projet_id WHERE f.user_id = $1 GROUP BY p.code`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		var restantes, faites int
		if err := rows.Scan(&code, &restantes, &faites); err != nil {
			return nil, err
		}
		c := res[code]
		c.Fonctionnalites, c.FonctionnalitesOK = restantes, faites
		res[code] = c
	}
	return res, rows.Err()
}

// --- Fonctionnalités ---

// Fonctionnalite est une chose à construire ou à faire pour un projet.
type Fonctionnalite struct {
	ID       int64  `json:"id"`
	ProjetID int64  `json:"projet_id"`
	Titre    string `json:"titre"`
	Notes    string `json:"notes"`
	Statut   string `json:"statut"` // idee, a_faire, en_cours ou fait
	Ordre    int    `json:"ordre"`
	TacheID  int64  `json:"tache_id,omitempty"`
}

const colonnesFonctionnalite = `id, projet_id, titre, notes, statut, ordre, COALESCE(tache_id, 0)`

func scanFonctionnalite(row pgx.Row) (*Fonctionnalite, error) {
	f := &Fonctionnalite{}
	err := row.Scan(&f.ID, &f.ProjetID, &f.Titre, &f.Notes, &f.Statut, &f.Ordre, &f.TacheID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return f, err
}

// Fonctionnalites renvoie les fonctionnalités d'un projet, dans l'ordre voulu.
func (s *Store) Fonctionnalites(ctx context.Context, userID, projetID int64) ([]Fonctionnalite, error) {
	rows, err := s.db.Query(ctx, `SELECT `+colonnesFonctionnalite+` FROM fonctionnalites
		WHERE user_id = $1 AND projet_id = $2 ORDER BY ordre, id`, userID, projetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := []Fonctionnalite{}
	for rows.Next() {
		f, err := scanFonctionnalite(rows)
		if err != nil {
			return nil, err
		}
		res = append(res, *f)
	}
	return res, rows.Err()
}

func (s *Store) Fonctionnalite(ctx context.Context, userID, id int64) (*Fonctionnalite, error) {
	return scanFonctionnalite(s.db.QueryRow(ctx, `SELECT `+colonnesFonctionnalite+` FROM fonctionnalites WHERE id = $1 AND user_id = $2`, id, userID))
}

// CreateFonctionnalite ajoute une fonctionnalité en dernier dans son projet.
func (s *Store) CreateFonctionnalite(ctx context.Context, userID int64, f Fonctionnalite) (*Fonctionnalite, error) {
	return scanFonctionnalite(s.db.QueryRow(ctx, `INSERT INTO fonctionnalites (user_id, projet_id, titre, notes, statut, ordre)
		SELECT $1, p.id, $3, $4, $5, (SELECT COALESCE(MAX(ordre), 0) + 1 FROM fonctionnalites WHERE projet_id = p.id)
		FROM projets p WHERE p.id = $2 AND p.user_id = $1
		RETURNING `+colonnesFonctionnalite, userID, f.ProjetID, f.Titre, f.Notes, f.Statut))
}

// UpdateFonctionnalite change le titre, les notes, le statut et la tâche liée.
func (s *Store) UpdateFonctionnalite(ctx context.Context, userID int64, f Fonctionnalite) (*Fonctionnalite, error) {
	return scanFonctionnalite(s.db.QueryRow(ctx, `UPDATE fonctionnalites SET titre = $3, notes = $4, statut = $5, tache_id = NULLIF($6, 0)
		WHERE id = $1 AND user_id = $2 RETURNING `+colonnesFonctionnalite,
		f.ID, userID, f.Titre, f.Notes, f.Statut, f.TacheID))
}

// OrdonnerFonctionnalites range les fonctionnalités d'un projet dans l'ordre des ids donnés.
func (s *Store) OrdonnerFonctionnalites(ctx context.Context, userID, projetID int64, ids []int64) error {
	_, err := s.db.Exec(ctx, `WITH voulu AS (SELECT id, n FROM unnest($3::bigint[]) WITH ORDINALITY AS v(id, n)),
		rang AS (
			SELECT f.id, row_number() OVER (ORDER BY v.n NULLS LAST, f.ordre, f.id) AS r
			FROM fonctionnalites f LEFT JOIN voulu v ON v.id = f.id WHERE f.user_id = $1 AND f.projet_id = $2
		)
		UPDATE fonctionnalites f SET ordre = rang.r FROM rang WHERE f.id = rang.id`, userID, projetID, ids)
	return err
}

func (s *Store) DeleteFonctionnalite(ctx context.Context, userID, id int64) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM fonctionnalites WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// finirFonctionnalites passe à « fait » les fonctionnalités liées à une tâche cochée.
func (s *Store) finirFonctionnalites(ctx context.Context, userID, tacheID int64) error {
	_, err := s.db.Exec(ctx, `UPDATE fonctionnalites SET statut = 'fait' WHERE user_id = $1 AND tache_id = $2 AND statut <> 'fait'`, userID, tacheID)
	return err
}
