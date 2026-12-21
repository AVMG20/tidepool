import { Bot, Braces, Database, KeyRound, Radio, Rocket, Server } from '@lucide/vue';
import type { Component } from 'vue';

/** A documentation page, as listed by agentdocs.Pages. */
export interface DocPage {
    slug: string;
    title: string;
    summary: string;
    group: string;
}

export interface DocGroup {
    label: string;
    icon: Component;
    items: DocPage[];
}

const icons: Record<string, Component> = {
    'Getting started': Rocket,
    Database: Database,
    Auth: KeyRound,
    'Functions & jobs': Braces,
    'Realtime & storage': Radio,
    Agents: Bot,
    Operate: Server,
};

/** Groups the pages by section, keeping their order. */
export function groupPages(pages: DocPage[]): DocGroup[] {
    const groups: DocGroup[] = [];
    for (const page of pages) {
        let group = groups.find((g) => g.label === page.group);
        if (!group) {
            group = { label: page.group, icon: icons[page.group] ?? Braces, items: [] };
            groups.push(group);
        }
        group.items.push(page);
    }
    return groups;
}

export const docHref = (slug: string) => (slug === 'getting-started' ? '/docs' : `/docs/${slug}`);
