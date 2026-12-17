<script setup>
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowUp, ArrowDown, ChevronLeft, ExternalLink, Plus, X } from 'lucide-vue-next'
import { api } from '../api.js'
import { demanderConfirmation } from '../confirmation.js'
import { dateCourte } from '../echeances.js'
import {
  chargerProjets, couleurs, statutsProjet, statutsFonctionnalite, deplacer,
  listes, duree, lireDuree, aujourdhuiLocal, lundi, periode,
} from '../taches.js'

const props = defineProps({ id: { type: String, required: true } })
const router = useRouter()
const icone = { size: 20, 'stroke-width': 1.75, 'aria-hidden': 'true' }
const annee = new Date().getFullYear()
const jour = aujourdhuiLocal()

const projet = ref(null)
const fonctionnalites = ref([])
const taches = ref([])
const erreur = ref('')

async function charger() {
  erreur.value = ''
  try {
    const r = await api.get(`/projets/${props.id}`)
    projet.value = r.projet
    fonctionnalites.value = r.fonctionnalites
    taches.value = r.taches
    notes.value = r.projet.notes
    notesEtat.value = ''
  } catch (e) {
    erreur.value = e.message
  }
}
watch(() => props.id, charger, { immediate: true })

const pastille = computed(() => ({ background: `var(--projet-${projet.value?.couleur || 'ardoise'})` }))
const nomStatut = (liste, code) => liste.find((s) => s.code === code)?.nom || ''

// --- Modifier le projet : nom, couleur, description, statut, liens ---
const edition = ref(false)
const brouillon = reactive({ nom: '', couleur: '', description: '', statut: '', liens: [] })
const enregistrement = ref(false)

function modifier() {
  Object.assign(brouillon, {
    nom: projet.value.nom, couleur: projet.value.couleur, description: projet.value.description,
    statut: projet.value.statut, liens: projet.value.liens.map((l) => ({ ...l })),
  })
  if (!brouillon.liens.length) brouillon.liens.push({ nom: '', url: '' })
  edition.value = true
}

async function enregistrer() {
  enregistrement.value = true
  erreur.value = ''
  try {
    projet.value = await api.put(`/projets/${projet.value.id}`, {
      ...brouillon, notes: notes.value, liens: brouillon.liens.filter((l) => l.url.trim()),
    })
    edition.value = false
    chargerProjets().catch(() => {})
  } catch (e) {
    erreur.value = e.message
  } finally {
    enregistrement.value = false
  }
}

async function supprimer() {
  const ok = await demanderConfirmation({
    titre: 'Supprimer le projet ?',
    message: `« ${projet.value.nom} », ses fonctionnalités et ses notes seront effacés. Ses tâches restent, sans projet.`,
    action: 'Supprimer',
  })
  if (!ok) return
  try {
    await api.del(`/projets/${projet.value.id}`)
    await chargerProjets().catch(() => {})
    router.push('/projets')
  } catch (e) {
    erreur.value = e.message
  }
}

// --- Tâches du projet ---
const ouvertes = computed(() => taches.value.filter((t) => !t.faite))
const faites = computed(() => taches.value.filter((t) => t.faite))
const nouvelle = reactive({ texte: '', quand: 'semaine' })
const ajoutTache = ref(false)

function periodeDe(quand) {
  if (quand === 'dates') return { quand: 'dates', debut: jour, fin: jour }
  if (quand === 'semaine') return { quand: 'semaine', debut: lundi(jour) }
  return { quand: 'plus_tard' }
}

async function ajouterTache() {
  const { titre, minutes } = lireDuree(nouvelle.texte)
  if (!titre) return
  ajoutTache.value = true
  erreur.value = ''
  try {
    const t = await api.post('/taches', { titre, duree_minutes: minutes, projet: projet.value.code, ...periodeDe(nouvelle.quand) })
    taches.value = [...taches.value, t]
    nouvelle.texte = ''
  } catch (e) {
    erreur.value = e.message
  } finally {
    ajoutTache.value = false
  }
}

