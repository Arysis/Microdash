package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/arysis/microdash/api/internal/modules/taches"
	"github.com/arysis/microdash/api/internal/store"
)

// --- Projets : liste par priorité, fonctionnalités, notes et liens ---

var (
	couleursProjet       = map[string]bool{"safran": true, "sarcelle": true, "bleu": true, "prune": true, "olive": true, "ardoise": true}
	statutsProjet        = map[string]bool{"en_cours": true, "pause": true, "termine": true}
	statutsFonctionnalit = map[string]bool{"idee": true, "a_faire": true, "en_cours": true, "fait": true}
)

const maxProjets = 100

// codeProjet tire un code court du nom : « Site d'Éducari » donne « site-d-educari ».
func codeProjet(nom string) string {
	accents := strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"î", "i", "ï", "i", "í", "i", "ô", "o", "ö", "o", "ó", "o", "ù", "u", "û", "u", "ü", "u", "ú", "u", "ÿ", "y", "ñ", "n", "œ", "oe", "æ", "ae")
	var b strings.Builder
	tiret := false
	for _, r := range accents.Replace(strings.ToLower(nom)) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			tiret = false
		case !tiret && b.Len() > 0:
			b.WriteByte('-')
			tiret = true
		}
	}
	code := strings.Trim(b.String(), "-")
	if len(code) > 34 {
		code = strings.Trim(code[:34], "-")
	}
	if code == "" {
		code = "projet"
	}
	return code
}

// validerProjet nettoie et vérifie les champs modifiables d'un projet.
func validerProjet(w http.ResponseWriter, p *store.Projet) bool {
	p.Nom = strings.TrimSpace(p.Nom)
	p.Description = strings.TrimSpace(p.Description)
	if p.Couleur == "" {
		p.Couleur = "safran"
	}
	if p.Statut == "" {
		p.Statut = "en_cours"
	}
	liens := []store.Lien{}
	for _, l := range p.Liens {
		l.Nom, l.URL = strings.TrimSpace(l.Nom), strings.TrimSpace(l.URL)
		if l.URL == "" {
			continue
		}
		if !strings.HasPrefix(l.URL, "https://") && !strings.HasPrefix(l.URL, "http://") {
			l.URL = "https://" + l.URL
		}
		if l.Nom == "" {
			l.Nom = strings.TrimPrefix(strings.TrimPrefix(l.URL, "https://"), "http://")
		}
		if utf8.RuneCountInString(l.Nom) > 60 || len(l.URL) > 2000 {
			erreur(w, http.StatusBadRequest, "lien trop long : 60 caractères pour le nom, 2 000 pour l'adresse")
			return false
		}
		liens = append(liens, l)
	}
	p.Liens = liens
	switch {
	case p.Nom == "":
		erreur(w, http.StatusBadRequest, "donne un nom au projet (ex. : Educari)")
	case utf8.RuneCountInString(p.Nom) > 60:
		erreur(w, http.StatusBadRequest, "nom trop long : 60 caractères au plus")
	case utf8.RuneCountInString(p.Description) > 300:
		erreur(w, http.StatusBadRequest, "description trop longue : 300 caractères au plus")
	case utf8.RuneCountInString(p.Notes) > 20000:
		erreur(w, http.StatusBadRequest, "notes trop longues : 20 000 caractères au plus")
	case len(p.Liens) > 10:
		erreur(w, http.StatusBadRequest, "10 liens au plus")
	case !couleursProjet[p.Couleur]:
		erreur(w, http.StatusBadRequest, "couleur inconnue : safran, sarcelle, bleu, prune, olive ou ardoise")
	case !statutsProjet[p.Statut]:
		erreur(w, http.StatusBadRequest, "statut inconnu : en_cours, pause ou termine")
	default:
		return true
	}
	return false
}

// projetJSON est un projet de la liste, avec le résumé de ses tâches et fonctionnalités.
type projetJSON struct {
	store.Projet
	store.CompteProjet
}

func (s *Server) listProjets(w http.ResponseWriter, r *http.Request) {
	res, err := s.projetsResumes(r.Context(), userID(r.Context()))
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, res)
}

