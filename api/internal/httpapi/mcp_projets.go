package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arysis/microdash/api/internal/store"
)

// --- Connecteur Claude : outils de la section Projets ---

// codeProjetMCP trouve le projet que Claude désigne par son nom (ou son code). Vide : aucun projet.
func (s *Server) codeProjetMCP(ctx context.Context, uid int64, nom string) (string, error) {
	nom = strings.TrimSpace(nom)
	if nom == "" {
		return "", nil
	}
	ps, err := s.Store.Projets(ctx, uid)
	if err != nil {
		return "", err
	}
	for _, p := range ps {
		if strings.EqualFold(p.Nom, nom) || p.Code == nom {
			return p.Code, nil
		}
	}
	for _, p := range ps {
		if p.Code == codeProjet(nom) {
			return p.Code, nil
		}
	}
	noms := make([]string, 0, len(ps))
	for _, p := range ps {
		noms = append(noms, p.Nom)
	}
	if len(noms) == 0 {
		return "", fmt.Errorf("projet inconnu : %s (aucun projet pour l'instant, crée-le avec ajouter_projet)", nom)
	}
	return "", fmt.Errorf("projet inconnu : %s (projets : %s)", nom, strings.Join(noms, ", "))
}

// projetMCP lit un projet du compte par son nom.
func (s *Server) projetMCP(ctx context.Context, uid int64, nom string) (*store.Projet, error) {
	if strings.TrimSpace(nom) == "" {
		return nil, errors.New("donne le nom du projet")
	}
	code, err := s.codeProjetMCP(ctx, uid, nom)
	if err != nil {
		return nil, err
	}
	ps, err := s.Store.Projets(ctx, uid)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if p.Code == code {
			return &p, nil
		}
	}
	return nil, errors.New("projet introuvable")
}

var nomsStatutsProjet = map[string]string{"en_cours": "en cours", "pause": "en pause", "termine": "terminé"}

