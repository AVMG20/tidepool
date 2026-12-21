import { describe, expect, it } from 'vitest';
import { excerpt, parseDocs, searchDocs } from './docsSearch';

const full = `# Tidepool

- [REST API](https://x.test/docs/rest.md): Every table.
- [Storage](https://x.test/docs/storage.md): Buckets.

---

<!-- https://x.test/docs/rest.md -->

# REST API

Every table gets an API.

## Filtering

Use \`eq\`.

\`\`\`bash
## not a heading
\`\`\`

---

<!-- https://x.test/docs/storage.md -->

# Storage

Files live in [buckets](/docs/storage).

## Limits

Filtering uploads by size.

## Limits

Again.
`;

describe('docs search', () => {
    const sections = parseDocs(full);

    it('splits pages into sections with the ids the docs page renders', () => {
        expect(sections.map((s) => `${s.page}#${s.id}`)).toEqual([
            'REST API#',
            'REST API#filtering',
            'Storage#',
            'Storage#limits',
            'Storage#limits-1',
        ]);
        expect(sections[2].text).toContain('Files live in buckets.');
    });

    it('needs every term and ranks headings above text', () => {
        expect(searchDocs(sections, ['filtering']).map((s) => s.heading)).toEqual(['Filtering', 'Limits']);
        expect(searchDocs(sections, ['filtering', 'nope'])).toEqual([]);
    });

    it('lists the pages when nothing is typed', () => {
        expect(searchDocs(sections, []).map((s) => s.slug)).toEqual(['rest', 'storage']);
    });

    it('starts an excerpt near the match', () => {
        expect(excerpt(`${'word '.repeat(40)}needle here`, ['needle'])).toMatch(/^…(word )+needle here$/);
    });
});