func (s *Server) projetsResumes(ctx context.Context, uid int64) ([]projetJSON, error) {
	ps, err := s.Store.Projets(ctx, uid)
	if err != nil {
		return nil, err
	}
	comptes, err := s.Store.ComptesProjets(ctx, uid)
	if err != nil {
		return nil, err
	}
	res := make([]projetJSON, 0, len(ps))
	for _, p := range ps {
		res = append(res, projetJSON{Projet: p, CompteProjet: comptes[p.Code]})
	}
	return res, nil
}

func (s *Server) createProjet(w http.ResponseWriter, r *http.Request) {
	var in store.Projet
	if !lireJSON(w, r, &in) || !validerProjet(w, &in) {
		return
	}
	ctx, uid := r.Context(), userID(r.Context())
	noms, err := s.Store.NomsProjets(ctx, uid)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	if len(noms) >= maxProjets {
		erreur(w, http.StatusBadRequest, "100 projets au plus : supprime ceux qui sont finis")
		return
	}
	for _, nom := range noms {
		if strings.EqualFold(nom, in.Nom) {
			erreur(w, http.StatusConflict, "tu as déjà un projet « "+nom+" »")
			return
		}
	}
	// Code libre : « educari », sinon « educari-2 », « educari-3 »…
	base := codeProjet(in.Nom)
	in.Code = base
	for n := 2; ; n++ {
		if _, pris := noms[in.Code]; !pris {
			break
		}
		in.Code = base + "-" + strconv.Itoa(n)
	}
	p, err := s.Store.CreateProjet(ctx, uid, in)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusCreated, projetJSON{Projet: *p})
}

// lireProjet lit le projet {id} du compte, ou répond 404.
func (s *Server) lireProjet(w http.ResponseWriter, r *http.Request) (*store.Projet, bool) {
	id, ok := idParam(w, r)
	if !ok {
		return nil, false
	}
	p, err := s.Store.Projet(r.Context(), userID(r.Context()), id)
	if errors.Is(err, store.ErrNotFound) {
		erreur(w, http.StatusNotFound, "projet introuvable")
		return nil, false
	}
	if err != nil {
		erreurInterne(w, r, err)
		return nil, false
	}
	return p, true
}

// getProjet renvoie un projet avec ses fonctionnalités et toutes ses tâches.
func (s *Server) getProjet(w http.ResponseWriter, r *http.Request) {
	p, ok := s.lireProjet(w, r)
	if !ok {
		return
	}
	ctx, uid := r.Context(), userID(r.Context())
	fs, err := s.Store.Fonctionnalites(ctx, uid, p.ID)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	ts, err := s.Store.TachesProjet(ctx, uid, p.Code)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	tj := make([]tacheJSON, 0, len(ts))
	for _, t := range ts {
		tj = append(tj, versTacheJSON(t))
	}
	ecrireJSON(w, http.StatusOK, map[string]any{"projet": p, "fonctionnalites": fs, "taches": tj})
}

func (s *Server) updateProjet(w http.ResponseWriter, r *http.Request) {
	avant, ok := s.lireProjet(w, r)
	if !ok {
		return
	}
	var in store.Projet
	if !lireJSON(w, r, &in) || !validerProjet(w, &in) {
		return
	}
	ctx, uid := r.Context(), userID(r.Context())
	if !strings.EqualFold(in.Nom, avant.Nom) {
		noms, err := s.Store.NomsProjets(ctx, uid)
		if err != nil {
			erreurInterne(w, r, err)
			return
		}
		for code, nom := range noms {
			if code != avant.Code && strings.EqualFold(nom, in.Nom) {
				erreur(w, http.StatusConflict, "tu as déjà un projet « "+nom+" »")
				return
			}
		}
	}
	in.ID = avant.ID
	p, err := s.Store.UpdateProjet(ctx, uid, in)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, p)
}

