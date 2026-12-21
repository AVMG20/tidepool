import { describe, expect, it } from 'vitest';
import { renderMarkdown } from './markdown';

describe('renderMarkdown', () => {
    it('shows raw HTML from project data as text', () => {
        const name = 'x`<img src=x onerror=alert(1)>`y';
        const { html } = renderMarkdown(`Served at \`/rest/v1/ref/${name}\`.`);
        expect(html).not.toContain('<img');
        expect(html).toContain('&lt;img');
    });

    it('drops links with script URLs and keeps safe ones', () => {
        expect(renderMarkdown('[x](javascript:alert(1))').html).not.toContain('href');
        expect(renderMarkdown('[docs](/docs/storage) [site](https://example.com)').html).toContain(
            'href="/docs/storage"',
        );
    });
});
