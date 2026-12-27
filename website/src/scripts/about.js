// MTE About Page — Theme, Chrome, WebGL Shader & Scroll Reveal Controller
import { initAboutShaders } from './about-shader.js';
import {
  STORAGE_THEME,
  initHeaderScroll,
  initLangMenu,
  initSkipIntroLinks,
} from './site-chrome.js';

function getSystemDark() {
  return window.matchMedia('(prefers-color-scheme: dark)').matches;
}

function resolveTheme(pref) {
  if (pref === 'light' || pref === 'dark') return pref;
  return getSystemDark() ? 'dark' : 'light';
}

function initSpecularCards() {
  if (
    !window.matchMedia('(pointer: fine)').matches ||
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  ) {
    return;
  }

  document.querySelectorAll('.has-specular').forEach((card) => {
    card.addEventListener(
      'pointermove',
      (e) => {
        const r = card.getBoundingClientRect();
        card.style.setProperty('--mx', `${(e.clientX - r.left).toFixed(0)}px`);
        card.style.setProperty('--my', `${(e.clientY - r.top).toFixed(0)}px`);
      },
      { passive: true }
    );
  });
}

function initReveals() {
  const targets = Array.from(document.querySelectorAll('[data-reveal]'));
  if (!targets.length) return;

  if (
    window.matchMedia('(prefers-reduced-motion: reduce)').matches ||
    typeof IntersectionObserver !== 'function'
  ) {
    targets.forEach((el) => el.classList.add('is-revealed'));
    return;
  }

  const io = new IntersectionObserver(
    (entries) => {
      entries.forEach((entry) => {
        if (!entry.isIntersecting) return;
        const el = entry.target;
        const delay = Number(el.dataset.revealDelay) || 0;
        if (delay > 0) {
          window.setTimeout(() => el.classList.add('is-revealed'), delay);
        } else {
          el.classList.add('is-revealed');
        }
        io.unobserve(el);
      });
    },
    { threshold: 0.01, rootMargin: '0px 0px 80px 0px' }
  );

  targets.forEach((el) => {
    const r = el.getBoundingClientRect();
    if (r.top < window.innerHeight + 60) {
      el.classList.add('is-revealed');
    } else {
      io.observe(el);
    }
  });
}

function bootstrap() {
  let themePref = 'system';
  try {
    themePref = localStorage.getItem(STORAGE_THEME) || 'system';
  } catch {
    /* ignore */
  }
  if (themePref !== 'light' && themePref !== 'dark' && themePref !== 'system') {
    themePref = 'system';
  }

  let shaderCtl = null;

  function applyTheme(pref, persist = true) {
    themePref = pref;
    const resolved = resolveTheme(pref);
    document.documentElement.dataset.theme = pref;
    document.documentElement.dataset.resolvedTheme = resolved;
    if (persist) {
      try {
        localStorage.setItem(STORAGE_THEME, pref);
      } catch {
        /* ignore */
      }
    }
    document.querySelectorAll('[data-theme-btn]').forEach((btn) => {
      btn.setAttribute('aria-pressed', String(btn.dataset.themeBtn === pref));
    });
    if (shaderCtl) shaderCtl.setTheme(resolved === 'dark');
  }

  applyTheme(themePref, false);
  shaderCtl = initAboutShaders(resolveTheme(themePref) === 'dark');

  document.querySelectorAll('[data-theme-btn]').forEach((btn) => {
    btn.addEventListener('click', () => applyTheme(btn.dataset.themeBtn, true));
  });

  window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
    if (themePref === 'system') applyTheme('system', false);
  });

  initHeaderScroll();
  initLangMenu();
  initSkipIntroLinks();
  initSpecularCards();
  initReveals();
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', bootstrap);
} else {
  bootstrap();
}
