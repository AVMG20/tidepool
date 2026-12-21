import { HighlightStyle, syntaxHighlighting } from '@codemirror/language';
import { EditorView } from '@codemirror/view';
import { tags as t } from '@lezer/highlight';

/** Editor chrome that follows the app's CSS variables, so it matches both themes. */
export const tidepoolTheme = EditorView.theme({
    '&': {
        color: 'var(--code-variable)',
        backgroundColor: 'var(--code-bg)',
        fontSize: '13px',
        height: '100%',
    },
    '.cm-scroller': {
        fontFamily: 'var(--font-mono)',
        lineHeight: '1.6',
    },
    '.cm-content': { caretColor: 'var(--brand)', padding: '10px 0' },
    '.cm-cursor, .cm-dropCursor': { borderLeftColor: 'var(--brand)', borderLeftWidth: '2px' },
    '&.cm-focused': { outline: 'none' },
    '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection': {
        backgroundColor: 'color-mix(in oklab, var(--brand) 22%, transparent) !important',
    },
    '.cm-activeLine': { backgroundColor: 'color-mix(in oklab, var(--foreground) 4%, transparent)' },
    '.cm-activeLineGutter': { backgroundColor: 'transparent', color: 'var(--foreground)' },
    '.cm-gutters': {
        backgroundColor: 'var(--code-bg)',
        color: 'var(--subtle-foreground)',
        border: 'none',
        borderRight: '1px solid var(--border)',
    },
    '.cm-lineNumbers .cm-gutterElement': { padding: '0 10px 0 14px', minWidth: '36px' },
    '.cm-foldGutter .cm-gutterElement': { padding: '0 4px' },
    '.cm-matchingBracket': {
        backgroundColor: 'color-mix(in oklab, var(--brand) 18%, transparent)',
        outline: '1px solid color-mix(in oklab, var(--brand) 40%, transparent)',
    },
    '.cm-searchMatch': { backgroundColor: 'color-mix(in oklab, var(--warning) 30%, transparent)' },
    '.cm-tooltip': {
        backgroundColor: 'var(--popover)',
        color: 'var(--popover-foreground)',
        border: '1px solid var(--border)',
        borderRadius: '6px',
        overflow: 'hidden',
    },
    '.cm-tooltip-autocomplete > ul': { fontFamily: 'var(--font-mono)', fontSize: '12px', maxHeight: '18em' },
    '.cm-tooltip-autocomplete > ul > li': { padding: '3px 8px !important' },
    '.cm-tooltip-autocomplete > ul > li[aria-selected]': {
        backgroundColor: 'var(--accent)',
        color: 'var(--foreground)',
    },
    '.cm-completionDetail': { color: 'var(--muted-foreground)', fontStyle: 'normal', marginLeft: '8px' },
    '.cm-completionIcon': { opacity: '0.6' },
    '.cm-panels': { backgroundColor: 'var(--surface)', color: 'var(--foreground)', borderColor: 'var(--border)' },
    '.cm-panel input, .cm-panel button': { fontSize: '12px' },
    '.cm-diagnostic-error': { borderLeftColor: 'var(--destructive)' },
    '.cm-lintRange-error': {
        backgroundImage: 'none',
        textDecoration: 'underline wavy var(--destructive)',
        textUnderlineOffset: '3px',
    },
    '.cm-placeholder': { color: 'var(--subtle-foreground)', fontStyle: 'italic' },
});

const highlightStyle = HighlightStyle.define([
    { tag: [t.keyword, t.operatorKeyword, t.modifier, t.controlKeyword, t.definitionKeyword], color: 'var(--code-keyword)' },
    { tag: [t.string, t.special(t.string), t.regexp, t.character], color: 'var(--code-string)' },
    { tag: [t.number, t.bool, t.null, t.atom], color: 'var(--code-number)' },
    { tag: [t.comment, t.lineComment, t.blockComment], color: 'var(--code-comment)', fontStyle: 'italic' },
    { tag: [t.function(t.variableName), t.function(t.propertyName), t.macroName], color: 'var(--code-function)' },
    { tag: [t.typeName, t.className, t.namespace, t.standard(t.typeName)], color: 'var(--code-type)' },
    { tag: [t.propertyName, t.attributeName, t.labelName], color: 'var(--code-property)' },
    { tag: [t.variableName, t.name], color: 'var(--code-variable)' },
    { tag: [t.operator, t.punctuation, t.bracket], color: 'var(--muted-foreground)' },
    { tag: [t.special(t.variableName), t.self], color: 'var(--code-keyword)' },
    { tag: t.invalid, color: 'var(--destructive)' },
]);

export const tidepoolHighlight = syntaxHighlighting(highlightStyle);