function metaTache(t) {
  const morceaux = []
  if (t.debut) morceaux.push(periode(t, jour))
  else if (!t.faite) morceaux.push('plus tard')
  if (t.duree_minutes) morceaux.push(duree(t.duree_minutes))
  if (t.echeance) morceaux.push(`avant le ${dateCourte(t.echeance, annee)}`)
  if (t.faite) morceaux.push(`faite le ${dateCourte(t.faite_le, annee)}`)
  return morceaux.join(' · ')
}

async function cocher(t) {
  erreur.value = ''
  const corps = {
    titre: t.titre, notes: t.notes, projet: t.projet, duree_minutes: t.duree_minutes || 0, echeance: t.echeance || '',
    faite: !t.faite, quand: t.quand, ...(t.debut ? { debut: t.debut, fin: t.fin } : {}),
  }
  try {
    const maj = await api.put(`/taches/${t.id}`, corps)
    taches.value = taches.value.map((x) => (x.id === t.id ? maj : x))
    // Une fonctionnalité liée à la tâche passe à « Fait » avec elle.
    if (maj.faite) {
      fonctionnalites.value = fonctionnalites.value.map((f) => (f.tache_id === t.id ? { ...f, statut: 'fait' } : f))
    }
  } catch (e) {
    erreur.value = e.message
  }
}

// --- Fonctionnalités ---
const titreFonction = ref('')
const ajoutFonction = ref(false)
const reordonner = ref(false)
const fonctionEditee = ref(null)
const brouillonFonction = reactive({ titre: '', notes: '', statut: '' })
const restantes = computed(() => fonctionnalites.value.filter((f) => f.statut !== 'fait'))
const finies = computed(() => fonctionnalites.value.filter((f) => f.statut === 'fait'))

async function ajouterFonction() {
  if (!titreFonction.value.trim()) return
  ajoutFonction.value = true
  erreur.value = ''
  try {
    const f = await api.post(`/projets/${projet.value.id}/fonctionnalites`, { titre: titreFonction.value })
    fonctionnalites.value = [...fonctionnalites.value, f]
    titreFonction.value = ''
  } catch (e) {
    erreur.value = e.message
  } finally {
    ajoutFonction.value = false
  }
}

const remplacerFonction = (f) => { fonctionnalites.value = fonctionnalites.value.map((x) => (x.id === f.id ? f : x)) }

async function changerStatut(f, statut) {
  erreur.value = ''
  try {
    remplacerFonction(await api.put(`/fonctionnalites/${f.id}`, { titre: f.titre, notes: f.notes, statut }))
  } catch (e) {
    erreur.value = e.message
  }
}

function editerFonction(f) {
  fonctionEditee.value = f.id
  Object.assign(brouillonFonction, { titre: f.titre, notes: f.notes, statut: f.statut })
}

async function enregistrerFonction() {
  erreur.value = ''
  try {
    remplacerFonction(await api.put(`/fonctionnalites/${fonctionEditee.value}`, { ...brouillonFonction }))
    fonctionEditee.value = null
  } catch (e) {
    erreur.value = e.message
  }
}

async function supprimerFonction(f) {
  const ok = await demanderConfirmation({ titre: 'Supprimer la fonctionnalité ?', message: `« ${f.titre} » sera effacée.`, action: 'Supprimer' })
  if (!ok) return
  try {
    await api.del(`/fonctionnalites/${f.id}`)
    fonctionnalites.value = fonctionnalites.value.filter((x) => x.id !== f.id)
    fonctionEditee.value = null
  } catch (e) {
    erreur.value = e.message
  }
}

// En fait une tâche de cette semaine, rangée dans le projet ; la fonctionnalité passe « En cours ».
async function enFaireUneTache(f) {
  erreur.value = ''
  try {
    const r = await api.post(`/fonctionnalites/${f.id}/tache`, { quand: 'semaine' })
    remplacerFonction(r.fonctionnalite)
    taches.value = [...taches.value, r.tache]
  } catch (e) {
    erreur.value = e.message
  }
}

async function bougerFonction(i, n) {
  const avant = fonctionnalites.value
  fonctionnalites.value = [...deplacer(restantes.value, i, n), ...finies.value]
  try {
    fonctionnalites.value = await api.put(`/projets/${projet.value.id}/fonctionnalites/ordre`, { ids: fonctionnalites.value.map((f) => f.id) })
  } catch (e) {
    fonctionnalites.value = avant
    erreur.value = e.message
  }
}

