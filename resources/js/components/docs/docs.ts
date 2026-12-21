/** A documentation page, as listed by agentdocs.Pages. */
export interface DocPage {
    slug: string;
    title: string;
    summary: string;
    group: string;
}

export interface DocGroup {
    label: string;
    items: DocPage[];
}

/** Groups the pages by section, keeping their order. */
export function groupPages(pages: DocPage[]): DocGroup[] {
    const groups: DocGroup[] = [];
    for (const page of pages) {
        let group = groups.find((g) => g.label === page.group);
        if (!group) {
            group = { label: page.group, items: [] };
            groups.push(group);
        }
        group.items.push(page);
    }
    return groups;
}

export const docHref = (slug: string) => (slug === 'getting-started' ? '/docs' : `/docs/${slug}`);
