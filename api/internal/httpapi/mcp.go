package httpapi

import (
	"github.com/arysis/microdash/api/guide"

	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/arysis/microdash/api/internal/alertes"
	"github.com/arysis/microdash/api/internal/calc"
	"github.com/arysis/microdash/api/internal/store"
)

// --- Connecteur Claude : serveur MCP ---
//
// Chaque outil appelle le même code que l'app (les handlers de l'API), avec le compte du jeton :
// mêmes règles, mêmes messages d'erreur. Rien d'autre n'est exposé (compte, clés, saisies, Qonto).
// Des mails, Claude lit la veille et les non lus déjà copiés, et peut seulement les marquer lus.

const instructionsMCP = `Microdash gère l'activité d'un micro-entrepreneur français : tâches, agenda (rendez-vous, échéances URSSAF et impôts) et finances.
Les dates sont au format AAAA-MM-JJ, à l'heure de Paris ; chaque réponse donne « aujourdhui ». « Ce soir » ou « aujourd'hui » = la date du jour.
Avant de modifier, terminer ou supprimer une tâche ou un rendez-vous, retrouve son id avec lister_taches ou agenda.
Projets : lister_projets les donne du plus prioritaire au moins prioritaire, avec leurs fonctionnalités et leurs notes. Un projet se désigne par son nom.
Pour savoir ce que Microdash sait faire (pages, réglages, Home Assistant, abonnement calendrier, notifications…), lis le guide avec lire_guide avant de répondre ou de proposer une nouvelle fonctionnalité.
Mails : lire_veille donne le texte des mails de veille technologique, lire_mails_non_lus les autres mails non lus (expéditeur, sujet, début du texte). Après avoir donné ton résumé, marque comme lus, avec marquer_mails_lus, uniquement les mails que tu as résumés, par leur ref.`

// enregistreur garde la réponse d'un handler appelé en interne.
type enregistreur struct {
	code  int
	corps bytes.Buffer
	h     http.Header
}

func (e *enregistreur) Header() http.Header {
	if e.h == nil {
		e.h = http.Header{}
	}
	return e.h
}
func (e *enregistreur) Write(b []byte) (int, error) {
	if e.code == 0 {
		e.code = http.StatusOK
	}
	return e.corps.Write(b)
}
func (e *enregistreur) WriteHeader(code int) {
	if e.code == 0 {
		e.code = code
	}
}

// appel décrit un appel interne à un handler de l'API.
type appel struct {
	methode string
	params  map[string]string // paramètres d'adresse ({id}, {code})
	query   url.Values
	corps   any
}

// appeler exécute le handler comme si l'app l'appelait pour ce compte, et décode sa réponse JSON
// dans dest (si non nil). Une réponse d'erreur devient une erreur avec le message de l'API.
func (s *Server) appeler(ctx context.Context, uid int64, h http.HandlerFunc, a appel, dest any) error {
	var corps bytes.Buffer
	if a.corps != nil {
		if err := json.NewEncoder(&corps).Encode(a.corps); err != nil {
			return err
		}
	}
	rctx := chi.NewRouteContext()
	for k, v := range a.params {
		rctx.URLParams.Add(k, v)
	}
	ctx = context.WithValue(context.WithValue(ctx, cleCtx{}, uid), chi.RouteCtxKey, rctx)
	req, err := http.NewRequestWithContext(ctx, a.methode, "/api/mcp?"+a.query.Encode(), &corps)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	w := &enregistreur{}
	h(w, req)
	if w.code == 0 {
		w.code = http.StatusOK
	}
	if w.code >= 400 {
		var e erreurAPI
		if json.Unmarshal(w.corps.Bytes(), &e) == nil && e.Erreur != "" {
			if w.code == http.StatusConflict && e.Erreur == "profil non renseigné" {
				return errors.New("profil non renseigné : remplis « Ton activité » dans Microdash d'abord")
			}
			return errors.New(e.Erreur)
		}
		return fmt.Errorf("erreur %d", w.code)
	}
	if dest != nil && w.corps.Len() > 0 {
		return json.Unmarshal(w.corps.Bytes(), dest)
	}
	return nil
}