// --- Bloc-notes : enregistré tout seul, une seconde après la dernière frappe ---
const notes = ref('')
const notesEtat = ref('')
let minuteur = null

async function enregistrerNotes() {
  clearTimeout(minuteur)
  minuteur = null
  if (!projet.value || notes.value === projet.value.notes) return
  const texte = notes.value
  notesEtat.value = 'Enregistrement…'
  try {
    await api.put(`/projets/${projet.value.id}/notes`, { notes: texte })
    projet.value.notes = texte
    notesEtat.value = 'Enregistré'
  } catch (e) {
    notesEtat.value = `Pas enregistré : ${e.message}`
  }
}
function frappe() {
  notesEtat.value = ''
  clearTimeout(minuteur)
  minuteur = setTimeout(enregistrerNotes, 1000)
}
onBeforeUnmount(() => { if (minuteur) enregistrerNotes() })
</script>

<template>
  <div class="bandeau">
    <RouterLink class="retour" to="/projets"><ChevronLeft v-bind="icone" />Projets</RouterLink>
    <h1 v-if="projet"><span class="pastille" :style="pastille" />{{ projet.nom }}</h1>
    <p v-if="projet">
      {{ [projet.statut !== 'en_cours' ? nomStatut(statutsProjet, projet.statut) : '', projet.description].filter(Boolean).join(' · ') || 'Ajoute une description, des liens et tes fonctionnalités.' }}
    </p>
  </div>

  <div class="pile-relief">
    <p v-if="erreur" class="carte erreur" role="alert">{{ erreur }}</p>

    <template v-if="projet">
      <!-- En-tête : liens et réglages du projet -->
      <section class="carte" aria-label="Réglages du projet">
        <form v-if="edition" class="edition" @submit.prevent="enregistrer">
          <label>Nom <input v-model="brouillon.nom" maxlength="60" required /></label>
          <label>Description <input v-model="brouillon.description" maxlength="300" placeholder="Une phrase sur le projet" /></label>
          <div class="ligne">
            <label>Statut
              <select v-model="brouillon.statut">
                <option v-for="s in statutsProjet" :key="s.code" :value="s.code">{{ s.nom }}</option>
              </select>
            </label>
            <fieldset class="couleurs">
              <legend>Couleur</legend>
              <label v-for="c in couleurs" :key="c.code" class="couleur" :title="c.nom">
                <input v-model="brouillon.couleur" type="radio" name="couleur" :value="c.code" />
                <span class="pastille grande" :style="{ background: `var(--projet-${c.code})` }" />
                <span class="sr-only">{{ c.nom }}</span>
              </label>
            </fieldset>
          </div>
          <fieldset class="liens-edition">
            <legend>Liens (site, dépôt GitHub, Stripe…)</legend>
            <div v-for="(l, i) in brouillon.liens" :key="i" class="lien-ligne">
              <input v-model="l.nom" maxlength="60" placeholder="Nom (ex. : Site)" :aria-label="`Nom du lien ${i + 1}`" />
              <input v-model="l.url" maxlength="2000" inputmode="url" placeholder="https://…" :aria-label="`Adresse du lien ${i + 1}`" />
              <button type="button" class="icone-bouton" :aria-label="`Retirer le lien ${i + 1}`" @click="brouillon.liens.splice(i, 1)"><X v-bind="icone" /></button>
            </div>
            <button v-if="brouillon.liens.length < 10" type="button" class="lien-bouton" @click="brouillon.liens.push({ nom: '', url: '' })">Ajouter un lien</button>
          </fieldset>
          <div class="boutons-edition">
            <button type="button" class="lien-bouton danger" @click="supprimer">Supprimer le projet</button>
            <button type="button" class="bouton secondaire" @click="edition = false">Annuler</button>
            <button class="bouton principal" :disabled="enregistrement">Enregistrer</button>
          </div>
        </form>
        <div v-else class="entete">
          <ul v-if="projet.liens.length" class="liens">
            <li v-for="(l, i) in projet.liens" :key="i">
              <a :href="l.url" target="_blank" rel="noopener">{{ l.nom }}<ExternalLink :size="14" :stroke-width="1.75" aria-hidden="true" /></a>
            </li>
          </ul>
          <p v-else class="aide">Pas encore de lien.</p>
          <button class="bouton secondaire" @click="modifier">Modifier</button>
        </div>
      </section>

      <!-- Fonctionnalités -->
      <section class="carte bloc" aria-labelledby="titre-fonctions">
        <div class="titre-ligne">
          <h2 id="titre-fonctions">Fonctionnalités</h2>
          <button v-if="restantes.length > 1" class="lien-bouton" :aria-pressed="reordonner" @click="reordonner = !reordonner">
            {{ reordonner ? 'Terminé' : 'Réordonner' }}
          </button>
        </div>
        <form class="champ-ajout" @submit.prevent="ajouterFonction">
          <label for="nouvelle-fonction" class="sr-only">Nouvelle fonctionnalité</label>
          <input id="nouvelle-fonction" v-model="titreFonction" maxlength="200" placeholder="Ex. : Export PDF des factures" autocomplete="off" />
          <button class="bouton principal" :disabled="ajoutFonction || !titreFonction.trim()">Ajouter</button>
        </form>
        <p v-if="!restantes.length" class="vide">Note ici ce que tu veux construire ou faire pour ce projet.</p>
        <ol>
          <li v-for="(f, i) in restantes" :key="f.id">
            <form v-if="fonctionEditee === f.id" class="edition" @submit.prevent="enregistrerFonction">
              <label>Fonctionnalité <input v-model="brouillonFonction.titre" maxlength="200" required /></label>
              <label>Statut
                <select v-model="brouillonFonction.statut">
                  <option v-for="s in statutsFonctionnalite" :key="s.code" :value="s.code">{{ s.nom }}</option>
                </select>
              </label>
              <label>Notes <textarea v-model="brouillonFonction.notes" rows="3" maxlength="4000" /></label>
              <div class="boutons-edition">
                <button type="button" class="lien-bouton danger" @click="supprimerFonction(f)">Supprimer</button>
                <button type="button" class="bouton secondaire" @click="fonctionEditee = null">Annuler</button>
                <button class="bouton principal">Enregistrer</button>
              </div>
            </form>
            <template v-else>
              <span class="rang">{{ i + 1 }}</span>
              <button class="corps" :aria-label="`Modifier « ${f.titre} »`" @click="editerFonction(f)">
                <span class="titre">{{ f.titre }}</span>
                <small v-if="f.notes">{{ f.notes }}</small>
              </button>
              <template v-if="reordonner">
                <button class="icone-bouton" :disabled="i === 0" :aria-label="`Monter « ${f.titre} »`" @click="bougerFonction(i, -1)"><ArrowUp v-bind="icone" /></button>
                <button class="icone-bouton" :disabled="i === restantes.length - 1" :aria-label="`Descendre « ${f.titre} »`" @click="bougerFonction(i, 1)"><ArrowDown v-bind="icone" /></button>
              </template>
              <div v-else class="actions">
                <button v-if="!f.tache_id" class="lien-bouton" :aria-label="`En faire une tâche cette semaine : « ${f.titre} »`" @click="enFaireUneTache(f)">En faire une tâche</button>
                <select class="statut" :value="f.statut" :aria-label="`Statut de « ${f.titre} »`" @change="changerStatut(f, $event.target.value)">
                  <option v-for="s in statutsFonctionnalite" :key="s.code" :value="s.code">{{ s.nom }}</option>
                </select>
              </div>
            </template>
          </li>
        </ol>
        <details v-if="finies.length">
          <summary>Faites ({{ finies.length }})</summary>
          <ul class="finies">
            <li v-for="f in finies" :key="f.id">
              <button class="corps" :aria-label="`Modifier « ${f.titre} »`" @click="editerFonction(f)"><span class="trait-fait">{{ f.titre }}</span></button>
              <button class="lien-bouton" @click="changerStatut(f, 'a_faire')">Rouvrir</button>
            </li>
          </ul>
          <form v-if="finies.some((f) => f.id === fonctionEditee)" class="edition" @submit.prevent="enregistrerFonction">
            <label>Fonctionnalité <input v-model="brouillonFonction.titre" maxlength="200" required /></label>
            <label>Notes <textarea v-model="brouillonFonction.notes" rows="3" maxlength="4000" /></label>
            <div class="boutons-edition">
              <button type="button" class="lien-bouton danger" @click="supprimerFonction(fonctionnalites.find((f) => f.id === fonctionEditee))">Supprimer</button>
              <button type="button" class="bouton secondaire" @click="fonctionEditee = null">Annuler</button>
              <button class="bouton principal">Enregistrer</button>
            </div>
          </form>
        </details>
      </section>

      <!-- Tâches du projet -->
      <section class="carte bloc" aria-labelledby="titre-taches">
        <div class="titre-ligne">
          <h2 id="titre-taches">Tâches</h2>
          <RouterLink class="lien-bouton" :to="{ path: '/taches', query: { projet: projet.code } }">Modifier dans Tâches</RouterLink>
        </div>
        <form class="ajout-tache" @submit.prevent="ajouterTache">
          <div class="champ-ajout">
            <label for="nouvelle-tache" class="sr-only">Nouvelle tâche du projet</label>
            <input id="nouvelle-tache" v-model="nouvelle.texte" maxlength="220" placeholder="Ex. : Relancer Paul 15 min" autocomplete="off" />
            <button class="bouton principal" :disabled="ajoutTache || !nouvelle.texte.trim()" :aria-label="`Ajouter la tâche à ${projet.nom}`"><Plus v-bind="icone" /></button>
          </div>
          <div class="bascule" role="group" aria-label="Quand">
            <button type="button" :class="{ actif: nouvelle.quand === 'dates' }" :aria-pressed="nouvelle.quand === 'dates'" @click="nouvelle.quand = 'dates'">Ce soir</button>
            <button type="button" :class="{ actif: nouvelle.quand === 'semaine' }" :aria-pressed="nouvelle.quand === 'semaine'" @click="nouvelle.quand = 'semaine'">Cette semaine</button>
            <button type="button" :class="{ actif: nouvelle.quand === 'plus_tard' }" :aria-pressed="nouvelle.quand === 'plus_tard'" @click="nouvelle.quand = 'plus_tard'">{{ listes[2].nom }}</button>
          </div>
        </form>
        <p v-if="!ouvertes.length" class="vide">Aucune tâche à faire.</p>
        <ul>
          <li v-for="t in ouvertes" :key="t.id">
            <input type="checkbox" class="coche" :checked="t.faite" :aria-label="`Cocher « ${t.titre} »`" @change="cocher(t)" />
            <span class="corps statique">
              <span class="titre">{{ t.titre }}</span>
              <small v-if="metaTache(t)">{{ metaTache(t) }}</small>
            </span>
          </li>
        </ul>
        <details v-if="faites.length">
          <summary>Faites ({{ faites.length }})</summary>
          <ul>
            <li v-for="t in faites" :key="t.id">
              <input type="checkbox" class="coche" checked :aria-label="`Décocher « ${t.titre} »`" @change="cocher(t)" />
              <span class="corps statique">
                <span class="titre trait-fait">{{ t.titre }}</span>
                <small>{{ metaTache(t) }}</small>
              </span>
            </li>
          </ul>
        </details>
      </section>

      <!-- Bloc-notes -->
      <section class="carte notes" aria-labelledby="titre-notes">
        <div class="titre-ligne">
          <h2 id="titre-notes">Notes</h2>
          <span class="aide" aria-live="polite">{{ notesEtat }}</span>
        </div>
        <label for="notes-projet" class="sr-only">Notes du projet</label>
        <textarea id="notes-projet" v-model="notes" rows="8" maxlength="20000" placeholder="Idées, liens, décisions… Tout ce que tu mettais dans ton bloc-notes." @input="frappe" @blur="enregistrerNotes" />
      </section>
    </template>
  </div>