// putNotesProjet enregistre le bloc-notes seul : la page l'envoie pendant la frappe.
func (s *Server) putNotesProjet(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var in struct {
		Notes string `json:"notes"`
	}
	if !lireJSON(w, r, &in) {
		return
	}
	if utf8.RuneCountInString(in.Notes) > 20000 {
		erreur(w, http.StatusBadRequest, "notes trop longues : 20 000 caractères au plus")
		return
	}
	err := s.Store.NotesProjet(r.Context(), userID(r.Context()), id, in.Notes)
	if errors.Is(err, store.ErrNotFound) {
		erreur(w, http.StatusNotFound, "projet introuvable")
		return
	}
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type entreeOrdre struct {
	IDs []int64 `json:"ids"`
}

// ordonnerProjets range les projets dans l'ordre donné, le plus prioritaire en premier.
func (s *Server) ordonnerProjets(w http.ResponseWriter, r *http.Request) {
	var in entreeOrdre
	if !lireJSON(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > maxProjets {
		erreur(w, http.StatusBadRequest, "donne les projets dans l'ordre voulu")
		return
	}
	ctx, uid := r.Context(), userID(r.Context())
	if err := s.Store.OrdonnerProjets(ctx, uid, in.IDs); err != nil {
		erreurInterne(w, r, err)
		return
	}
	res, err := s.projetsResumes(ctx, uid)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, res)
}

func (s *Server) deleteProjet(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	err := s.Store.DeleteProjet(r.Context(), userID(r.Context()), id)
	if errors.Is(err, store.ErrNotFound) {
		erreur(w, http.StatusNotFound, "projet introuvable")
		return
	}
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// projetConnu dit si le code désigne un projet du compte (vide : aucun projet).
func (s *Server) projetConnu(ctx context.Context, uid int64, code string) (bool, error) {
	if code == "" {
		return true, nil
	}
	noms, err := s.Store.NomsProjets(ctx, uid)
	if err != nil {
		return false, err
	}
	_, ok := noms[code]
	return ok, nil
}

// --- Fonctionnalités ---

func validerFonctionnalite(w http.ResponseWriter, f *store.Fonctionnalite) bool {
	f.Titre = strings.TrimSpace(f.Titre)
	f.Notes = strings.TrimSpace(f.Notes)
	if f.Statut == "" {
		f.Statut = "a_faire"
	}
	switch {
	case f.Titre == "":
		erreur(w, http.StatusBadRequest, "écris la fonctionnalité (ex. : Export PDF)")
	case utf8.RuneCountInString(f.Titre) > 200:
		erreur(w, http.StatusBadRequest, "titre trop long : 200 caractères au plus, le reste va dans les notes")
	case utf8.RuneCountInString(f.Notes) > 4000:
		erreur(w, http.StatusBadRequest, "notes trop longues : 4 000 caractères au plus")
	case !statutsFonctionnalit[f.Statut]:
		erreur(w, http.StatusBadRequest, "statut inconnu : idee, a_faire, en_cours ou fait")
	default:
		return true
	}
	return false
}

func (s *Server) createFonctionnalite(w http.ResponseWriter, r *http.Request) {
	p, ok := s.lireProjet(w, r)
	if !ok {
		return
	}
	var in store.Fonctionnalite
	if !lireJSON(w, r, &in) || !validerFonctionnalite(w, &in) {
		return
	}
	in.ProjetID = p.ID
	f, err := s.Store.CreateFonctionnalite(r.Context(), userID(r.Context()), in)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusCreated, f)
}

func (s *Server) ordonnerFonctionnalites(w http.ResponseWriter, r *http.Request) {
	p, ok := s.lireProjet(w, r)
	if !ok {
		return
	}
	var in entreeOrdre
	if !lireJSON(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 || len(in.IDs) > 1000 {
		erreur(w, http.StatusBadRequest, "donne les fonctionnalités dans l'ordre voulu")
		return
	}
	ctx, uid := r.Context(), userID(r.Context())
	if err := s.Store.OrdonnerFonctionnalites(ctx, uid, p.ID, in.IDs); err != nil {
		erreurInterne(w, r, err)
		return
	}
	fs, err := s.Store.Fonctionnalites(ctx, uid, p.ID)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, fs)
}

// lireFonctionnalite lit la fonctionnalité {id} du compte, ou répond 404.
func (s *Server) lireFonctionnalite(w http.ResponseWriter, r *http.Request) (*store.Fonctionnalite, bool) {
	id, ok := idParam(w, r)
	if !ok {
		return nil, false
	}
	f, err := s.Store.Fonctionnalite(r.Context(), userID(r.Context()), id)
	if errors.Is(err, store.ErrNotFound) {
		erreur(w, http.StatusNotFound, "fonctionnalité introuvable")
		return nil, false
	}
	if err != nil {
		erreurInterne(w, r, err)
		return nil, false
	}
	return f, true
}

func (s *Server) updateFonctionnalite(w http.ResponseWriter, r *http.Request) {
	avant, ok := s.lireFonctionnalite(w, r)
	if !ok {
		return
	}
	var in store.Fonctionnalite
	if !lireJSON(w, r, &in) || !validerFonctionnalite(w, &in) {
		return
	}
	in.ID, in.ProjetID, in.TacheID = avant.ID, avant.ProjetID, avant.TacheID
	f, err := s.Store.UpdateFonctionnalite(r.Context(), userID(r.Context()), in)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusOK, f)
}