// compteMCP lit le compte porté par le jeton de l'appel.
func compteMCP(req *mcp.CallToolRequest) (int64, error) {
	if req.Extra == nil || req.Extra.TokenInfo == nil {
		return 0, errors.New("non connecté")
	}
	uid, ok := req.Extra.TokenInfo.Extra["uid"].(int64)
	if !ok {
		return 0, errors.New("non connecté")
	}
	return uid, nil
}

// outil ajoute un outil dont le handler reçoit le compte et renvoie une valeur à envoyer en JSON.
func outil[In any](s *Server, srv *mcp.Server, t *mcp.Tool, f func(ctx context.Context, uid int64, in In) (any, error)) {
	mcp.AddTool(srv, t, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		uid, err := compteMCP(req)
		if err != nil {
			return nil, nil, err
		}
		debut := time.Now()
		res, err := f(ctx, uid, in)
		// Journal sans contenu : quel outil, pour quel compte, réussi ou non.
		slog.Info("connecteur Claude : outil", "outil", t.Name, "compte", uid, "ok", err == nil, "duree_ms", time.Since(debut).Milliseconds())
		if err != nil {
			return nil, nil, err
		}
		texte, err := json.Marshal(res)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(texte)}}}, nil, nil
	})
}

func lecture(titre string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: titre, ReadOnlyHint: true}
}

func ecriture(titre string, destructif bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: titre, DestructiveHint: &destructif, OpenWorldHint: new(bool)}
}

// --- Entrées des outils ---

type entreeVide struct{}

type entreeListerTaches struct {
	Projet string `json:"projet,omitempty" jsonschema:"filtre facultatif : nom d'un projet (lister_projets)"`
}

type entreeTache struct {
	Titre    string `json:"titre" jsonschema:"la tâche, 200 caractères au plus (ex. : Relancer Paul)"`
	Notes    string `json:"notes,omitempty" jsonschema:"détails facultatifs"`
	Projet   string `json:"projet,omitempty" jsonschema:"facultatif : nom d'un projet (lister_projets)"`
	Duree    int    `json:"duree_minutes,omitempty" jsonschema:"durée estimée en minutes, facultative"`
	Quand    string `json:"quand,omitempty" jsonschema:"dates (un soir précis ou du debut au fin ; pour ce soir : dates sans debut), semaine (la semaine qui contient debut, sinon la semaine en cours) ou plus_tard (sans date). Par défaut : semaine"`
	Debut    string `json:"debut,omitempty" jsonschema:"AAAA-MM-JJ : premier soir où la faire ; vide = aujourd'hui"`
	Fin      string `json:"fin,omitempty" jsonschema:"AAAA-MM-JJ : dernier soir, pour quand=dates ; vide = le même jour que debut"`
	Echeance string `json:"echeance,omitempty" jsonschema:"AAAA-MM-JJ : date limite facultative"`
}

type entreeModifierTache struct {
	ID       int64   `json:"id" jsonschema:"id de la tâche (lister_taches)"`
	Titre    *string `json:"titre,omitempty" jsonschema:"nouveau titre"`
	Notes    *string `json:"notes,omitempty" jsonschema:"nouvelles notes (vide pour effacer)"`
	Projet   *string `json:"projet,omitempty" jsonschema:"nom d'un projet (lister_projets), ou vide pour aucun"`
	Duree    *int    `json:"duree_minutes,omitempty" jsonschema:"durée en minutes (0 pour effacer)"`
	Quand    *string `json:"quand,omitempty" jsonschema:"dates, semaine ou plus_tard ; avec debut et fin comme pour ajouter_tache"`
	Debut    *string `json:"debut,omitempty" jsonschema:"AAAA-MM-JJ"`
	Fin      *string `json:"fin,omitempty" jsonschema:"AAAA-MM-JJ"`
	Echeance *string `json:"echeance,omitempty" jsonschema:"AAAA-MM-JJ, ou vide pour effacer"`
}

type entreeID struct {
	ID int64 `json:"id" jsonschema:"id de l'élément"`
}

type entreeAgenda struct {
	Du string `json:"du" jsonschema:"AAAA-MM-JJ, premier jour"`
	Au string `json:"au" jsonschema:"AAAA-MM-JJ, dernier jour inclus (100 jours au plus après du)"`
}

