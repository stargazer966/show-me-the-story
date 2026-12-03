import { writable } from 'svelte/store';

export const currentPage = writable(window.location.hash.slice(1) || 'outline');

window.addEventListener('hashchange', () => {
  currentPage.set(window.location.hash.slice(1) || 'outline');
});

export function navigate(page) {
  window.location.hash = '#' + page;
}

const LAST_PAGE_PREFIX = 'showmethestory.lastPage:';

export function rememberPage(project, page) {
  if (!project || !page) return;
  try {
    localStorage.setItem(LAST_PAGE_PREFIX + project, page);
  } catch {}
}

export function landingPage(project, progress) {
  if (project) {
    try {
      const saved = localStorage.getItem(LAST_PAGE_PREFIX + project);
      if (saved) return saved;
    } catch {}
  }
  const hasOutlines = (progress?.chapters || []).some(c => !c.inherited && c.outline?.trim());
  return hasOutlines ? 'writing' : 'outline';
}
