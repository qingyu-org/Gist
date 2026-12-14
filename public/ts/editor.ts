import {EditorView, gutter, keymap, lineNumbers} from "@codemirror/view";
import {Compartment, EditorState, Facet, Line, Prec, SelectionRange} from "@codemirror/state";
import {defaultKeymap, indentLess, toggleLineComment} from "@codemirror/commands";
import {HighlightStyle, LanguageDescription, syntaxHighlighting} from "@codemirror/language";
import {languages} from "@codemirror/language-data";
import {tags} from "@lezer/highlight";

// The latest initEditorPage's draft flusher, if any. Registered once at module
// scope so repeated hx-boost initializations cannot pile up global listeners.
let flushActiveDraft: (() => void) | null = null;
window.addEventListener("pagehide", () => flushActiveDraft?.());
document.addEventListener("htmx:beforeSwap", () => flushActiveDraft?.());

function initEditorPage() {
    let editorsParentdom = document.getElementById("editors");
    // Not on an editor page, or already initialized for this DOM.
    if (!editorsParentdom || editorsParentdom.dataset.editorReady) {
        if (!editorsParentdom) flushActiveDraft = null;
        return;
    }
    editorsParentdom.dataset.editorReady = "1";

    // Clear any editors rendered into a restored hx-boost history snapshot so we
    // rebuild fresh CodeMirror instances instead of stacking on dead DOM.
    editorsParentdom.querySelectorAll(".cm-editor").forEach((el) => el.remove());

    EditorView.theme({}, {dark: true});

    let editorsjs: EditorView[] = [];
    let editorHighlightCompartments: {editor: EditorView, conf: Compartment}[] = [];
    let allEditorsdom = editorsParentdom.querySelectorAll(":scope > .editor");
    const editorByDom = new WeakMap<HTMLElement, EditorView>();
    let scheduleDraftSave: () => void = () => {};

    // Dropping a file on an editor row fills its filename input. Only file
    // drags are intercepted so dragging text inside CodeMirror keeps working.
    const hasDraggedFiles = (event: DragEvent) =>
        Array.from(event.dataTransfer?.types ?? []).includes("Files");
    const bindEditorDrop = (dom: HTMLElement) => {
        dom.addEventListener("dragover", (event) => {
            if (hasDraggedFiles(event)) event.preventDefault();
        });
        dom.addEventListener("drop", (event) => {
            if (!hasDraggedFiles(event)) return;
            const file = event.dataTransfer?.files?.[0];
            if (!file) return;
            event.preventDefault();
            const filename = dom.querySelector<HTMLInputElement>(".form-filename");
            if (filename) filename.value = file.name;
        });
    };

    const txtFacet = Facet.define<string>({
        combine(values) {
            return values;
        },
    });

    let indentSize = new Compartment(),
        wrapMode = new Compartment(),
        indentType = new Compartment();

    // Catppuccin Macchiato (dark)
    const macchiatoHighlight = HighlightStyle.define([
        {tag: tags.keyword, color: "#c6a0f6"},
        {tag: [tags.definitionKeyword, tags.moduleKeyword], color: "#c6a0f6"},
        {tag: tags.string, color: "#a6da95"},
        {tag: [tags.number, tags.integer, tags.float], color: "#f5a97f"},
        {tag: [tags.comment, tags.lineComment, tags.blockComment, tags.docComment], color: "#6e738d", fontStyle: "italic"},
        {tag: [tags.function(tags.variableName), tags.function(tags.propertyName)], color: "#8aadf4"},
        {tag: [tags.typeName, tags.className], color: "#eed49f"},
        {tag: tags.variableName, color: "#cad3f5"},
        {tag: tags.definition(tags.variableName), color: "#8aadf4"},
        {tag: tags.operator, color: "#91d7e3"},
        {tag: tags.punctuation, color: "#cad3f5"},
        {tag: tags.propertyName, color: "#8aadf4"},
        {tag: [tags.bool, tags.null], color: "#f5a97f"},
        {tag: tags.self, color: "#ed8796"},
        {tag: tags.attributeName, color: "#8aadf4"},
        {tag: tags.attributeValue, color: "#a6da95"},
        {tag: tags.tagName, color: "#c6a0f6"},
        {tag: tags.namespace, color: "#f5a97f"},
        {tag: tags.regexp, color: "#8bd5ca"},
        {tag: tags.escape, color: "#8aadf4"},
    ]);

    // Catppuccin Latte (light)
    const latteHighlight = HighlightStyle.define([
        {tag: tags.keyword, color: "#8839ef"},
        {tag: [tags.definitionKeyword, tags.moduleKeyword], color: "#8839ef"},
        {tag: tags.string, color: "#40a02b"},
        {tag: [tags.number, tags.integer, tags.float], color: "#fe640b"},
        {tag: [tags.comment, tags.lineComment, tags.blockComment, tags.docComment], color: "#9ca0b0", fontStyle: "italic"},
        {tag: [tags.function(tags.variableName), tags.function(tags.propertyName)], color: "#1e66f5"},
        {tag: [tags.typeName, tags.className], color: "#df8e1d"},
        {tag: tags.variableName, color: "#4c4f69"},
        {tag: tags.definition(tags.variableName), color: "#1e66f5"},
        {tag: tags.operator, color: "#179299"},
        {tag: tags.punctuation, color: "#4c4f69"},
        {tag: tags.propertyName, color: "#1e66f5"},
        {tag: [tags.bool, tags.null], color: "#fe640b"},
        {tag: tags.self, color: "#d20f39"},
        {tag: tags.attributeName, color: "#1e66f5"},
        {tag: tags.attributeValue, color: "#40a02b"},
        {tag: tags.tagName, color: "#8839ef"},
        {tag: tags.namespace, color: "#fe640b"},
        {tag: tags.regexp, color: "#179299"},
        {tag: tags.escape, color: "#1e66f5"},
    ]);

    const isDark = () => document.documentElement.classList.contains("dark");
    const currentHighlight = () => syntaxHighlighting(isDark() ? macchiatoHighlight : latteHighlight);

    const newEditor = (dom: HTMLElement, value: string = ""): EditorView => {
        const languageConf = new Compartment();
        const highlightConf = new Compartment();
        bindEditorDrop(dom);

        let editor = new EditorView({
            doc: value,
            parent: dom,
            extensions: [
                lineNumbers(),
                gutter({class: "cm-mygutter"}),
                keymap.of([
                    {key: "Tab", run: customIndentMore, shift: indentLess},
                    {key: "Mod-/", run: toggleLineComment},
                    ...defaultKeymap,
                ]),
                indentSize.of(EditorState.tabSize.of(2)),
                wrapMode.of([]),
                indentType.of(txtFacet.of("space")),
                languageConf.of([]),
                highlightConf.of(currentHighlight()),
                EditorView.updateListener.of((update) => {
                    if (update.docChanged) scheduleDraftSave();
                }),
                // Fallback comment token (#) so Mod-/ works on plain text /
                // config files; an actual language takes precedence over this.
                Prec.lowest(EditorState.languageData.of(() => [{commentTokens: {line: "#"}}])),
            ],
        });
        editorByDom.set(dom, editor);

        // CodeMirror is mounted; drop the loading spinner.
        dom.querySelector(".editor-loading")?.remove();

        let mdpreview = dom.querySelector(".md-preview") as HTMLElement;

        let formfilename = dom.querySelector<HTMLInputElement>(".form-filename");

        const applyLanguage = (filename: string) => {
            const desc = LanguageDescription.matchFilename(languages, filename);
            if (desc) {
                desc.load().then(lang => {
                    editor.dispatch({effects: languageConf.reconfigure(lang)});
                });
            } else {
                editor.dispatch({effects: languageConf.reconfigure([])});
            }
        };

        // check if file ends with .md on pageload
        if (formfilename!.value.endsWith(".md")) {
            mdpreview!.classList.remove("hidden");
        } else {
            mdpreview!.classList.add("hidden");
        }

        // apply language highlight on pageload
        applyLanguage(formfilename!.value);

        // event if the filename ends with .md; trigger event
        formfilename!.onkeyup = (e) => {
            let filename = (e.target as HTMLInputElement).value;
            if (filename.endsWith(".md")) {
                mdpreview!.classList.remove("hidden");
            } else {
                mdpreview!.classList.add("hidden");
            }
            applyLanguage(filename);
        };

        // @ts-ignore
        const baseUrl = window.qingyugist_base_url || '';
        let previewShown = false;
        mdpreview.onclick = () => {
            previewShown = !previewShown;
            let divpreview = dom.querySelector("div.preview") as HTMLElement;
            let cmeditor = dom.querySelector(".cm-editor") as HTMLElement;

            if (!previewShown) {
                divpreview!.classList.add("hidden");
                cmeditor!.classList.remove("hidden-important");
                return;
            } else {
                const formData = new FormData();
                formData.append('content', editor.state.doc.toString());
                let csrf = document.querySelector<HTMLInputElement>('form#create input[name="_csrf"]').value
                fetch(`${baseUrl}/preview`, {
                    method: 'POST',
                    credentials: 'same-origin',
                    body: formData,
                    headers: {
                        'X-CSRF-Token': csrf
                    }
                }).then(r => r.text()).then(r => {
                    let divpreview = dom.querySelector("div.preview") as HTMLElement;
                    divpreview!.innerHTML = r;
                    divpreview!.classList.remove("hidden");
                    cmeditor!.classList.add("hidden-important");
                })
            }
        }

        dom.querySelector<HTMLInputElement>(".editor-indent-type")!.onchange = (e) => {
            let newTabType = (e.target as HTMLInputElement).value;
            setIndentType(editor, !["tab", "space"].includes(newTabType) ? "space" : newTabType);
        };

        dom.querySelector<HTMLInputElement>(".editor-indent-size")!.onchange = (e) => {
            let newTabSize = parseInt((e.target as HTMLInputElement).value);
            setIndentSize(editor, ![2, 4, 8].includes(newTabSize) ? 2 : newTabSize);
        };

        dom.querySelector<HTMLInputElement>(".editor-wrap-mode")!.onchange = (e) => {
            let newWrapMode = (e.target as HTMLInputElement).value;
            setLineWrapping(editor, newWrapMode === "soft");
        };

        // drop-to-set-filename is handled by hyperscript on the .editor element.

        // remove editor on delete
        let deleteBtns = dom.querySelector<HTMLButtonElement>("button.delete-file");
        if (deleteBtns !== null) {
            deleteBtns.onclick = () => {
                if (!confirm("Are you sure you want to delete this file?")) return;
                // For both text and binary files, just remove from DOM
                if (!dom.hasAttribute('data-binary-original-name')) {
                    // Only remove from editors array for text files
                    editorsjs.splice(editorsjs.indexOf(editor), 1);
                    const hIdx = editorHighlightCompartments.findIndex(e => e.editor === editor);
                    if (hIdx !== -1) editorHighlightCompartments.splice(hIdx, 1);
                }
                dom.remove();
                scheduleDraftSave();
            };
        }

        editor.dom.addEventListener("input", function inputConfirmLeave() {
            if (!editor.inView) return; // skip events outside the viewport

            editor.dom.removeEventListener("input", inputConfirmLeave);
            window.onbeforeunload = () => {
                return "Are you sure you want to quit?";
            };
        });

        editorHighlightCompartments.push({editor, conf: highlightConf});

        return editor;
    };

    function getIndentation(state: EditorState): string {
        // @ts-ignore
        if (indentType.get(state).value === "tab") {
            return "\t";
        }
        // @ts-ignore
        return " ".repeat(indentSize.get(state).value);
    }

    function customIndentMore({state, dispatch,}: { state: EditorState; dispatch: (value: any) => void; }): boolean {
        let indentation = getIndentation(state);
        dispatch({
            ...state.update(changeBySelectedLine(state, (line, changes) => {
                changes.push({from: state.selection.ranges[0].from, insert: indentation,});
            })),
            selection: {
                anchor: state.selection.ranges[0].from + indentation.length,
                head: state.selection.ranges[0].from + indentation.length,
            },
        });
        return true;
    }

    function changeBySelectedLine(state: EditorState, f: (line: Line, changes: any[]) => void): any {
        let atLine = -1;
        return state.changeByRange((range) => {
            let changes: any[] = [];
            for (let line = state.doc.lineAt(range.from); ;) {
                if (line.number > atLine) {
                    f(line, changes);
                    atLine = line.number;
                }
                if (range.to <= line.to) break;
                line = state.doc.lineAt(line.number + 1);
            }
            let changeSet = state.changes(changes);
            return {
                changes,
                // @ts-ignore
                range: new SelectionRange(changeSet.mapPos(range.anchor, 1), changeSet.mapPos(range.head, 1)),
            };
        });
    }

    function setIndentType(view: EditorView, type: string): void {
        view.dispatch({effects: indentType.reconfigure(txtFacet.of(type))});
    }

    function setIndentSize(view: EditorView, size: number): void {
        view.dispatch({effects: indentSize.reconfigure(EditorState.tabSize.of(size))});
    }

    function setLineWrapping(view: EditorView, enable: boolean): void {
        view.dispatch({
            effects: wrapMode.reconfigure(enable ? EditorView.lineWrapping : []),
        });
    }

    let arr = Array.from(allEditorsdom);
    arr.forEach((el: HTMLElement) => {
        // in case we edit the gist contents
        let formFileContent =el.querySelector<HTMLInputElement>(".form-filecontent")
        if (formFileContent !== null) {
            let currEditor = newEditor(el, el.querySelector<HTMLInputElement>(".form-filecontent")!.value);
            editorsjs.push(currEditor);
        } else if (el.hasAttribute('data-binary-original-name')) {
            // For binary files, just set up the drop zone and the delete button
            bindEditorDrop(el);
            let deleteBtn = el.querySelector<HTMLButtonElement>("button.delete-file");
            if (deleteBtn) {
                deleteBtn.onclick = () => {
                    if (!confirm("Are you sure you want to delete this file?")) return;
                    el.remove();
                    scheduleDraftSave();
                };
            }
        }
    });

    // Draft autosave. The form keeps a copy of its text fields and text files
    // in localStorage, scoped per form (user for new gists, gist id for edits),
    // so a reload or accidental navigation does not throw away unsaved work.
    // Binary rows and uploads are not part of the draft; their filenames still
    // live in the DOM and are submitted as before.
    const form = document.querySelector<HTMLFormElement>("form#create");
    const draftKey = form?.dataset.draftKey ?? "";
    const DRAFT_TTL_MS = 7 * 24 * 60 * 60 * 1000;
    const MAX_DRAFT_CHARS = 1_000_000;
    const DRAFT_VISIBILITIES = ["0", "1", "2"];
    const DRAFT_EXPIRIES = ["never", "1hour", "12hours", "1day", "7days", "15days", "custom"];
    const DRAFT_EXPIRE_AT = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/;
    type DraftFile = { name: string; content: string };
    type StoredDraft = {
        savedAt: number;
        title: string;
        description: string;
        topics: string;
        url: string;
        visibility: string;
        expire: string;
        expireAt: string;
        files: DraftFile[];
    };
    let draftTimer: number | undefined;
    let submitted = false;
    // While a stored draft is offered in the banner, autosave stays paused:
    // otherwise a focusout or pagehide from the untouched form would overwrite
    // the pending draft before the user chooses restore or discard.
    let draftDecisionPending = false;

    const readField = (id: string): string => {
        const el = document.getElementById(id) as HTMLInputElement | HTMLTextAreaElement | null;
        return el?.value ?? "";
    };
    const writeField = (id: string, value: string): void => {
        const el = document.getElementById(id) as HTMLInputElement | HTMLTextAreaElement | null;
        if (el) el.value = value;
    };
    const readVisibility = (): string => readField("gist-visibility") || "0";
    const readExpire = (): string => readField("expire") || "never";
    const collectDraft = (): StoredDraft => ({
        savedAt: Date.now(),
        title: readField("title"),
        description: readField("description"),
        topics: readField("topics"),
        url: readField("url"),
        visibility: readVisibility(),
        expire: readExpire(),
        expireAt: readField("expire_at"),
        files: Array.from(editorsParentdom.querySelectorAll<HTMLElement>(":scope > .editor"))
            .map((dom) => {
                const editor = editorByDom.get(dom);
                if (!editor) return null;
                return {
                    name: dom.querySelector<HTMLInputElement>(".form-filename")?.value ?? "",
                    content: editor.state.doc.toString(),
                };
            })
            .filter((file): file is DraftFile => file !== null),
    });
    const sameDraftContent = (a: StoredDraft, b: StoredDraft): boolean =>
        a.title === b.title && a.description === b.description && a.topics === b.topics &&
        a.url === b.url && a.visibility === b.visibility && a.expire === b.expire &&
        a.expireAt === b.expireAt && JSON.stringify(a.files) === JSON.stringify(b.files);

    const saveDraft = (): void => {
        if (!draftKey || submitted || draftDecisionPending) return;
        try {
            const draft = collectDraft();
            const empty = !draft.title && !draft.description && !draft.topics && !draft.url &&
                draft.visibility === "0" && draft.expire === "never" && !draft.expireAt &&
                draft.files.every((file) => !file.name && !file.content);
            if (empty) {
                window.localStorage.removeItem(draftKey);
                return;
            }
            const serialized = JSON.stringify(draft);
            if (serialized.length > MAX_DRAFT_CHARS) return;
            window.localStorage.setItem(draftKey, serialized);
        } catch (error) {
            console.warn("Could not save draft:", error);
        }
    };
    scheduleDraftSave = () => {
        window.clearTimeout(draftTimer);
        if (draftDecisionPending) return;
        draftTimer = window.setTimeout(saveDraft, 600);
    };
    flushActiveDraft = () => {
        window.clearTimeout(draftTimer);
        saveDraft();
    };

    // parseDraft validates the stored value defensively: localStorage can be
    // edited by the user or another script, so every field is type-checked and
    // bounded, and the content is only ever assigned through .value/textContent.
    const parseDraft = (raw: string): StoredDraft | null => {
        try {
            const parsed: unknown = JSON.parse(raw);
            if (!parsed || typeof parsed !== "object") return null;
            const data = parsed as Record<string, unknown>;
            const savedAt = typeof data.savedAt === "number" ? data.savedAt : 0;
            if (!savedAt || Date.now() - savedAt > DRAFT_TTL_MS) return null;
            const text = (value: unknown) => typeof value === "string" ? value : "";
            const files = Array.isArray(data.files)
                ? data.files
                    .slice(0, 200)
                    .filter((file): file is Record<string, unknown> =>
                        !!file && typeof file === "object")
                    .map((file) => ({
                        name: text(file.name).slice(0, 255),
                        content: text(file.content),
                    }))
                : [];
            const visibility = text(data.visibility);
            const expire = text(data.expire);
            const expireAt = text(data.expireAt);
            return {
                savedAt,
                title: text(data.title),
                description: text(data.description),
                topics: text(data.topics),
                url: text(data.url),
                visibility: DRAFT_VISIBILITIES.includes(visibility) ? visibility : "0",
                expire: DRAFT_EXPIRIES.includes(expire) ? expire : "never",
                expireAt: DRAFT_EXPIRE_AT.test(expireAt) ? expireAt : "",
                files,
            };
        } catch {
            return null;
        }
    };

    const applyDraftOptions = (draft: StoredDraft): void => {
        const visibilityInput = document.getElementById("gist-visibility") as HTMLInputElement | null;
        if (visibilityInput) {
            visibilityInput.value = draft.visibility;
            const option = form?.querySelector<HTMLElement>(
                `[data-gist-visibility-option][data-private="${draft.visibility}"]`,
            );
            const label = option?.dataset.label;
            const button = document.getElementById("create-btn");
            if (label && button) button.textContent = label;
        }
        const expireSelect = document.getElementById("expire") as HTMLSelectElement | null;
        if (expireSelect) {
            expireSelect.value = draft.expire;
            const expireAt = document.getElementById("expire_at") as HTMLInputElement | null;
            if (expireAt) {
                expireAt.value = draft.expireAt;
                expireAt.classList.toggle("hidden", draft.expire !== "custom");
            }
            // Programmatic .value does not fire change, so the enhanced select
            // (og-select) and the expiry field listener would keep showing the
            // previous option. Notify them after the fields are in place.
            expireSelect.dispatchEvent(new Event("change", { bubbles: true }));
        }
    };

    const addTextEditor = (filename: string, content: string): void => {
        const template = document.getElementById("editor-template");
        if (!template?.firstElementChild) return;
        const dom = template.firstElementChild.cloneNode(true) as HTMLElement;
        const nameInput = dom.querySelector<HTMLInputElement>(".form-filename");
        if (nameInput) nameInput.value = filename;
        editorsjs.push(newEditor(dom, content));
        editorsParentdom.append(dom);
    };

    const replaceTextEditors = (files: DraftFile[]): void => {
        Array.from(editorsParentdom.querySelectorAll<HTMLElement>(":scope > .editor")).forEach((dom) => {
            if (dom.hasAttribute("data-binary-original-name")) return;
            const editor = editorByDom.get(dom);
            if (editor) {
                const index = editorsjs.indexOf(editor);
                if (index !== -1) editorsjs.splice(index, 1);
                const hIndex = editorHighlightCompartments.findIndex((entry) => entry.editor === editor);
                if (hIndex !== -1) editorHighlightCompartments.splice(hIndex, 1);
            }
            dom.remove();
        });
        const list = files.length > 0 ? files : [{name: "", content: ""}];
        list.forEach((file) => addTextEditor(file.name, file.content));
    };

    if (form && draftKey) {
        form.addEventListener("input", scheduleDraftSave);
        form.addEventListener("change", scheduleDraftSave);
        form.addEventListener("focusout", () => {
            window.clearTimeout(draftTimer);
            saveDraft();
        });

        let raw: string | null = null;
        try {
            raw = window.localStorage.getItem(draftKey);
        } catch {
            raw = null;
        }
        const draft = raw ? parseDraft(raw) : null;
        if (raw && !draft) {
            try {
                window.localStorage.removeItem(draftKey);
            } catch {
                // localStorage unavailable; nothing to clean up
            }
        } else if (draft && !sameDraftContent(draft, collectDraft())) {
            draftDecisionPending = true;
            const banner = document.createElement("div");
            banner.className = "alert og-blue mb-4 flex flex-wrap items-center justify-between gap-3";
            banner.setAttribute("role", "status");

            const message = document.createElement("span");
            message.textContent = form.dataset.draftMessage ?? "";
            const actions = document.createElement("div");
            actions.className = "flex items-center gap-2";

            const restore = document.createElement("button");
            restore.type = "button";
            restore.className = "btn-sm-outline";
            restore.textContent = form.dataset.draftRestore ?? "";
            const discard = document.createElement("button");
            discard.type = "button";
            discard.className = "btn-sm-outline";
            discard.textContent = form.dataset.draftDiscard ?? "";

            actions.append(restore, discard);
            banner.append(message, actions);
            form.prepend(banner);

            restore.addEventListener("click", () => {
                writeField("title", draft.title);
                writeField("description", draft.description);
                writeField("topics", draft.topics);
                writeField("url", draft.url);
                applyDraftOptions(draft);
                replaceTextEditors(draft.files);
                banner.remove();
                draftDecisionPending = false;
                saveDraft();
            });
            discard.addEventListener("click", () => {
                try {
                    window.localStorage.removeItem(draftKey);
                } catch {
                    // localStorage unavailable; nothing to discard
                }
                banner.remove();
                draftDecisionPending = false;
            });
        }
    }

    // Update syntax highlight theme when dark/light mode changes
    new MutationObserver(() => {
        const hl = currentHighlight();
        editorHighlightCompartments.forEach(({editor, conf}) => {
            editor.dispatch({effects: conf.reconfigure(hl)});
        });
    }).observe(document.documentElement, {attributes: true, attributeFilter: ["class"]});

    document.getElementById("add-file")!.onclick = () => {
        const template = document.getElementById("editor-template")!;
        const newEditorDom = template.firstElementChild!.cloneNode(true) as HTMLElement;

        // creating the new codemirror editor and append it in the editor div
        editorsjs.push(newEditor(newEditorDom));
        editorsParentdom.append(newEditorDom);
        scheduleDraftSave();
    };

    document.querySelector<HTMLFormElement>("form#create")!.onsubmit = () => {
        let j = 0;
        document.querySelectorAll<HTMLInputElement>(".form-filecontent").forEach((el) => {
            if (j < editorsjs.length) {
                el.value = encodeURIComponent(editorsjs[j++].state.doc.toString());
            }
        });

        const fileInput = document.getElementById("file-upload") as HTMLInputElement;
        if (fileInput) {
            fileInput.remove();
        }

        const form = document.querySelector<HTMLFormElement>("form#create")!;

        uploadedFileUUIDs.forEach((fileData) => {
            const uuidInput = document.createElement('input');
            uuidInput.type = 'hidden';
            uuidInput.name = 'uploadedfile_uuid';
            uuidInput.value = fileData.uuid;
            form.appendChild(uuidInput);

            const filenameInput = document.createElement('input');
            filenameInput.type = 'hidden';
            filenameInput.name = 'uploadedfile_filename';
            filenameInput.value = fileData.filename;
            form.appendChild(filenameInput);
        });

        const binaryFiles = document.querySelectorAll('[data-binary-original-name]');
        binaryFiles.forEach((fileDiv) => {
            const originalName = fileDiv.getAttribute('data-binary-original-name');
            const fileNameInput = fileDiv.querySelector('.form-filename') as HTMLInputElement;

            if (fileNameInput) {
                fileNameInput.removeAttribute('name');
            }

            const oldNameInput = document.createElement('input');
            oldNameInput.type = 'hidden';
            oldNameInput.name = 'binary_old_name';
            oldNameInput.value = originalName || '';
            form.appendChild(oldNameInput);

            const newNameInput = document.createElement('input');
            newNameInput.type = 'hidden';
            newNameInput.name = 'binary_new_name';
            newNameInput.value = fileNameInput?.value || '';
            form.appendChild(newNameInput);
        });

        // The gist is being submitted: drop the draft so it cannot be restored
        // over the next form the user opens.
        submitted = true;
        window.clearTimeout(draftTimer);
        flushActiveDraft = null;
        if (draftKey) {
            try {
                window.localStorage.removeItem(draftKey);
            } catch {
                // localStorage unavailable; nothing to remove
            }
        }

        window.onbeforeunload = null;
    };

    // metadata toggle is handled by hyperscript on the button in create.html.
    // Single-file delete-button visibility / input rounding is handled in CSS
    // via #editors > .editor:only-child (no flash on load).

    // File upload functionality
    let uploadedFileUUIDs: {uuid: string, filename: string}[] = [];
    const fileUploadInput = document.getElementById("file-upload") as HTMLInputElement | null;
    const uploadedFilesContainer = document.getElementById("uploaded-files");
    const fileUploadZoneEl = document.getElementById("file-upload-zone");

    // File upload may be disabled instance-wide, in which case the upload zone is absent
    if (!fileUploadInput || !uploadedFilesContainer || !fileUploadZoneEl) {
        return;
    }
    const fileUploadZone = fileUploadZoneEl.querySelector('.border-dashed') as HTMLElement;

    // Handle file selection
    const handleFiles = (files: FileList) => {
        Array.from(files).forEach(file => {
            if (!uploadedFileUUIDs.find(f => f.filename === file.name)) {
                uploadFile(file);
            }
        });
    };

    // Upload file to server
    const uploadFile = async (file: File) => {
        const formData = new FormData();
        formData.append('file', file);

        // @ts-ignore
        const baseUrl = window.qingyugist_base_url || '';
        const csrf = document.querySelector<HTMLInputElement>('form#create input[name="_csrf"]')?.value;

        try {
            const response = await fetch(`${baseUrl}/upload`, {
                method: 'POST',
                credentials: 'same-origin',
                body: formData,
                headers: {
                    'X-CSRF-Token': csrf || ''
                }
            });

            if (response.ok) {
                const result = await response.json();
                uploadedFileUUIDs.push({uuid: result.uuid, filename: result.filename});
                addFileToUI(result.filename, result.uuid, file.size);
            } else {
                console.error('Upload failed:', response.statusText);
            }
        } catch (error) {
            console.error('Upload error:', error);
        }
    };

    // Add file to UI
    const addFileToUI = (filename: string, uuid: string, fileSize: number) => {
        const fileElement = document.createElement('div');
        fileElement.className = 'flex items-stretch bg-gray-50 dark:bg-gray-800 border border-gray-200 dark:border-gray-700 rounded-md overflow-hidden';
        fileElement.dataset.uuid = uuid;

        fileElement.innerHTML = `
            <div class="flex items-center space-x-3 px-3 py-1 flex-1">
                <svg class="h-5 w-5 text-gray-400 dark:text-gray-500" fill="currentColor" viewBox="0 0 20 20">
                    <path d="M4 4a2 2 0 012-2h4.586A2 2 0 0112 2.586L15.414 6A2 2 0 0116 7.414V16a2 2 0 01-2 2H6a2 2 0 01-2-2V4zm2 6a1 1 0 011-1h6a1 1 0 110 2H7a1 1 0 01-1-1zm1 3a1 1 0 100 2h6a1 1 0 100-2H7z"></path>
                </svg>
                <div>
                    <p class="text-sm font-medium text-slate-700 dark:text-slate-300"></p>
                    <p class="text-xs text-gray-500 dark:text-gray-400">${formatFileSize(fileSize)}</p>
                </div>
            </div>
            <button type="button" class="remove-file flex items-center justify-center px-4 border-l-1 dark:border-l-1 text-rose-600 dark:text-rose-400 border-gray-200 dark:border-gray-600 bg-gray-50 dark:bg-gray-800 hover:bg-rose-500 hover:text-white dark:hover:bg-rose-600 hover:border-rose-600 dark:hover:border-rose-700 dark:hover:text-white focus:outline-none">
                <svg xmlns="http://www.w3.org/2000/svg" class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" />
                </svg>
            </button>
        `;

        // Set the filename as text, never as HTML, so a hostile name cannot
        // inject markup into the create page (issue #784).
        fileElement.querySelector<HTMLParagraphElement>('p.text-sm.font-medium')!.textContent = filename;

        // Remove file handler
        fileElement.querySelector('.remove-file')!.addEventListener('click', async () => {
            // Remove from server
            try {
                // @ts-ignore
                const baseUrl = window.qingyugist_base_url || '';
                const csrf = document.querySelector<HTMLInputElement>('form#create input[name="_csrf"]')?.value;

                await fetch(`${baseUrl}/upload/${uuid}`, {
                    method: 'DELETE',
                    credentials: 'same-origin',
                    headers: {
                        'X-CSRF-Token': csrf || ''
                    }
                });
            } catch (error) {
                console.error('Error deleting file:', error);
            }

            // Remove from UI and local array
            uploadedFileUUIDs = uploadedFileUUIDs.filter(f => f.uuid !== uuid);
            fileElement.remove();
        });

        uploadedFilesContainer.appendChild(fileElement);
    };

    // Format file size
    const formatFileSize = (bytes: number): string => {
        if (bytes === 0) return '0 B';
        const k = 1024;
        const sizes = ['B', 'KB', 'MB', 'GB'];
        const i = Math.floor(Math.log(bytes) / Math.log(k));
        return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i];
    };

    // File input change handler
    fileUploadInput.addEventListener('change', (e) => {
        const files = (e.target as HTMLInputElement).files;
        if (files) {
            handleFiles(files);
            // Clear the input value immediately so it doesn't get submitted with the form
            (e.target as HTMLInputElement).value = '';
        }
    });

    // Drag and drop handlers
    fileUploadZone.addEventListener('dragover', (e) => {
        e.preventDefault();
        fileUploadZone.classList.add('border-primary-400', 'dark:border-primary-500');
    });

    fileUploadZone.addEventListener('dragleave', (e) => {
        e.preventDefault();
        fileUploadZone.classList.remove('border-primary-400', 'dark:border-primary-500');
    });

    fileUploadZone.addEventListener('drop', (e) => {
        e.preventDefault();
        fileUploadZone.classList.remove('border-primary-400', 'dark:border-primary-500');
        
        const files = e.dataTransfer?.files;
        if (files) {
            handleFiles(files);
        }
    });

}

// The page can be reached either by a full load or via hx-boost, which swaps
// the body content without firing DOMContentLoaded. Initialize for all paths,
// matching how main.ts re-initializes its components.
if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", initEditorPage);
} else {
    initEditorPage();
}
document.body.addEventListener("htmx:afterSwap", initEditorPage);
document.body.addEventListener("htmx:historyRestore", initEditorPage);

// hx-boost saves a DOM snapshot for back/forward navigation. Drop the ready
// marker so the editor rebuilds on restore instead of looking dead.
document.body.addEventListener("htmx:beforeHistorySave", () => {
    document.getElementById("editors")?.removeAttribute("data-editor-ready");
});