</template>

<style scoped>
.bandeau p { color: var(--blanc); font-size: 15px; }
.bandeau h1 { display: flex; align-items: center; gap: var(--e3); overflow-wrap: anywhere; }
.retour { display: inline-flex; align-items: center; gap: var(--e1); color: var(--blanc); text-decoration: none; font-weight: 500; width: fit-content; min-height: 44px; }
.retour:hover { text-decoration: underline; }
.bandeau .pastille { width: 14px; height: 14px; outline: 2px solid var(--blanc); }
.pile-relief { display: grid; gap: var(--e4); }
.carte + .carte { margin-top: 0; }
.sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
.pastille { display: inline-block; width: 10px; height: 10px; border-radius: var(--rayon); flex-shrink: 0; }
.pastille.grande { width: 28px; height: 28px; }

.entete { display: flex; align-items: center; justify-content: space-between; gap: var(--e3); flex-wrap: wrap; }
.liens { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: var(--e2) var(--e4); }
.liens a { display: inline-flex; align-items: center; gap: var(--e1); font-weight: 500; min-height: 44px; }

.edition { flex: 1; display: grid; gap: var(--e3); padding: var(--e3) 0; }
.boutons-edition { display: flex; gap: var(--e2); align-items: center; flex-wrap: wrap; }
.boutons-edition .lien-bouton { margin-right: auto; }
fieldset { border: 0; margin: 0; padding: 0; min-width: 0; }
legend { padding: 0; margin-bottom: var(--e1); font-size: 15px; font-weight: 500; }
.edition .ligne { align-items: flex-start; }
.couleurs { display: flex; flex-wrap: wrap; gap: var(--e2); align-items: center; }
.couleurs legend { width: 100%; }
.couleur { position: relative; display: grid; place-items: center; width: 44px; height: 44px; cursor: pointer; border: 2px solid transparent; border-radius: var(--rayon); }
.couleur input { position: absolute; opacity: 0; width: 100%; height: 100%; margin: 0; cursor: pointer; }
.couleur:has(input:checked) { border-color: var(--encre); }
.couleur:has(input:focus-visible) { outline: 2px solid var(--safran); outline-offset: 2px; }
.liens-edition { display: grid; gap: var(--e2); }
.lien-ligne { display: flex; gap: var(--e2); }
.lien-ligne input:first-child { flex: 0 1 35%; }
.lien-ligne input:nth-child(2) { flex: 1; }