type entreeRendezVous struct {
	Titre string `json:"titre" jsonschema:"titre du rendez-vous"`
	Jour  string `json:"jour" jsonschema:"AAAA-MM-JJ"`
	Heure string `json:"heure,omitempty" jsonschema:"HH:MM à l'heure de Paris ; vide = toute la journée"`
	Duree int    `json:"duree_minutes,omitempty" jsonschema:"durée en minutes, avec une heure seulement"`
	Notes string `json:"notes,omitempty" jsonschema:"détails facultatifs"`
}

type entreeEcheance struct {
	Code  string `json:"code" jsonschema:"code de l'échéance, le champ ref d'un élément de type echeance dans agenda (ex. : urssaf-2026-10)"`
	Faite bool   `json:"faite" jsonschema:"true : déclarée ou payée ; false : à faire de nouveau"`
}

type entreeVeille struct {
	Max int `json:"max,omitempty" jsonschema:"nombre de mails au plus, les plus anciens d'abord (par défaut 30, au plus 100) ; le reste se lit après les avoir marqués lus"`
}

type entreeMarquerLus struct {
	Refs []string `json:"refs" jsonschema:"les ref des mails à marquer comme lus dans Gmail (lire_veille ou lire_mails_non_lus), 200 au plus"`
}

type entreeBilan struct {
	Semaines int `json:"semaines,omitempty" jsonschema:"nombre de semaines, de la semaine en cours aux plus anciennes (par défaut 4, au plus 52)"`
}

type entreeProjet struct {
	Nom         string `json:"nom" jsonschema:"nom du projet, 60 caractères au plus"`
	Description string `json:"description,omitempty" jsonschema:"une phrase facultative"`
	Couleur     string `json:"couleur,omitempty" jsonschema:"safran, sarcelle, bleu, prune, olive ou ardoise (par défaut safran)"`
}

type entreeOrdonnerProjets struct {
	Noms []string `json:"noms" jsonschema:"noms des projets du plus prioritaire au moins prioritaire ; ceux qui manquent passent après, dans leur ordre d'avant"`
}

type entreeFonctionnalite struct {
	Projet string `json:"projet" jsonschema:"nom du projet"`
	Titre  string `json:"titre" jsonschema:"la fonctionnalité ou la chose à faire, 200 caractères au plus"`
	Notes  string `json:"notes,omitempty" jsonschema:"détails facultatifs"`
	Statut string `json:"statut,omitempty" jsonschema:"idee, a_faire, en_cours ou fait (par défaut a_faire)"`
}

type entreeModifierFonctionnalite struct {
	ID       int64   `json:"id" jsonschema:"id de la fonctionnalité (lister_projets)"`
	Titre    *string `json:"titre,omitempty" jsonschema:"nouveau titre"`
	Notes    *string `json:"notes,omitempty" jsonschema:"nouvelles notes (vide pour effacer)"`
	Statut   *string `json:"statut,omitempty" jsonschema:"idee, a_faire, en_cours ou fait"`
	Position *int    `json:"position,omitempty" jsonschema:"nouvelle place dans la liste du projet, 1 = en haut"`
}

type entreeFinances struct {
	Annee int `json:"annee,omitempty" jsonschema:"année civile ; par défaut l'année en cours"`
}

// --- Le serveur MCP ---