func (s *Server) deleteFonctionnalite(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	err := s.Store.DeleteFonctionnalite(r.Context(), userID(r.Context()), id)
	if errors.Is(err, store.ErrNotFound) {
		erreur(w, http.StatusNotFound, "fonctionnalité introuvable")
		return
	}
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// tacheFonctionnalite crée la tâche d'une fonctionnalité, dans son projet, et la passe « en cours ».
// Cocher la tâche passera la fonctionnalité à « fait ».
func (s *Server) tacheFonctionnalite(w http.ResponseWriter, r *http.Request) {
	f, ok := s.lireFonctionnalite(w, r)
	if !ok {
		return
	}
	var in struct {
		Quand string `json:"quand"`
		Debut string `json:"debut"`
		Fin   string `json:"fin"`
	}
	if !lireJSON(w, r, &in) {
		return
	}
	if in.Quand == "" {
		in.Quand = taches.Semaine
	}
	ctx, uid := r.Context(), userID(r.Context())
	p, err := s.Store.Projet(ctx, uid, f.ProjetID)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	debut, fin, err := taches.Periode(in.Quand, in.Debut, in.Fin, s.aujourdhui())
	if err != nil {
		erreur(w, http.StatusBadRequest, err.Error())
		return
	}
	t, err := s.Store.CreateTache(ctx, uid, store.Tache{
		Titre: f.Titre, Notes: f.Notes, Projet: p.Code, Quand: in.Quand, Debut: debut, Fin: fin,
	})
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	f.TacheID = t.ID
	if f.Statut == "idee" || f.Statut == "a_faire" || f.Statut == "fait" {
		f.Statut = "en_cours"
	}
	f, err = s.Store.UpdateFonctionnalite(ctx, uid, *f)
	if err != nil {
		erreurInterne(w, r, err)
		return
	}
	ecrireJSON(w, http.StatusCreated, map[string]any{"fonctionnalite": f, "tache": versTacheJSON(*t)})
}

// routesProjets branche la section Projets.
func (s *Server) routesProjets(r chi.Router) {
	r.Get("/projets", s.listProjets)
	r.Post("/projets", s.createProjet)
	r.Put("/projets/ordre", s.ordonnerProjets)
	r.Get("/projets/{id}", s.getProjet)
	r.Put("/projets/{id}", s.updateProjet)
	r.Put("/projets/{id}/notes", s.putNotesProjet)
	r.Delete("/projets/{id}", s.deleteProjet)
	r.Post("/projets/{id}/fonctionnalites", s.createFonctionnalite)
	r.Put("/projets/{id}/fonctionnalites/ordre", s.ordonnerFonctionnalites)
	r.Put("/fonctionnalites/{id}", s.updateFonctionnalite)
	r.Delete("/fonctionnalites/{id}", s.deleteFonctionnalite)
	r.Post("/fonctionnalites/{id}/tache", s.tacheFonctionnalite)
}