.bloc { padding-bottom: var(--e2); display: grid; gap: var(--e3); }
.bloc ol, .bloc ul { list-style: none; margin: 0; padding: 0; }
.bloc li { display: flex; align-items: center; gap: var(--e3); min-height: 52px; border-top: 1px solid var(--lin); flex-wrap: wrap; }
.bloc li .edition { flex-basis: 100%; }
.bloc details summary { cursor: pointer; min-height: 44px; display: flex; align-items: center; color: var(--pierre); font-weight: 500; }
.champ-ajout { display: flex; gap: var(--e2); }
.champ-ajout input { flex: 1; }
.champ-ajout .bouton { flex-shrink: 0; }
.ajout-tache { display: grid; gap: var(--e2); }
.rang { width: 20px; text-align: right; color: var(--pierre); font-variant-numeric: tabular-nums; font-weight: 600; flex-shrink: 0; }
.corps {
  flex: 1; min-width: 0; display: grid; gap: 2px; padding: var(--e3) 0; text-align: left;
  background: none; border: 0; font: inherit; color: var(--encre); cursor: pointer;
}
.corps small { color: var(--pierre); font-size: 13px; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.statique { cursor: default; }
.titre { font-weight: 500; overflow-wrap: anywhere; }
.trait-fait { color: var(--pierre); text-decoration: line-through; }
.bloc li > .corps { flex: 1 1 50%; }
.actions { display: flex; align-items: center; gap: var(--e3); margin-left: auto; padding-bottom: var(--e2); }
@media (min-width: 520px) { .actions { padding-bottom: 0; } }
.statut { width: auto; flex-shrink: 0; min-height: 36px; font-size: 14px; }
.vide { color: var(--pierre); }
.coche { width: 22px; height: 22px; min-height: 0; padding: 0; margin: 11px; flex-shrink: 0; accent-color: var(--sarcelle); }
.icone-bouton {
  width: 44px; height: 44px; display: grid; place-items: center; flex-shrink: 0;
  background: var(--blanc); border: 1px solid var(--lin); border-radius: var(--rayon); color: var(--encre); cursor: pointer;
  transition: border-color var(--duree) ease-out;
}
.icone-bouton:hover:not(:disabled) { border-color: var(--pierre); }
.icone-bouton:disabled { opacity: 0.4; cursor: default; }
.notes { display: grid; gap: var(--e3); }
.notes textarea { min-height: 200px; resize: vertical; }
.erreur.carte { margin: 0; }
</style>
