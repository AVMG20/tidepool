import type { Kind } from '@/types';

/** How a rule takes its argument. */
export type RuleParam = 'none' | 'number' | 'range' | 'list' | 'regex' | 'exists';

export interface RuleInfo {
    name: string;
    param: RuleParam;
    /** What the rule checks, in a few words. */
    description: string;
    /** Column kinds this rule is useful for; undefined means every kind. */
    kinds?: Kind[];
    /** Placeholder for the argument input. */
    example?: string;
}

const TEXT: Kind[] = ['text', 'uuid', 'json', 'date', 'datetime', 'numeric'];
const NUMBER: Kind[] = ['integer', 'real', 'numeric'];
const SIZED: Kind[] = [...TEXT, ...NUMBER, 'json'];

/** Every rule the server understands (tursodb.Rules), in the order the picker shows them. */
export const RULES: RuleInfo[] = [
    { name: 'required', param: 'none', description: 'Must be present and not empty' },
    { name: 'nullable', param: 'none', description: 'NULL is allowed; other rules are skipped for it' },
    { name: 'string', param: 'none', description: 'Must be a string', kinds: TEXT },
    { name: 'integer', param: 'none', description: 'Must be a whole number', kinds: NUMBER },
    { name: 'numeric', param: 'none', description: 'Must be a number', kinds: [...NUMBER, 'text'] },
    { name: 'boolean', param: 'none', description: 'Must be true or false', kinds: ['boolean', 'integer'] },
    { name: 'min', param: 'number', description: 'At least N (characters, items or value)', kinds: SIZED, example: '3' },
    { name: 'max', param: 'number', description: 'At most N (characters, items or value)', kinds: SIZED, example: '255' },
    { name: 'between', param: 'range', description: 'Between A and B, inclusive', kinds: SIZED, example: '1,100' },
    { name: 'size', param: 'number', description: 'Exactly N (characters, items or value)', kinds: SIZED, example: '2' },
    { name: 'gt', param: 'number', description: 'Greater than N', kinds: NUMBER, example: '0' },
    { name: 'gte', param: 'number', description: 'Greater than or equal to N', kinds: NUMBER, example: '0' },
    { name: 'lt', param: 'number', description: 'Less than N', kinds: NUMBER, example: '100' },
    { name: 'lte', param: 'number', description: 'Less than or equal to N', kinds: NUMBER, example: '100' },
    { name: 'email', param: 'none', description: 'A valid email address', kinds: ['text'] },
    { name: 'url', param: 'none', description: 'A valid URL', kinds: ['text'] },
    { name: 'uuid', param: 'none', description: 'A valid UUID', kinds: ['text', 'uuid'] },
    { name: 'alpha', param: 'none', description: 'Letters only', kinds: ['text'] },
    { name: 'alpha_num', param: 'none', description: 'Letters and numbers only', kinds: ['text'] },
    { name: 'alpha_dash', param: 'none', description: 'Letters, numbers, dashes and underscores', kinds: ['text'] },
    { name: 'lowercase', param: 'none', description: 'All lowercase', kinds: ['text'] },
    { name: 'uppercase', param: 'none', description: 'All uppercase', kinds: ['text'] },
    { name: 'regex', param: 'regex', description: 'Matches a pattern, written /pattern/flags', kinds: ['text', 'uuid'], example: '/^[a-z0-9-]+$/' },
    { name: 'in', param: 'list', description: 'One of the listed values', example: 'draft,published' },
    { name: 'not_in', param: 'list', description: 'None of the listed values', example: 'admin,root' },
    { name: 'starts_with', param: 'list', description: 'Starts with one of the values', kinds: ['text'], example: 'https://' },
    { name: 'ends_with', param: 'list', description: 'Ends with one of the values', kinds: ['text'], example: '.com' },
    { name: 'date', param: 'none', description: 'A date or datetime string', kinds: ['text', 'date', 'datetime'] },
    { name: 'json', param: 'none', description: 'A valid JSON string', kinds: ['text', 'json'] },
    { name: 'array', param: 'none', description: 'A JSON array', kinds: ['json'] },
    { name: 'exists', param: 'exists', description: 'Matches a row in another table', example: 'users,id' },
    { name: 'unique', param: 'none', description: 'No other row has the same value' },
];

export const RULE_INFO: Record<string, RuleInfo> = Object.fromEntries(RULES.map((r) => [r.name, r]));

export function ruleName(rule: string): string {
    return rule.split(':')[0] ?? rule;
}

/** Rules that fit a column kind, or all rules when `all` is set. */
export function rulesFor(kind: Kind, all = false): RuleInfo[] {
    return all ? RULES : RULES.filter((r) => !r.kinds || r.kinds.includes(kind));
}

/** Checks a rule's argument the way the server does; returns an error message or null. */
export function checkArg(info: RuleInfo, arg: string): string | null {
    const a = arg.trim();
    switch (info.param) {
        case 'none':
            return null;
        case 'number':
            return a !== '' && Number.isFinite(Number(a)) ? null : `${info.name} needs a number`;
        case 'range': {
            const parts = a.split(',').map((p) => p.trim());
            return parts.length === 2 && parts.every((p) => p !== '' && Number.isFinite(Number(p)))
                ? null
                : `${info.name} needs two numbers, e.g. 1,100`;
        }
        case 'list':
            return a ? null : `${info.name} needs a comma-separated list`;
        case 'regex': {
            const end = a.lastIndexOf('/');
            if (a.length < 2 || !a.startsWith('/') || end < 1) return 'Write the pattern as /pattern/ with optional flags i, m, s';
            if (a.slice(end + 1).replace(/[imsu]/g, '')) return 'Regex flags may be i, m and s';
            try {
                new RegExp(a.slice(1, end));
            } catch (e) {
                return `Bad pattern: ${(e as Error).message}`;
            }
            return null;
        }
        case 'exists':
            return /^[A-Za-z_]\w*(,[A-Za-z_]\w*)?$/.test(a) ? null : 'Pick a table (and optionally a column)';
    }
}

export function buildRule(info: RuleInfo, arg: string): string {
    return info.param === 'none' ? info.name : `${info.name}:${arg.trim()}`;
}

/** "required · max:255 · email" */
export function rulesSummary(rules: string[] | null | undefined): string {
    return (rules ?? []).join(' · ');
}
