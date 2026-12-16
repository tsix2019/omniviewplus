<script setup lang="ts">
import { computed, ref } from 'vue'
import { useData, withBase } from 'vitepress'
import { VPLink } from 'vitepress/theme'
import meta from '../../../meta.json'
import { themeStrings } from '../i18n'

interface Action { text: string; link: string }
interface Step { label: string; code: string }
interface Item { title: string; details: string }
interface Shot { src: string; alt: string; caption: string }
// notice: an optional banner under the hero text, e.g. the machine-translation
// notice of the Japanese home page; its link opens in a new tab.
interface Notice { text: string; linkText: string; link: string }
interface HomeData {
  hero: { name: string; tagline: string; text: string; primary: Action; githubText: string; notice?: Notice }
  install: { title: string; steps: Step[]; note: string }
  features: { title: string; items: Item[] }
  platforms: { title: string; items: Item[]; note: string; overview?: Action }
  screenshots: { title: string; note: string; items: Shot[] }
  scope: { title: string; items: string[]; roadmapText: string }
}

const { frontmatter, lang } = useData()
const home = computed(() => frontmatter.value.ovp as HomeData)
const t = computed(() => themeStrings(lang.value))
const roadmapUrl = `${meta.repoUrl}/blob/main/docs/ROADMAP.md`

const copiedIndex = ref(-1)
async function copy(code: string, index: number) {
  try {
    await navigator.clipboard.writeText(code)
    copiedIndex.value = index
    setTimeout(() => {
      if (copiedIndex.value === index) copiedIndex.value = -1
    }, 2000)
  } catch {
    // Clipboard access can be denied (insecure context); the command stays selectable.
  }
}
</script>

<template>
  <div class="ovp-home">
    <div class="ovp-backdrop" aria-hidden="true" />

    <section class="ovp-hero">
      <img class="ovp-hero__logo" :src="withBase('/logo.svg')" alt="" width="88" height="88" />
      <h1 class="ovp-hero__name">{{ home.hero.name }}</h1>
      <p class="ovp-hero__tagline">{{ home.hero.tagline }}</p>
      <p class="ovp-hero__text">{{ home.hero.text }}</p>
      <p v-if="home.hero.notice" class="ovp-hero__notice" role="note">
        {{ home.hero.notice.text }}
        <a :href="home.hero.notice.link" target="_blank" rel="noreferrer">{{ home.hero.notice.linkText }}</a>
      </p>
      <div class="ovp-hero__actions">
        <VPLink class="ovp-button ovp-button--primary" :href="home.hero.primary.link" no-icon>
          {{ home.hero.primary.text }}
        </VPLink>
        <VPLink class="ovp-button" :href="meta.repoUrl" no-icon>{{ home.hero.githubText }}</VPLink>
      </div>
    </section>

    <section class="ovp-section" aria-labelledby="ovp-install">
      <h2 id="ovp-install">{{ home.install.title }}</h2>
      <div class="ovp-glass ovp-install">
        <div v-for="(step, i) in home.install.steps" :key="step.label" class="ovp-install__step">
          <p class="ovp-install__label">{{ step.label }}</p>
          <div class="ovp-install__code">
            <pre><code>{{ step.code }}</code></pre>
            <button type="button" class="ovp-copy" @click="copy(step.code, i)">
              {{ copiedIndex === i ? t.copied : t.copy }}
            </button>
          </div>
        </div>
        <p class="ovp-note">{{ home.install.note }}</p>
      </div>
    </section>

    <section class="ovp-section" aria-labelledby="ovp-features">
      <h2 id="ovp-features">{{ home.features.title }}</h2>
      <ul class="ovp-grid">
        <li v-for="item in home.features.items" :key="item.title" class="ovp-glass ovp-card">
          <h3>{{ item.title }}</h3>
          <p>{{ item.details }}</p>
        </li>
      </ul>
    </section>

    <section class="ovp-section" aria-labelledby="ovp-screenshots">
      <h2 id="ovp-screenshots">{{ home.screenshots.title }}</h2>
      <ul class="ovp-grid ovp-grid--shots">
        <li v-for="shot in home.screenshots.items" :key="shot.src" class="ovp-glass ovp-shot">
          <img :src="withBase(shot.src)" :alt="shot.alt" width="960" height="600" loading="lazy" />
          <p>{{ shot.caption }}</p>
        </li>
      </ul>
      <p class="ovp-note">{{ home.screenshots.note }}</p>
    </section>

    <section class="ovp-section" aria-labelledby="ovp-platforms">
      <h2 id="ovp-platforms">{{ home.platforms.title }}</h2>
      <ul class="ovp-grid">
        <li v-for="item in home.platforms.items" :key="item.title" class="ovp-glass ovp-card">
          <h3>{{ item.title }}</h3>
          <p>{{ item.details }}</p>
        </li>
      </ul>
      <p class="ovp-note">{{ home.platforms.note }}</p>
      <p v-if="home.platforms.overview" class="ovp-note">
        <VPLink :href="home.platforms.overview.link">{{ home.platforms.overview.text }}</VPLink>
      </p>
    </section>

    <section class="ovp-section" aria-labelledby="ovp-scope">
      <h2 id="ovp-scope">{{ home.scope.title }}</h2>
      <div class="ovp-glass ovp-card">
        <ul class="ovp-list">
          <li v-for="line in home.scope.items" :key="line">{{ line }}</li>
        </ul>
        <p><a :href="roadmapUrl" target="_blank" rel="noreferrer">{{ home.scope.roadmapText }}</a></p>
      </div>
    </section>
  </div>
</template>
