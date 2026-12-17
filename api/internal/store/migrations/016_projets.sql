-- Section Projets : chaque compte a ses propres projets, rangés par priorité (ordre 1 en haut).
-- Les tâches gardent le code du projet dans taches.projet ; les 4 projets fixes d'avant
-- deviennent de vrais projets pour chaque compte existant.
CREATE TABLE projets (
    id          BIGSERIAL PRIMARY KEY,
    user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code        TEXT NOT NULL CHECK (code ~ '^[a-z0-9-]{1,40}$'),
    nom         TEXT NOT NULL CHECK (length(nom) BETWEEN 1 AND 60),
    couleur     TEXT NOT NULL DEFAULT 'safran' CHECK (couleur IN ('safran', 'sarcelle', 'bleu', 'prune', 'olive', 'ardoise')),
    description TEXT NOT NULL DEFAULT '',
    notes       TEXT NOT NULL DEFAULT '',
    liens       JSONB NOT NULL DEFAULT '[]',
    statut      TEXT NOT NULL DEFAULT 'en_cours' CHECK (statut IN ('en_cours', 'pause', 'termine')),
    ordre       INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, code)
);

-- Fonctionnalités : ce qu'il reste à construire ou à faire pour un projet, dans l'ordre voulu.
CREATE TABLE fonctionnalites (
    id         BIGSERIAL PRIMARY KEY,
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    projet_id  BIGINT NOT NULL REFERENCES projets(id) ON DELETE CASCADE,
    titre      TEXT NOT NULL CHECK (length(titre) BETWEEN 1 AND 200),
    notes      TEXT NOT NULL DEFAULT '',
    statut     TEXT NOT NULL DEFAULT 'a_faire' CHECK (statut IN ('idee', 'a_faire', 'en_cours', 'fait')),
    ordre      INT NOT NULL DEFAULT 0,
    tache_id   BIGINT REFERENCES taches(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX fonctionnalites_projet ON fonctionnalites (projet_id, ordre);

INSERT INTO projets (user_id, code, nom, couleur, ordre)
SELECT u.id, p.code, p.nom, p.couleur, p.ordre
FROM users u CROSS JOIN (VALUES
    ('educari', 'Educari', 'safran', 1),
    ('saas', 'SaaS', 'sarcelle', 2),
    ('microdash', 'Microdash', 'bleu', 3),
    ('perso', 'Perso', 'olive', 4)
) AS p(code, nom, couleur, ordre);

ALTER TABLE taches DROP CONSTRAINT taches_projet_check;
ALTER TABLE taches_recurrentes DROP CONSTRAINT taches_recurrentes_projet_check;
CREATE INDEX taches_projet ON taches (user_id, projet) WHERE projet <> '';