func (s *Server) outilsProjets(srv *mcp.Server) {
	outil(s, srv, &mcp.Tool{Name: "lister_projets", Annotations: lecture("Lister les projets"),
		Description: "Les projets de la personne, du plus prioritaire (priorite 1) au moins prioritaire : statut, description, liens, bloc-notes, nombre de tâches à faire, et fonctionnalités dans l'ordre (id, statut : idee, a_faire, en_cours ou fait). Les tâches d'un projet : lister_taches avec projet."},
		func(ctx context.Context, uid int64, _ entreeVide) (any, error) {
			ps, err := s.projetsResumes(ctx, uid)
			if err != nil {
				return nil, err
			}
			type projetMCP struct {
				Priorite        int                    `json:"priorite"`
				Nom             string                 `json:"nom"`
				Statut          string                 `json:"statut"`
				Description     string                 `json:"description,omitempty"`
				Liens           []store.Lien           `json:"liens,omitempty"`
				Notes           string                 `json:"notes,omitempty"`
				TachesAFaire    int                    `json:"taches_a_faire"`
				Fonctionnalites []store.Fonctionnalite `json:"fonctionnalites"`
			}
			res := []projetMCP{}
			for i, p := range ps {
				fs, err := s.Store.Fonctionnalites(ctx, uid, p.ID)
				if err != nil {
					return nil, err
				}
				res = append(res, projetMCP{Priorite: i + 1, Nom: p.Nom, Statut: nomsStatutsProjet[p.Statut], Description: p.Description,
					Liens: p.Liens, Notes: p.Notes, TachesAFaire: p.Ouvertes, Fonctionnalites: fs})
			}
			return map[string]any{"aujourdhui": s.aujourdhui().Format(formatDate), "projets": res}, nil
		})

	outil(s, srv, &mcp.Tool{Name: "ajouter_projet", Annotations: ecriture("Ajouter un projet", false),
		Description: "Crée un projet dans Microdash. Il arrive en dernier dans l'ordre de priorité (ordonner_projets pour le déplacer)."},
		func(ctx context.Context, uid int64, in entreeProjet) (any, error) {
			var res projetJSON
			err := s.appeler(ctx, uid, s.createProjet, appel{methode: http.MethodPost,
				corps: store.Projet{Nom: in.Nom, Description: in.Description, Couleur: in.Couleur}}, &res)
			return map[string]any{"nom": res.Nom, "priorite": res.Ordre}, err
		})

	outil(s, srv, &mcp.Tool{Name: "ordonner_projets", Annotations: ecriture("Classer les projets", false),
		Description: "Range les projets par priorité : le premier nom donné passe en haut. Pour « classe mes projets : A, puis B, puis C »."},
		func(ctx context.Context, uid int64, in entreeOrdonnerProjets) (any, error) {
			ids := []int64{}
			for _, nom := range in.Noms {
				p, err := s.projetMCP(ctx, uid, nom)
				if err != nil {
					return nil, err
				}
				ids = append(ids, p.ID)
			}
			var ps []projetJSON
			if err := s.appeler(ctx, uid, s.ordonnerProjets, appel{methode: http.MethodPut, corps: entreeOrdre{IDs: ids}}, &ps); err != nil {
				return nil, err
			}
			noms := []string{}
			for _, p := range ps {
				noms = append(noms, p.Nom)
			}
			return map[string]any{"ordre": noms}, nil
		})

	outil(s, srv, &mcp.Tool{Name: "ajouter_fonctionnalite", Annotations: ecriture("Ajouter une fonctionnalité", false),
		Description: "Ajoute une fonctionnalité (ou une chose à faire) à la fin de la liste d'un projet."},
		func(ctx context.Context, uid int64, in entreeFonctionnalite) (any, error) {
			p, err := s.projetMCP(ctx, uid, in.Projet)
			if err != nil {
				return nil, err
			}
			var res store.Fonctionnalite
			err = s.appeler(ctx, uid, s.createFonctionnalite, appel{methode: http.MethodPost, params: idParams(p.ID),
				corps: store.Fonctionnalite{Titre: in.Titre, Notes: in.Notes, Statut: in.Statut}}, &res)
			return res, err
		})

	outil(s, srv, &mcp.Tool{Name: "modifier_fonctionnalite", Annotations: ecriture("Modifier une fonctionnalité", false),
		Description: "Modifie une fonctionnalité d'un projet : titre, notes, statut ou place dans la liste. Seuls les champs donnés changent."},
		func(ctx context.Context, uid int64, in entreeModifierFonctionnalite) (any, error) {
			f, err := s.Store.Fonctionnalite(ctx, uid, in.ID)
			if errors.Is(err, store.ErrNotFound) {
				return nil, errors.New("fonctionnalité introuvable")
			}
			if err != nil {
				return nil, err
			}
			remplacer(&f.Titre, in.Titre)
			remplacer(&f.Notes, in.Notes)
			remplacer(&f.Statut, in.Statut)
			var res store.Fonctionnalite
			if err := s.appeler(ctx, uid, s.updateFonctionnalite, appel{methode: http.MethodPut, params: idParams(f.ID), corps: f}, &res); err != nil {
				return nil, err
			}
			if in.Position == nil {
				return res, nil
			}
			fs, err := s.Store.Fonctionnalites(ctx, uid, f.ProjetID)
			if err != nil {
				return nil, err
			}
			ids := []int64{}
			for _, x := range fs {
				if x.ID != f.ID {
					ids = append(ids, x.ID)
				}
			}
			pos := min(max(*in.Position, 1), len(ids)+1) - 1
			ids = append(ids[:pos], append([]int64{f.ID}, ids[pos:]...)...)
			var liste []store.Fonctionnalite
			err = s.appeler(ctx, uid, s.ordonnerFonctionnalites, appel{methode: http.MethodPut,
				params: map[string]string{"id": strconv.FormatInt(f.ProjetID, 10)}, corps: entreeOrdre{IDs: ids}}, &liste)
			return map[string]any{"fonctionnalite": res, "liste": liste}, err
		})
}