func (s *Server) serveurMCP() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "microdash", Title: "Microdash", Version: "1.0.0"},
		&mcp.ServerOptions{Instructions: instructionsMCP})

	outil(s, srv, &mcp.Tool{Name: "lire_guide", Annotations: lecture("Lire le guide"),
		Description: "Le guide utilisateur de Microdash (Markdown) : toutes les fonctionnalités, où les trouver et comment les régler. À lire pour répondre à « est-ce que Microdash sait faire… ? » ou avant de proposer une nouvelle fonctionnalité."},
		func(ctx context.Context, uid int64, _ entreeVide) (any, error) {
			return map[string]string{"guide": guide.Texte}, nil
		})

	outil(s, srv, &mcp.Tool{Name: "ce_soir", Annotations: lecture("Ce soir"),
		Description: "La liste « Ce soir » de Microdash : tâches à faire ce soir, échéances proches et rappels des modules actifs."},
		func(ctx context.Context, uid int64, _ entreeVide) (any, error) {
			var res map[string]any
			err := s.appeler(ctx, uid, s.ceSoir, appel{methode: http.MethodGet}, &res)
			return res, err
		})

	outil(s, srv, &mcp.Tool{Name: "lister_taches", Annotations: lecture("Lister les tâches"),
		Description: "Les tâches à faire (et celles cochées aujourd'hui), avec leur id, leur période (debut, fin) et leur projet."},
		func(ctx context.Context, uid int64, in entreeListerTaches) (any, error) {
			var err error
			if in.Projet, err = s.codeProjetMCP(ctx, uid, in.Projet); err != nil {
				return nil, err
			}
			var ts []tacheJSON
			if err := s.appeler(ctx, uid, s.listTaches, appel{methode: http.MethodGet}, &ts); err != nil {
				return nil, err
			}
			res := []tacheJSON{}
			for _, t := range ts {
				if in.Projet == "" || t.Projet == in.Projet {
					res = append(res, t)
				}
			}
			return map[string]any{"aujourdhui": s.aujourdhui().Format(formatDate), "taches": res}, nil
		})

	outil(s, srv, &mcp.Tool{Name: "ajouter_tache", Annotations: ecriture("Ajouter une tâche", false),
		Description: "Ajoute une tâche dans Microdash. Pour « ce soir » : quand=dates sans debut. Pour un jour précis : quand=dates et debut=ce jour. Pour cette semaine : quand=semaine. Sans date : quand=plus_tard."},
		func(ctx context.Context, uid int64, in entreeTache) (any, error) {
			var err error
			if in.Projet, err = s.codeProjetMCP(ctx, uid, in.Projet); err != nil {
				return nil, err
			}
			t := tacheJSON{Tache: store.Tache{Titre: in.Titre, Notes: in.Notes, Projet: in.Projet, Duree: in.Duree,
				Quand: in.Quand, Debut: in.Debut, Fin: in.Fin, Echeance: in.Echeance}}
			var res tacheJSON
			err = s.appeler(ctx, uid, s.createTache, appel{methode: http.MethodPost, corps: t}, &res)
			return res, err
		})

	outil(s, srv, &mcp.Tool{Name: "modifier_tache", Annotations: ecriture("Modifier une tâche", false),
		Description: "Modifie une tâche : seuls les champs donnés changent. Pour changer de jour, donne quand=dates et debut (et fin)."},
		func(ctx context.Context, uid int64, in entreeModifierTache) (any, error) {
			t, err := s.tacheMCP(ctx, uid, in.ID)
			if err != nil {
				return nil, err
			}
			remplacer(&t.Titre, in.Titre)
			remplacer(&t.Notes, in.Notes)
			if in.Projet != nil {
				if t.Projet, err = s.codeProjetMCP(ctx, uid, *in.Projet); err != nil {
					return nil, err
				}
			}
			remplacer(&t.Duree, in.Duree)
			remplacer(&t.Echeance, in.Echeance)
			if in.Quand != nil || in.Debut != nil || in.Fin != nil {
				remplacer(&t.Quand, in.Quand)
				t.Debut, t.Fin = "", ""
				remplacer(&t.Debut, in.Debut)
				remplacer(&t.Fin, in.Fin)
			}
			var res tacheJSON
			err = s.appeler(ctx, uid, s.updateTache, appel{methode: http.MethodPut, params: idParams(in.ID), corps: t}, &res)
			return res, err
		})

	outil(s, srv, &mcp.Tool{Name: "terminer_tache", Annotations: ecriture("Cocher une tâche", false),
		Description: "Coche une tâche comme faite."},
		func(ctx context.Context, uid int64, in entreeID) (any, error) {
			t, err := s.tacheMCP(ctx, uid, in.ID)
			if err != nil {
				return nil, err
			}
			t.Faite = true
			var res tacheJSON
			err = s.appeler(ctx, uid, s.updateTache, appel{methode: http.MethodPut, params: idParams(in.ID), corps: t}, &res)
			return res, err
		})

	outil(s, srv, &mcp.Tool{Name: "supprimer_tache", Annotations: ecriture("Supprimer une tâche", true),
		Description: "Supprime définitivement une tâche. Demande confirmation à la personne avant."},
		func(ctx context.Context, uid int64, in entreeID) (any, error) {
			err := s.appeler(ctx, uid, s.deleteTache, appel{methode: http.MethodDelete, params: idParams(in.ID)}, nil)
			return map[string]any{"supprimee": err == nil, "id": in.ID}, err
		})

	outil(s, srv, &mcp.Tool{Name: "bilan_taches", Annotations: lecture("Bilan des semaines"),
		Description: "Le bilan des tâches semaine par semaine (lundi-dimanche), de la semaine en cours aux plus anciennes : tâches faites (cochées dans la semaine), tâches pas faites à temps (période finie dans la semaine sans être cochée ; faite_le si faite plus tard), minutes faites et nombre de tâches faites par projet. Les semaines vides sont omises."},
		func(ctx context.Context, uid int64, in entreeBilan) (any, error) {
			n := in.Semaines
			if n <= 0 {
				n = 4
			}
			if n > 52 {
				n = 52
			}
			res, err := s.bilan(ctx, uid, n)
			return map[string]any{"aujourdhui": s.aujourdhui().Format(formatDate), "semaines": res}, err
		})

	outil(s, srv, &mcp.Tool{Name: "agenda", Annotations: lecture("Lire l'agenda"),
		Description: "L'agenda entre deux dates : rendez-vous (type evenement, ref = id du rendez-vous), tâches datées (type tache) et échéances URSSAF et impôts (type echeance, ref = code, fait = déclarée ou payée)."},
		func(ctx context.Context, uid int64, in entreeAgenda) (any, error) {
			var res map[string]any
			err := s.appeler(ctx, uid, s.getCalendrier, appel{methode: http.MethodGet,
				query: url.Values{"du": {in.Du}, "au": {in.Au}}}, &res)
			return res, err
		})

	outil(s, srv, &mcp.Tool{Name: "ajouter_rendez_vous", Annotations: ecriture("Ajouter un rendez-vous", false),
		Description: "Ajoute un rendez-vous dans l'agenda de Microdash, à une heure précise ou pour toute la journée."},
		func(ctx context.Context, uid int64, in entreeRendezVous) (any, error) {
			e := store.Evenement{Titre: in.Titre, Jour: in.Jour, Heure: in.Heure, Duree: in.Duree, Notes: in.Notes}
			var res store.Evenement
			err := s.appeler(ctx, uid, s.createEvenement, appel{methode: http.MethodPost, corps: e}, &res)
			return res, err
		})

	outil(s, srv, &mcp.Tool{Name: "supprimer_rendez_vous", Annotations: ecriture("Supprimer un rendez-vous", true),
		Description: "Supprime définitivement un rendez-vous (id = ref dans agenda). Demande confirmation à la personne avant."},
		func(ctx context.Context, uid int64, in entreeID) (any, error) {
			err := s.appeler(ctx, uid, s.deleteEvenement, appel{methode: http.MethodDelete, params: idParams(in.ID)}, nil)
			return map[string]any{"supprime": err == nil, "id": in.ID}, err
		})

	outil(s, srv, &mcp.Tool{Name: "marquer_echeance", Annotations: ecriture("Marquer une échéance", false),
		Description: "Marque une échéance URSSAF ou d'impôt comme faite (déclarée ou payée), ou de nouveau à faire."},
		func(ctx context.Context, uid int64, in entreeEcheance) (any, error) {
			var res map[string]any
			err := s.appeler(ctx, uid, s.putEcheance, appel{methode: http.MethodPut,
				params: map[string]string{"code": in.Code}, corps: map[string]bool{"faite": in.Faite}}, &res)
			return res, err
		})

	outil(s, srv, &mcp.Tool{Name: "resume_finances", Annotations: lecture("Résumé des finances"),
		Description: "Résumé de l'année : chiffre d'affaires, cotisations URSSAF estimées, dépenses, revenu net, seuils (plafonds de CA) et solde de trésorerie. Montants en euros."},
		func(ctx context.Context, uid int64, in entreeFinances) (any, error) {
			return s.resumeFinances(ctx, uid, in.Annee)
		})

	outil(s, srv, &mcp.Tool{Name: "lire_veille", Annotations: lecture("Lire la veille"),
		Description: "Les mails de veille technologique non lus (newsletters suivies), du plus ancien au plus récent, avec le début de leur texte (4 000 caractères au plus chacun). Pour en faire un résumé, puis les marquer lus avec marquer_mails_lus."},
		func(ctx context.Context, uid int64, in entreeVeille) (any, error) {
			return s.mailsMCP(ctx, uid, true, in.Max)
		})

	outil(s, srv, &mcp.Tool{Name: "lire_mails_non_lus", Annotations: lecture("Lire les mails non lus"),
		Description: "Les mails non lus des 14 derniers jours dans la boîte de réception, hors veille : expéditeur, sujet, date, 200 premiers caractères, et s'il est important (avec la raison). Le texte complet n'est pas disponible : le lien ouvre le mail dans Gmail."},
		func(ctx context.Context, uid int64, _ entreeVide) (any, error) {
			return s.mailsMCP(ctx, uid, false, 0)
		})

	outil(s, srv, &mcp.Tool{Name: "marquer_mails_lus", Annotations: ecriture("Marquer des mails comme lus", false),
		Description: "Marque des mails comme lus dans Gmail (ils sortent alors de Microdash). À faire seulement pour les mails résumés à la personne, ou qu'elle a demandé de marquer."},
		func(ctx context.Context, uid int64, in entreeMarquerLus) (any, error) {
			if err := s.appeler(ctx, uid, s.marquerMailsLus, appel{methode: http.MethodPost, corps: map[string]any{"refs": in.Refs}}, nil); err != nil {
				return nil, err
			}
			return map[string]any{"marques_lus": len(in.Refs)}, nil
		})

	s.outilsProjets(srv)
	return srv
}

