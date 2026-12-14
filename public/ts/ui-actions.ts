// Declarative page interactions previously written as hyperscript attributes.
// Hyperscript compiles expressions with the Function constructor, which a
// strict Content-Security-Policy (no 'unsafe-eval') blocks. These delegated DOM
// listeners provide the same small behaviours without eval and survive
// hx-boost swaps because the listeners live on `document`.

function copySourceText(button: HTMLElement): string {
    const literal = button.dataset.copyText;
    if (literal !== undefined) return literal;

    const selector = button.dataset.copySibling;
    if (!selector) return '';
    const sibling = button.previousElementSibling;
    const source = sibling?.matches(selector) ? sibling : sibling?.querySelector(selector);
    if (source instanceof HTMLInputElement || source instanceof HTMLTextAreaElement) {
        return source.value;
    }
    return source?.textContent ?? '';
}

function flashCopied(button: HTMLElement): void {
    if (button.classList.contains('copy-btn')) {
        button.dataset.copied = 'true';
        window.setTimeout(() => delete button.dataset.copied, 1200);
        return;
    }
    if (button.dataset.copiedLabel) {
        const original = button.textContent ?? '';
        button.textContent = button.dataset.copiedLabel;
        window.setTimeout(() => {
            button.textContent = original;
        }, 1500);
        return;
    }
    button.classList.add('text-primary');
    window.setTimeout(() => button.classList.remove('text-primary'), 1000);
}

document.addEventListener('click', (event) => {
    if (!(event.target instanceof Element)) return;

    // Copy buttons: copy a literal string, or the value/text of the previous
    // sibling element selected by data-copy-sibling.
    const copyButton = event.target.closest<HTMLElement>('[data-copy-sibling], [data-copy-text]');
    if (copyButton) {
        const text = copySourceText(copyButton);
        void navigator.clipboard.writeText(text).then(
            () => flashCopied(copyButton),
            (error) => console.error('Could not copy: ', error),
        );
        return;
    }

    // Buttons that toggle the `hidden` class on one or more elements.
    const toggle = event.target.closest<HTMLElement>('[data-toggle-hidden]');
    if (toggle) {
        (toggle.dataset.toggleHidden ?? '').split(',').forEach((selector) => {
            const trimmed = selector.trim();
            if (!trimmed) return;
            document.querySelectorAll(trimmed).forEach((el) => el.classList.toggle('hidden'));
        });
        return;
    }

    // Visibility options of the create form.
    const visibility = event.target.closest<HTMLElement>('[data-gist-visibility-option]');
    if (visibility) {
        const value = visibility.dataset.private;
        const label = visibility.dataset.label;
        const input = document.getElementById('gist-visibility');
        const button = document.getElementById('create-btn');
        if (value !== undefined && input instanceof HTMLInputElement) input.value = value;
        if (label && button) button.textContent = label;
    }
});

// Confirm destructive form submissions. The attribute lives on the submit
// button (or on the form); only the button that actually submitted the form is
// consulted, so a neighbouring non-destructive submit button in the same form
// (for example "regenerate recovery codes" next to "disable TOTP") does not
// inherit the confirmation. Capture runs before htmx's own submit handler.
document.addEventListener('submit', (event) => {
    const form = event.target;
    if (!(form instanceof HTMLFormElement)) return;
    const submitter = event instanceof SubmitEvent ? event.submitter : null;
    let message: string | null = null;
    if (submitter instanceof HTMLElement && submitter.hasAttribute('data-confirm')) {
        message = submitter.getAttribute('data-confirm');
    } else if (form.hasAttribute('data-confirm')) {
        message = form.getAttribute('data-confirm');
    }
    if (message && !window.confirm(message)) {
        event.preventDefault();
        event.stopImmediatePropagation();
    }
}, true);

// The "custom" expiry option reveals the datetime field.
document.addEventListener('change', (event) => {
    const target = event.target;
    if (target instanceof HTMLSelectElement && target.id === 'expire') {
        document.getElementById('expire_at')?.classList.toggle('hidden', target.value !== 'custom');
    }
});
