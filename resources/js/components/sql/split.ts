/**
 * Splits a SQL script into statements the same way the server does
 * (tursodb.Split), keeping each statement's character range in the source so
 * errors can point at it. Semicolons inside strings, quoted identifiers,
 * comments and trigger bodies (BEGIN ... END) do not split.
 */
export interface StatementRange {
    text: string;
    from: number;
    to: number;
}

const isWordChar = (c: string | undefined) => !!c && /[A-Za-z0-9_]/.test(c);

function hasWord(s: string, i: number, word: string): boolean {
    if (s.length - i < word.length || s.slice(i, i + word.length).toUpperCase() !== word) return false;
    return i + word.length === s.length || !isWordChar(s[i + word.length]);
}

function onlyComments(s: string): boolean {
    for (const line of s.split('\n')) {
        const l = line.trim();
        if (l && !l.startsWith('--')) {
            if (l.startsWith('/*') && l.endsWith('*/')) continue;
            return false;
        }
    }
    return true;
}

export function splitStatements(text: string): StatementRange[] {
    const out: StatementRange[] = [];
    let start = 0;
    let depth = 0;

    const flush = (end: number) => {
        const raw = text.slice(start, end);
        const trimmed = raw.trim();
        if (trimmed && !onlyComments(trimmed)) {
            const lead = raw.length - raw.trimStart().length;
            out.push({ text: trimmed, from: start + lead, to: start + lead + trimmed.length });
        }
        start = end + 1;
    };

    for (let i = 0; i < text.length; i++) {
        const c = text[i]!;
        if (c === "'" || c === '"' || c === '`') {
            let j = i + 1;
            while (j < text.length) {
                if (text[j] === c) {
                    if (text[j + 1] === c) {
                        j += 2;
                        continue;
                    }
                    break;
                }
                j++;
            }
            i = j;
        } else if (c === '-' && text[i + 1] === '-') {
            const j = text.indexOf('\n', i);
            i = (j < 0 ? text.length : j) - 1;
        } else if (c === '/' && text[i + 1] === '*') {
            const j = text.indexOf('*/', i + 2);
            i = (j < 0 ? text.length : j + 2) - 1;
        } else if (c === ';' && depth === 0) {
            flush(i);
        } else if (i === 0 || !isWordChar(text[i - 1])) {
            if (hasWord(text, i, 'BEGIN') && /^\s*CREATE\s+(TEMP\s+|TEMPORARY\s+)?TRIGGER\b/i.test(text.slice(start, i))) depth++;
            else if (hasWord(text, i, 'CASE') && depth > 0) depth++;
            else if (hasWord(text, i, 'END') && depth > 0) depth--;
        }
    }
    flush(text.length);
    return out;
}

/** The leading keyword of a statement, for result tab labels. */
export function statementVerb(sql: string): string {
    const stripped = sql.replace(/^(\s*(--[^\n]*\n|\/\*[\s\S]*?\*\/))*/g, '').trim();
    const m = /^[A-Za-z]+/.exec(stripped);
    return m ? m[0].toUpperCase() : 'SQL';
}