// mailMCP est un mail tel que Claude le lit.
type mailMCP struct {
	Ref        string `json:"ref"`
	Expediteur string `json:"expediteur"`
	Sujet      string `json:"sujet"`
	RecuLe     string `json:"recu_le"`
	Texte      string `json:"texte,omitempty"`
	Extrait    string `json:"extrait,omitempty"`
	Important  bool   `json:"important,omitempty"`
	Raison     string `json:"raison,omitempty"`
	Lien       string `json:"lien"`
}

// mailsMCP lit les mails copiés de Gmail : ceux de la veille (veille = true, au plus max, les plus
// anciens d'abord) ou les autres (les importants d'abord).
func (s *Server) mailsMCP(ctx context.Context, uid int64, veille bool, max int) (any, error) {
	var etat mailsJSON
	if err := s.appeler(ctx, uid, s.getMails, appel{methode: http.MethodGet}, &etat); err != nil {
		return nil, err
	}
	if !etat.Connecte {
		return nil, errors.New("Gmail n'est pas connecté : connecte-le dans Réglages de Microdash")
	}
	var choisis []mailJSON
	for _, m := range etat.Mails {
		if m.Veille == veille {
			choisis = append(choisis, m)
		}
	}
	if veille {
		slices.SortStableFunc(choisis, func(a, b mailJSON) int { return a.Recu.Compare(b.Recu) })
	} else {
		slices.SortStableFunc(choisis, func(a, b mailJSON) int {
			if a.Important != b.Important {
				if a.Important {
					return -1
				}
				return 1
			}
			return b.Recu.Compare(a.Recu)
		})
	}
	total := len(choisis)
	if veille {
		if max <= 0 {
			max = 30
		}
		max = min(max, 100)
		choisis = choisis[:min(max, total)]
	}
	paris := alertes.Paris
	res := []mailMCP{}
	for _, m := range choisis {
		de := m.De
		if m.DeNom != "" {
			de = m.DeNom + " <" + m.De + ">"
		}
		mm := mailMCP{Ref: m.Ref, Expediteur: de, Sujet: m.Sujet, RecuLe: m.Recu.In(paris).Format("2006-01-02 15:04"), Lien: m.Lien}
		if veille {
			mm.Texte = m.Texte
			if mm.Texte == "" {
				mm.Texte = m.Extrait
			}
		} else {
			mm.Extrait, mm.Important, mm.Raison = m.Extrait, m.Important, m.Raison
		}
		res = append(res, mm)
	}
	out := map[string]any{"aujourdhui": s.aujourdhui().Format(formatDate), "mails": res, "total": total}
	if etat.SynchroLe != nil {
		out["copie_gmail_le"] = etat.SynchroLe.In(paris).Format("2006-01-02 15:04")
	}
	if etat.Erreur != "" {
		out["erreur_gmail"] = etat.Erreur
	}
	if total > len(res) {
		out["restants"] = total - len(res)
	}
	return out, nil
}

