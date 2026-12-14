// Style settings page: live preview of the color inputs and dropping the
// quick light/dark override when the account preference is saved. Initialized
// from main.ts on full loads and after hx-boost swaps.

// Keyed by form identity for the same reason as admin-config: htmx history
// snapshots keep data markers but lose the listeners registered on the old
// nodes, whereas a restored snapshot provides fresh elements to initialize.
const initializedForms = new WeakSet<HTMLFormElement>();

export const initSettingsStyle = (root: ParentNode = document): void => {
    const form = root.querySelector<HTMLFormElement>('form[action$="/settings/style"]');
    if (!form || initializedForms.has(form)) return;
    initializedForms.add(form);

    form.querySelectorAll<HTMLInputElement>('input[type="color"]').forEach((input) => {
        const output = input.parentElement?.querySelector<HTMLElement>('[data-color-value]');
        if (!output) return;
        const sync = () => {
            output.textContent = input.value.toUpperCase();
        };
        input.addEventListener('input', sync);
        sync();
    });

    form.addEventListener('submit', () => {
        localStorage.removeItem('theme');
    });
};
