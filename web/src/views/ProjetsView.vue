<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ArrowUp, ArrowDown, GripVertical, ChevronRight } from 'lucide-vue-next'
import { api } from '../api.js'
import { dateCourte } from '../echeances.js'
import { projets, chargerProjets, couleurs, deplacer, aujourdhuiLocal } from '../taches.js'

const router = useRouter()
const icone = { size: 20, 'stroke-width': 1.75, 'aria-hidden': 'true' }
const erreur = ref('')
const charge = ref(false)
const nom = ref('')
const ajout = ref(false)
const reordonner = ref(false)
const annee = new Date().getFullYear()
const jour = aujourdhuiLocal()

onMounted(async () => {
  try {
    await chargerProjets()
  } catch (e) {
    erreur.value = e.message
  } finally {
    charge.value = true
  }
})

const enCours = computed(() => projets.value.filter((p) => p.statut === 'en_cours'))
const autres = computed(() => projets.value.filter((p) => p.statut !== 'en_cours'))

const resume = computed(() => {
  if (!charge.value) return ''
  const n = enCours.value.length
  if (!n) return 'Crée ton premier projet, puis range-les par priorité.'
  return `${n} ${n > 1 ? 'projets' : 'projet'} en cours, du plus important au moins important.`
})

function meta(p) {
  const morceaux = []
  if (p.taches_ouvertes) morceaux.push(`${p.taches_ouvertes} ${p.taches_ouvertes > 1 ? 'tâches' : 'tâche'}`)
  if (p.fonctionnalites_restantes) morceaux.push(`${p.fonctionnalites_restantes} ${p.fonctionnalites_restantes > 1 ? 'fonctionnalités' : 'fonctionnalité'} à faire`)
  if (p.prochaine_tache) {
    morceaux.push(p.prochaine_debut <= jour ? `en cours : ${p.prochaine_tache}` : `prochaine : ${p.prochaine_tache}, ${dateCourte(p.prochaine_debut, annee)}`)
  }
  if (p.statut === 'pause') morceaux.unshift('En pause')
  if (p.statut === 'termine') morceaux.unshift('Terminé')
  return morceaux.join(' · ') || p.description || 'Rien à faire pour l\'instant'
}

const pastille = (p) => ({ background: `var(--projet-${p.couleur})` })

async function ajouter() {
  if (!nom.value.trim()) return
  ajout.value = true
  erreur.value = ''
  try {
    // Une couleur pas encore prise, si possible.
    const prises = new Set(projets.value.map((p) => p.couleur))
    const couleur = (couleurs.find((c) => !prises.has(c.code)) || couleurs[projets.value.length % couleurs.length]).code
    const p = await api.post('/projets', { nom: nom.value, couleur })
    nom.value = ''
    router.push(`/projets/${p.id}`)
  } catch (e) {
    erreur.value = e.message
  } finally {
    ajout.value = false
  }
}

// --- Réordonner : flèches (au doigt) ou glisser-déposer (ordinateur). Chaque déplacement est enregistré. ---
async function ranger(liste) {
  const avant = projets.value
  projets.value = [...liste, ...autres.value]
  erreur.value = ''
  try {
    projets.value = await api.put('/projets/ordre', { ids: projets.value.map((p) => p.id) })
  } catch (e) {
    projets.value = avant
    erreur.value = e.message
  }
}
const bouger = (i, n) => ranger(deplacer(enCours.value, i, n))

const glisse = ref(null)
function deposer(i) {
  if (glisse.value === null || glisse.value === i) return
  const liste = [...enCours.value]
  const [x] = liste.splice(glisse.value, 1)
  liste.splice(i, 0, x)
  glisse.value = null
  ranger(liste)
}
</script>