func remplacer[T any](champ *T, v *T) {
	if v != nil {
		*champ = *v
	}
}

func idParams(id int64) map[string]string {
	return map[string]string{"id": strconv.FormatInt(id, 10)}
}

// tacheMCP lit une tâche du compte, au format que l'API attend en écriture.
func (s *Server) tacheMCP(ctx context.Context, uid, id int64) (tacheJSON, error) {
	t, err := s.Store.Tache(ctx, uid, id)
	if errors.Is(err, store.ErrNotFound) {
		return tacheJSON{}, errors.New("tâche introuvable")
	}
	if err != nil {
		return tacheJSON{}, err
	}
	return versTacheJSON(*t), nil
}

// euros convertit des centimes en euros pour la lecture par Claude.
func euros(c int64) float64 { return float64(c) / 100 }

type totauxEuros struct {
	CA          float64 `json:"chiffre_affaires"`
	Cotisations float64 `json:"cotisations_estimees"`
	CFP         float64 `json:"cfp"`
	ImpotVL     float64 `json:"impot_versement_liberatoire"`
	URSSAFPaye  float64 `json:"urssaf_deja_paye"`
	Depenses    float64 `json:"depenses"`
	Net         float64 `json:"revenu_net"`
}

func versEuros(t calc.Totaux) totauxEuros {
	return totauxEuros{euros(t.CA), euros(t.Cotisations), euros(t.CFP), euros(t.ImpotVL), euros(t.URSSAFPaye), euros(t.Depenses), euros(t.Net)}
}

