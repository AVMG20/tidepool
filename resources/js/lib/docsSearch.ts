import { lexer } from 'marked';
import { headingIds } from './markdown';

/** One searchable part of the docs: the text under a heading, or under the page title (no `id`). */
export interface DocSection {
    slug: string;
    page: string;
    heading: string;
    id: string;
    text: string;
}

const plain = (markdown: string) =>
    markdown
        .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
        .replace(/[`*|#>]|-{3,}/g, ' ')
        .replace(/\s+/g, ' ')
        .trim();

/** Splits /llms-full.txt (an index of the pages, then every page) into sections. */
export function parseDocs(full: string): DocSection[] {
    const [index, ...rest] = full.split(/^<!-- \S+\/docs\/([\w-]+)\.md -->$/m);
    const titles = new Map(
        Array.from(index.matchAll(/^- \[(.+?)\]\(\S+\/docs\/([\w-]+)\.md\)/gm), (m) => [m[2], m[1]] as const),
    );
    const sections: DocSection[] = [];
    for (let i = 0; i < rest.length; i += 2) {
        const slug = rest[i];
        const page = titles.get(slug) ?? slug;
        const nextId = headingIds();
        let current: DocSection = { slug, page, heading: page, id: '', text: '' };
        sections.push(current);
        for (const token of lexer(rest[i + 1])) {
            if (token.type !== 'heading') {
                current.text += ` ${plain(token.raw)}`;
                continue;
            }
            const id = nextId(token.text);
            if (token.depth === 1) continue;
            current = { slug, page, heading: plain(token.text), id, text: '' };
            sections.push(current);
        }
    }
    return sections;
}

export const searchTerms = (query: string) => query.toLowerCase().split(/\s+/).filter(Boolean);

/** Sections that contain every term, with matches in headings and page titles first. */
export function searchDocs(sections: DocSection[], terms: string[], limit = 12): DocSection[] {
    if (!terms.length) return sections.filter((s) => !s.id);
    return sections
        .map((section) => {
            const heading = section.heading.toLowerCase();
            const page = section.page.toLowerCase();
            const text = section.text.toLowerCase();
            let score = 0;
            for (const term of terms) {
                if (heading.startsWith(term)) score += 12;
                else if (heading.includes(term)) score += 8;
                else if (page.includes(term)) score += 4;
                else if (text.includes(term)) score += 1;
                else return { section, score: 0 };
            }
            return { section, score };
        })
        .filter((hit) => hit.score > 0)
        .sort((a, b) => b.score - a.score)
        .slice(0, limit)
        .map((hit) => hit.section);
}

/** About a line of `text`, starting just before the first term it contains. */
export function excerpt(text: string, terms: string[]): string {
    const at = Math.min(...terms.map((t) => text.toLowerCase().indexOf(t)).filter((i) => i >= 0), text.length);
    if (at === text.length || at < 40) return text.trim().slice(0, 160);
    return `…${text.slice(text.indexOf(' ', at - 40) + 1).slice(0, 160)}`;
}