<template>
  <div class="bandeau">
    <h1>Projets</h1>
    <p>{{ resume }}</p>
  </div>

  <div class="pile-relief">
    <form class="carte ajout" @submit.prevent="ajouter">
      <label for="nouveau-projet" class="sr-only">Nouveau projet</label>
      <div class="champ-ajout">
        <input id="nouveau-projet" v-model="nom" maxlength="60" placeholder="Nouveau projet (ex. : Educari)" autocomplete="off" />
        <button class="bouton principal" :disabled="ajout || !nom.trim()">Créer</button>
      </div>
    </form>

    <p v-if="erreur" class="erreur" role="alert">{{ erreur }}</p>

    <section class="carte liste-projets" aria-labelledby="titre-en-cours">
      <div class="titre-ligne">
        <h2 id="titre-en-cours">Par priorité</h2>
        <button v-if="enCours.length > 1" class="lien-bouton" :aria-pressed="reordonner" @click="reordonner = !reordonner">
          {{ reordonner ? 'Terminé' : 'Réordonner' }}
        </button>
      </div>
      <p v-if="reordonner" class="aide">Monte ou descends chaque projet. Sur ordinateur, tu peux aussi le glisser.</p>
      <p v-if="charge && !enCours.length" class="vide">Aucun projet en cours.</p>
      <ol>
        <li
          v-for="(p, i) in enCours" :key="p.id" :class="{ glisse: glisse === i }"
          :draggable="reordonner" @dragstart="glisse = i" @dragend="glisse = null" @dragover.prevent @drop.prevent="deposer(i)"
        >
          <span class="rang">{{ i + 1 }}</span>
          <span class="pastille" :style="pastille(p)" />
          <template v-if="reordonner">
            <span class="corps statique"><span class="titre">{{ p.nom }}</span></span>
            <button class="icone-bouton" :disabled="i === 0" :aria-label="`Monter « ${p.nom} »`" @click="bouger(i, -1)"><ArrowUp v-bind="icone" /></button>
            <button class="icone-bouton" :disabled="i === enCours.length - 1" :aria-label="`Descendre « ${p.nom} »`" @click="bouger(i, 1)"><ArrowDown v-bind="icone" /></button>
            <GripVertical class="poignee" v-bind="icone" />
          </template>
          <RouterLink v-else class="corps" :to="`/projets/${p.id}`">
            <span class="titre">{{ p.nom }}</span>
            <small>{{ meta(p) }}</small>
          </RouterLink>
          <ChevronRight v-if="!reordonner" class="fleche" v-bind="icone" />
        </li>
      </ol>
    </section>

    <details v-if="autres.length" class="carte liste-projets">
      <summary><h2>En pause et terminés ({{ autres.length }})</h2></summary>
      <ol>
        <li v-for="p in autres" :key="p.id">
          <span class="pastille" :style="pastille(p)" />
          <RouterLink class="corps" :to="`/projets/${p.id}`">
            <span class="titre">{{ p.nom }}</span>
            <small>{{ meta(p) }}</small>
          </RouterLink>
          <ChevronRight class="fleche" v-bind="icone" />
        </li>
      </ol>
    </details>
  </div>
</template>

<style scoped>
.bandeau p { color: var(--blanc); font-size: 15px; }
.pile-relief { display: grid; gap: var(--e4); }
.carte + .carte { margin-top: 0; }
.ajout { display: grid; gap: var(--e3); }
.champ-ajout { display: flex; gap: var(--e2); }
.champ-ajout input { flex: 1; }
.champ-ajout .bouton { flex-shrink: 0; }
.sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }

.liste-projets { padding-bottom: var(--e2); display: grid; gap: var(--e2); }
.liste-projets h2 { margin: 0; }
.liste-projets summary { cursor: pointer; min-height: 44px; display: flex; align-items: center; }
.liste-projets summary h2 { display: inline; }
.liste-projets ol { list-style: none; margin: 0; padding: 0; }
.liste-projets li { display: flex; align-items: center; gap: var(--e3); min-height: 56px; border-top: 1px solid var(--lin); transition: background-color var(--duree) ease-out; }
.liste-projets li.glisse { background: var(--papier); }
.liste-projets li[draggable='true'] { cursor: grab; }
.rang { width: 20px; text-align: right; color: var(--pierre); font-variant-numeric: tabular-nums; font-weight: 600; flex-shrink: 0; }
.pastille { width: 10px; height: 10px; border-radius: var(--rayon); flex-shrink: 0; }
.corps {
  flex: 1; min-width: 0; display: grid; gap: 2px; padding: var(--e3) 0;
  color: var(--encre); text-decoration: none;
}
.corps small { color: var(--pierre); font-size: 13px; }
.titre { font-weight: 500; overflow-wrap: anywhere; }
.fleche { color: var(--pierre); flex-shrink: 0; }
.poignee { color: var(--pierre); flex-shrink: 0; }
.vide { padding: var(--e2) 0 var(--e3); color: var(--pierre); }
.icone-bouton {
  width: 44px; height: 44px; display: grid; place-items: center; flex-shrink: 0;
  background: var(--blanc); border: 1px solid var(--lin); border-radius: var(--rayon); color: var(--encre); cursor: pointer;
  transition: border-color var(--duree) ease-out;
}
.icone-bouton:hover:not(:disabled) { border-color: var(--pierre); }
.icone-bouton:disabled { opacity: 0.4; cursor: default; }
@media (hover: none) { .poignee { display: none; } }
</style>