func (s *Server) resumeFinances(ctx context.Context, uid int64, annee int) (any, error) {
	q := url.Values{}
	if annee != 0 {
		q.Set("annee", strconv.Itoa(annee))
	}
	var r calc.Resultat
	if err := s.appeler(ctx, uid, s.tableauDeBord, appel{methode: http.MethodGet, query: q}, &r); err != nil {
		return nil, err
	}
	auj := s.aujourdhui().Format(formatDate)
	type moisEuros struct {
		Mois string `json:"mois"`
		totauxEuros
	}
	mois := []moisEuros{}
	for _, m := range r.Mois {
		if m.Debut <= auj {
			mois = append(mois, moisEuros{m.Libelle, versEuros(m.Totaux)})
		}
	}
	type seuil struct {
		Libelle string  `json:"libelle"`
		CA      float64 `json:"chiffre_affaires"`
		Plafond float64 `json:"plafond"`
		Part    string  `json:"part_atteinte"`
		Niveau  string  `json:"niveau"`
	}
	seuils := []seuil{}
	for _, p := range r.Plafonds {
		seuils = append(seuils, seuil{p.Libelle, euros(p.CA), euros(p.Plafond), fmt.Sprintf("%.0f %%", p.Ratio*100), p.Niveau})
	}
	res := map[string]any{
		"aujourdhui": auj, "annee": r.Annee, "total": versEuros(r.Total), "mois": mois, "seuils": seuils,
	}
	if !r.BaremeExact {
		res["note"] = fmt.Sprintf("taux du barème %d utilisés : ceux de %d ne sont pas encore connus", r.BaremeAnnee, r.Annee)
	}
	if so, err := s.Store.Solde(ctx, uid); err != nil {
		return nil, err
	} else if so != nil {
		res["solde_tresorerie"] = map[string]any{"euros": euros(so.Centimes), "au": so.Au}
	}
	return res, nil
}

// --- Branchement HTTP ---

// handlerMCP sert /mcp : jeton OAuth obligatoire, puis le transport HTTP de MCP sans session.
func (s *Server) handlerMCP() http.Handler {
	srv := s.serveurMCP()
	transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	verifier := func(ctx context.Context, jeton string, _ *http.Request) (*auth.TokenInfo, error) {
		if !strings.HasPrefix(jeton, prefixeJetonAcces) {
			return nil, auth.ErrInvalidToken
		}
		j, err := s.Store.JetonOAuth(ctx, hacherJeton(jeton), store.JetonAcces)
		if errors.Is(err, store.ErrNotFound) {
			return nil, auth.ErrInvalidToken
		}
		if err != nil {
			return nil, err
		}
		return &auth.TokenInfo{Scopes: []string{scopeMCP}, Expiration: j.Expire,
			UserID: strconv.FormatInt(j.UserID, 10), Extra: map[string]any{"uid": j.UserID}}, nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth.RequireBearerToken(verifier, &auth.RequireBearerTokenOptions{
			ResourceMetadataURL: s.urlMetadonneesRessource(r), Scopes: []string{scopeMCP},
		})(transport).ServeHTTP(w, r)
	})
}
