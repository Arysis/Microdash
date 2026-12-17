import { createRouter, createWebHistory } from 'vue-router'
import { session, chargerSession, chargerModules } from './session.js'
import { site } from '../theme.js'

// acces : « public » pour tout le monde, « invite » pour les visiteurs non connectés, « membre » pour l'app,
// « connecte » pour une page seule qui demande d'être connecté (sans menu ni profil requis).
const routes = [
  { path: '/', component: () => import('./views/AccueilView.vue'), meta: { acces: 'public', titre: null, description: site.description } },
  { path: '/connexion', component: () => import('./views/ConnexionView.vue'), props: { mode: 'connexion' }, meta: { acces: 'invite', titre: 'Connexion', description: 'Connecte-toi à ton compte Microdash.' } },
  { path: '/inscription', component: () => import('./views/ConnexionView.vue'), props: { mode: 'inscription' }, meta: { acces: 'invite', titre: 'Créer un compte', description: 'Crée ton compte Microdash gratuit avec une adresse e-mail.' } },
  { path: '/mot-de-passe-oublie', component: () => import('./views/ConnexionView.vue'), props: { mode: 'oubli' }, meta: { acces: 'invite', titre: 'Mot de passe oublié', noindex: true } },
  { path: '/mentions-legales', component: () => import('./views/MentionsLegalesView.vue'), meta: { acces: 'public', titre: 'Mentions légales', description: "Éditeur et hébergeur du site Microdash." } },
  { path: '/confidentialite', component: () => import('./views/ConfidentialiteView.vue'), meta: { acces: 'public', titre: 'Confidentialité', description: 'Les données que Microdash garde, pourquoi, combien de temps, et comment les effacer.' } },
  { path: '/ce-soir', component: () => import('./views/CeSoirView.vue'), meta: { acces: 'membre', titre: 'Ce soir', relief: true } },
  // groupe : onglet du menu allumé sur la page (Finances regroupe trois pages).
  { path: '/tableau-de-bord', component: () => import('./views/TableauDeBordView.vue'), meta: { acces: 'membre', titre: 'Tableau de bord', relief: true, groupe: 'finances' } },
  { path: '/saisies', component: () => import('./views/TransactionsView.vue'), meta: { acces: 'membre', titre: 'Saisies', relief: true, groupe: 'finances' } },
  { path: '/tresorerie', component: () => import('./views/TresorerieView.vue'), meta: { acces: 'membre', titre: 'Trésorerie', relief: true, groupe: 'finances' } },
  { path: '/taches', component: () => import('./views/TachesView.vue'), meta: { acces: 'membre', titre: 'Tâches', relief: true, groupe: 'taches' } },
  { path: '/projets', component: () => import('./views/ProjetsView.vue'), meta: { acces: 'membre', titre: 'Projets', relief: true, groupe: 'taches' } },
  { path: '/projets/:id(\\d+)', component: () => import('./views/ProjetView.vue'), props: true, meta: { acces: 'membre', titre: 'Projet', relief: true, groupe: 'taches' } },
  { path: '/mails', component: () => import('./views/MailsView.vue'), meta: { acces: 'membre', titre: 'Mails', relief: true } },
  { path: '/echeances', component: () => import('./views/EcheancesView.vue'), meta: { acces: 'membre', titre: 'Échéances', relief: true, groupe: 'finances' } },
  { path: '/agenda', component: () => import('./views/AgendaView.vue'), meta: { acces: 'membre', titre: 'Agenda', relief: true, large: true } },
  { path: '/autoriser-claude', component: () => import('./views/AutoriserClaudeView.vue'), meta: { acces: 'connecte', titre: 'Autoriser Claude', noindex: true } },
  { path: '/desinscription', component: () => import('./views/DesinscriptionView.vue'), meta: { acces: 'public', titre: 'Rappels par e-mail', noindex: true } },
  { path: '/profil', component: () => import('./views/ProfilView.vue'), meta: { acces: 'membre', titre: 'Ton activité', groupe: 'plus' } },
  { path: '/compte', component: () => import('./views/CompteView.vue'), meta: { acces: 'membre', titre: 'Compte', groupe: 'plus' } },
  { path: '/claude', component: () => import('./views/ClaudeView.vue'), meta: { acces: 'membre', titre: 'Commandes Claude', groupe: 'plus' } },
  { path: '/partager', component: () => import('./views/PartagerView.vue'), meta: { acces: 'membre', titre: 'Nouvelle tâche', noindex: true } },
  { path: '/aide', component: () => import('./views/AideView.vue'), meta: { acces: 'membre', titre: 'Aide', groupe: 'plus' } },
  { path: '/plus', component: () => import('./views/PlusView.vue'), meta: { acces: 'membre', titre: 'Plus', groupe: 'plus' } },
  { path: '/reglages', component: () => import('./views/ReglagesView.vue'), meta: { acces: 'membre', titre: 'Réglages', groupe: 'plus' } },
  // Anciennes adresses du socle.
  { path: '/transactions', redirect: '/saisies' },
  { path: '/:chemin(.*)*', component: () => import('./views/PageIntrouvableView.vue'), meta: { acces: 'public', titre: 'Page introuvable', noindex: true } },
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior: () => ({ top: 0 }),
})

// suiteSure : une adresse de l'app où revenir après la connexion, jamais un autre site.
export function suiteSure(suite) {
  return typeof suite === 'string' && suite.startsWith('/') && !suite.startsWith('//') && !suite.startsWith('/\\') ? suite : null
}

router.beforeEach(async (to) => {
  if (!session.charge) await chargerSession()
  const connecte = Boolean(session.user)
  if (to.path === '/' && connecte) return '/ce-soir'
  if (to.meta.acces === 'invite' && connecte) return suiteSure(to.query.suite) || '/ce-soir'
  if (to.meta.acces === 'connecte' && !connecte) return { path: '/connexion', query: { suite: to.fullPath } }
  if (to.meta.acces === 'membre') {
    // Une capture (Partager › Microdash) reprend après la connexion.
    if (!connecte) return to.path === '/partager' ? { path: '/connexion', query: { suite: to.fullPath } } : '/connexion'
    if (!session.modules) await chargerModules()
    // Tant que le profil n'est pas renseigné, aucun calcul n'est possible.
    if (!session.user.profil_complet && to.path !== '/profil') return '/profil'
  }
  return true
})

function majBalise(selecteur, attribut, valeur) {
  document.querySelector(selecteur)?.setAttribute(attribut, valeur)
}

// Titre, description et adresse canonique propres à chaque page.
router.afterEach((to) => {
  document.title = to.meta.titre
    ? `${to.meta.titre} · ${site.nom}`
    : `${site.nom} : cotisations URSSAF et revenu net des micro-entrepreneurs`
  majBalise('meta[name="description"]', 'content', to.meta.description || site.description)
  majBalise('link[rel="canonical"]', 'href', `${location.origin}${to.path}`)
  // Le serveur renvoie l'app pour toute adresse : on dit aux moteurs de ne pas indexer la page 404.
  majBalise('meta[name="robots"]', 'content', to.meta.noindex ? 'noindex' : 'index, follow')
})

export default router
