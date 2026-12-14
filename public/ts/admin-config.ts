// Admin configuration page: OAuth provider tabs, provider enable dots and the
// section shortcut navs. Initialized from main.ts so it runs on full loads and
// after hx-boost swaps (an external module is evaluated only once per
// document, unlike an inline script whose nonce would not match the document's
// original CSP after a boosted navigation).

const markSection = (id: string): void => {
    document.querySelectorAll<HTMLElement>('[data-section-link]').forEach((link) => {
        const active = link.dataset.sectionLink === id;
        link.classList.toggle('bg-accent', active);
        link.classList.toggle('text-foreground', active);
        link.classList.toggle('text-muted-foreground', !active);
        if (active) {
            link.setAttribute('aria-current', 'location');
        } else {
            link.removeAttribute('aria-current');
        }
    });
};

// Track initialized forms by object identity instead of a DOM data marker:
// htmx history snapshots preserve data attributes (but not JS listeners),
// while restored snapshots create fresh DOM elements and therefore initialize
// again, and a bfcache/duplicate init on the live DOM remains idempotent.
const initializedForms = new WeakSet<HTMLFormElement>();

export const initAdminConfig = (root: ParentNode = document): void => {
    const form = root.querySelector<HTMLFormElement>('form[action$="/admin/settings"]');
    if (!form || initializedForms.has(form)) return;
    initializedForms.add(form);

    const tabs = Array.from(document.querySelectorAll<HTMLElement>('[data-oauth-tab]'));
    const panels = Array.from(document.querySelectorAll<HTMLElement>('[data-oauth-panel]'));

    tabs.forEach((tab) => {
        tab.addEventListener('click', () => {
            tabs.forEach((other) => {
                const active = other === tab;
                other.setAttribute('aria-selected', active ? 'true' : 'false');
                other.classList.toggle('border-primary', active);
                other.classList.toggle('text-foreground', active);
                other.classList.toggle('border-transparent', !active);
                other.classList.toggle('text-muted-foreground', !active);
            });
            panels.forEach((panel) => {
                panel.classList.toggle('hidden', panel.dataset.oauthPanel !== tab.dataset.oauthTab);
            });
        });
    });

    // The tab bar shows a green dot while a provider is switched on.
    form.addEventListener('change', (event) => {
        const target = event.target as Element | null;
        const toggle = target?.closest<HTMLInputElement>('[data-oauth-toggle]');
        if (!toggle) return;
        const dot = form.querySelector<HTMLElement>(`[data-oauth-dot="${toggle.dataset.oauthToggle}"]`);
        if (dot) dot.classList.toggle('hidden', !toggle.checked);
    });

    // Keep both section shortcut navs in step with the visible section.
    const linksBySection = new Map<string, HTMLElement[]>();
    document.querySelectorAll<HTMLElement>('[data-section-link]').forEach((link) => {
        const id = link.dataset.sectionLink;
        if (!id) return;
        const links = linksBySection.get(id) ?? [];
        links.push(link);
        linksBySection.set(id, links);
        link.addEventListener('click', () => markSection(id));
    });

    const sections = Array.from(document.querySelectorAll<HTMLElement>('section[id]'))
        .filter((section) => linksBySection.has(section.id));
    if (!sections.length) return;

    const observer = new IntersectionObserver((entries) => {
        const visible = entries
            .filter((entry) => entry.isIntersecting)
            .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
        if (visible[0]) markSection(visible[0].target.id);
    }, {
        rootMargin: `${window.innerWidth >= 1280 ? -88 : -120}px 0px -55% 0px`,
        threshold: 0,
    });
    sections.forEach((section) => observer.observe(section));
    markSection(sections[0].id);
};
