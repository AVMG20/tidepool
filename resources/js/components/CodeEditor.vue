<script setup lang="ts">
import { autocompletion, closeBrackets, closeBracketsKeymap, completionKeymap } from '@codemirror/autocomplete';
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
import { go } from '@codemirror/lang-go';
import { json } from '@codemirror/lang-json';
import { SQLite, sql } from '@codemirror/lang-sql';
import { bracketMatching, foldGutter, indentOnInput, indentUnit } from '@codemirror/language';
import { highlightSelectionMatches, searchKeymap } from '@codemirror/search';
import { Compartment, EditorState, type Extension, Prec } from '@codemirror/state';
import {
    EditorView,
    drawSelection,
    highlightActiveLine,
    highlightActiveLineGutter,
    keymap,
    lineNumbers,
    placeholder as placeholderExt,
} from '@codemirror/view';
import { onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue';
import { tidepoolHighlight, tidepoolTheme } from '@/lib/codemirror';
import { cn } from '@/lib/utils';

export type EditorLanguage = 'sql' | 'go' | 'json' | 'text';

const props = withDefaults(
    defineProps<{
        modelValue: string;
        language?: EditorLanguage;
        /** For SQL: table name → column names, used for autocomplete. */
        schema?: Record<string, string[]>;
        readonly?: boolean;
        placeholder?: string;
        lineNumbers?: boolean;
        class?: string;
        /** Accessible label for the editor. */
        label?: string;
    }>(),
    { language: 'text', lineNumbers: true, readonly: false, placeholder: '' },
);

const emit = defineEmits<{
    'update:modelValue': [value: string];
    /** Cmd/Ctrl+Enter. */
    run: [];
    /** Cmd/Ctrl+S. */
    save: [];
}>();

const host = ref<HTMLDivElement>();
const view = shallowRef<EditorView>();
const languageConf = new Compartment();
const readonlyConf = new Compartment();

function languageExt(): Extension {
    switch (props.language) {
        case 'sql':
            return sql({ dialect: SQLite, schema: props.schema ?? {}, upperCaseKeywords: true });
        case 'go':
            return go();
        case 'json':
            return json();
        default:
            return [];
    }
}

onMounted(() => {
    const shortcuts = Prec.highest(
        keymap.of([
            {
                key: 'Mod-Enter',
                run: () => {
                    emit('run');
                    return true;
                },
            },
            {
                key: 'Mod-s',
                run: () => {
                    emit('save');
                    return true;
                },
            },
        ]),
    );

    view.value = new EditorView({
        parent: host.value!,
        state: EditorState.create({
            doc: props.modelValue,
            extensions: [
                shortcuts,
                props.lineNumbers ? [lineNumbers(), highlightActiveLineGutter(), foldGutter()] : [],
                history(),
                drawSelection(),
                indentOnInput(),
                bracketMatching(),
                closeBrackets(),
                autocompletion({ activateOnTyping: true }),
                highlightActiveLine(),
                highlightSelectionMatches(),
                indentUnit.of(props.language === 'go' ? '\t' : '  '),
                EditorState.tabSize.of(4),
                keymap.of([
                    ...closeBracketsKeymap,
                    ...defaultKeymap,
                    ...searchKeymap,
                    ...historyKeymap,
                    ...completionKeymap,
                    indentWithTab,
                ]),
                languageConf.of(languageExt()),
                readonlyConf.of([EditorState.readOnly.of(props.readonly), EditorView.editable.of(!props.readonly)]),
                props.placeholder ? placeholderExt(props.placeholder) : [],
                tidepoolTheme,
                tidepoolHighlight,
                EditorView.contentAttributes.of({ 'aria-label': props.label ?? `${props.language} editor` }),
                EditorView.updateListener.of((u) => {
                    if (u.docChanged) emit('update:modelValue', u.state.doc.toString());
                }),
            ],
        }),
    });
});

watch(
    () => props.modelValue,
    (v) => {
        const current = view.value?.state.doc.toString();
        if (view.value && v !== current) {
            view.value.dispatch({ changes: { from: 0, to: view.value.state.doc.length, insert: v } });
        }
    },
);

watch(
    () => [props.language, props.schema] as const,
    () => view.value?.dispatch({ effects: languageConf.reconfigure(languageExt()) }),
    { deep: true },
);

watch(
    () => props.readonly,
    (ro) =>
        view.value?.dispatch({
            effects: readonlyConf.reconfigure([EditorState.readOnly.of(ro), EditorView.editable.of(!ro)]),
        }),
);

onBeforeUnmount(() => view.value?.destroy());

/** The selected text, or the whole document when nothing is selected. */
function selectionOrAll(): { text: string; offset: number; isSelection: boolean } {
    const v = view.value;
    if (!v) return { text: props.modelValue, offset: 0, isSelection: false };
    const sel = v.state.selection.main;
    if (sel.empty) return { text: v.state.doc.toString(), offset: 0, isSelection: false };
    return { text: v.state.sliceDoc(sel.from, sel.to), offset: sel.from, isSelection: true };
}

/** Selects a character range and scrolls it into view (for pointing at errors). */
function select(from: number, to: number) {
    const v = view.value;
    if (!v) return;
    const max = v.state.doc.length;
    v.dispatch({
        selection: { anchor: Math.min(from, max), head: Math.min(to, max) },
        scrollIntoView: true,
    });
    v.focus();
}

function insert(text: string) {
    const v = view.value;
    if (!v) return;
    const sel = v.state.selection.main;
    v.dispatch({ changes: { from: sel.from, to: sel.to, insert: text }, selection: { anchor: sel.from + text.length } });
    v.focus();
}

/** Selects a line (1-based), or the last one when there are fewer. */
function selectLine(line: number) {
    const doc = view.value?.state.doc;
    if (!doc) return;
    const { from, to } = doc.line(Math.min(Math.max(line, 1), doc.lines));
    select(from, to);
}

defineExpose({ view, selectionOrAll, select, selectLine, insert, focus: () => view.value?.focus() });
</script>

<template>
    <div ref="host" :class="cn('h-full min-h-0 overflow-hidden [&_.cm-editor]:h-full', props.class)" />
</template>
