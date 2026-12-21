import { Marked, type Tokens } from 'marked';
import { escapeHtml, highlight } from './highlight';

export interface TocEntry {
    id: string;
    text: string;
    depth: number;
}

export function slugify(text: string): string {
    return text
        .toLowerCase()
        .replace(/<[^>]+>/g, '')
        .replace(/&[a-z]+;/g, '')
        .replace(/[^a-z0-9\s-]/g, '')
        .trim()
        .replace(/\s+/g, '-');
}

/** Gives each heading of a page its id; repeated headings get a number. */
export function headingIds(): (text: string) => string {
    const seen = new Map<string, number>();
    return (text) => {
        const id = slugify(text);
        const n = seen.get(id) ?? 0;
        seen.set(id, n + 1);
        return n ? `${id}-${n}` : id;
    };
}

/** Renders Markdown to HTML with highlighted code blocks and anchored headings. */
export function renderMarkdown(source: string): { html: string; toc: TocEntry[] } {
    const toc: TocEntry[] = [];
    const nextId = headingIds();
    const marked = new Marked({ gfm: true });
    marked.use({
        renderer: {
            heading(this: { parser: { parseInline: (t: Tokens.Generic[]) => string } }, token: Tokens.Heading) {
                const text = this.parser.parseInline(token.tokens);
                const id = nextId(token.text);
                if (token.depth >= 2 && token.depth <= 3) toc.push({ id, text: token.text.replace(/`/g, ''), depth: token.depth });
                return `<h${token.depth} id="${id}"><a href="#${id}" class="no-underline! text-inherit!">${text}</a></h${token.depth}>\n`;
            },
            code(token: Tokens.Code) {
                const lang = (token.lang ?? '').split(/\s/)[0] ?? '';
                const body = lang ? highlight(token.text, lang) : escapeHtml(token.text);
                const label = lang ? `<span class="code-lang">${escapeHtml(lang)}</span>` : '';
                return `<div class="code-block" data-code="${encodeURIComponent(token.text)}">${label}<button type="button" class="code-copy" aria-label="Copy code">Copy</button><pre><code class="hljs language-${escapeHtml(lang)}">${body}</code></pre></div>\n`;
            },
            link(this: { parser: { parseInline: (t: Tokens.Generic[]) => string } }, token: Tokens.Link) {
                const text = this.parser.parseInline(token.tokens);
                if (!safeHref(token.href)) return text;
                const external = /^https?:\/\//.test(token.href);
                return `<a href="${escapeHtml(token.href)}"${external ? ' target="_blank" rel="noreferrer"' : ''}>${text}</a>`;
            },
            // Sources can carry project data such as table names, so raw HTML is shown as text.
            html(token: Tokens.HTML | Tokens.Tag) {
                return escapeHtml(token.text);
            },
        },
    });
    const html = (marked.parse(source, { async: false }) as string)
        .replaceAll('<table>', '<div class="table-scroll"><table>')
        .replaceAll('</table>', '</table></div>');
    return { html, toc };
}

function safeHref(href: string): boolean {
    return /^(https?:|mailto:|[/#?.]|[^:]*$)/i.test(href.trim());
}
