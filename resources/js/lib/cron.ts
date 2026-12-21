/**
 * Cron expressions as function schedules use them: five fields in UTC
 * (minute hour day-of-month month day-of-week) or a macro. The server is the
 * source of truth; this gives instant hints and next runs while editing.
 */

const MACROS: Record<string, string> = {
    '@yearly': '0 0 1 1 *',
    '@annually': '0 0 1 1 *',
    '@monthly': '0 0 1 * *',
    '@weekly': '0 0 * * 0',
    '@daily': '0 0 * * *',
    '@hourly': '0 * * * *',
};

const MONTHS = ['jan', 'feb', 'mar', 'apr', 'may', 'jun', 'jul', 'aug', 'sep', 'oct', 'nov', 'dec'];
const DAYS = ['sun', 'mon', 'tue', 'wed', 'thu', 'fri', 'sat'];
const DAY_NAMES = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];
const MONTH_NAMES = [
    'January',
    'February',
    'March',
    'April',
    'May',
    'June',
    'July',
    'August',
    'September',
    'October',
    'November',
    'December',
];

interface FieldSpec {
    name: string;
    min: number;
    max: number;
    names?: string[];
    namesFrom?: number;
}

const FIELDS: FieldSpec[] = [
    { name: 'minute', min: 0, max: 59 },
    { name: 'hour', min: 0, max: 23 },
    { name: 'day of month', min: 1, max: 31 },
    { name: 'month', min: 1, max: 12, names: MONTHS, namesFrom: 1 },
    { name: 'day of week', min: 0, max: 7, names: DAYS, namesFrom: 0 },
];

export interface Cron {
    minutes: Set<number>;
    hours: Set<number>;
    days: Set<number>;
    months: Set<number>;
    weekdays: Set<number>;
    daysRestricted: boolean;
    weekdaysRestricted: boolean;
    fields: string[];
}

export type ParsedCron = { cron: Cron; error: null } | { cron: null; error: string };

export function parseCron(expr: string): ParsedCron {
    const text = expr.trim().toLowerCase();
    const expanded = MACROS[text] ?? text;
    if (expanded.startsWith('@')) return { cron: null, error: `unknown macro ${text}` };
    const fields = expanded.split(/\s+/).filter(Boolean);
    if (fields.length !== 5) return { cron: null, error: 'needs 5 fields: minute hour day-of-month month day-of-week' };

    const sets: Set<number>[] = [];
    for (let i = 0; i < 5; i++) {
        const set = parseField(fields[i]!, FIELDS[i]!);
        if (typeof set === 'string') return { cron: null, error: set };
        sets.push(set);
    }
    const weekdays = new Set([...sets[4]!].map((d) => d % 7));
    return {
        cron: {
            minutes: sets[0]!,
            hours: sets[1]!,
            days: sets[2]!,
            months: sets[3]!,
            weekdays,
            daysRestricted: !fields[2]!.startsWith('*'),
            weekdaysRestricted: !fields[4]!.startsWith('*'),
            fields,
        },
        error: null,
    };
}

function parseField(text: string, spec: FieldSpec): Set<number> | string {
    const out = new Set<number>();
    for (const part of text.split(',')) {
        const [range, stepText, extra] = part.split('/');
        if (extra !== undefined || range === undefined || range === '') return `invalid ${spec.name} "${text}"`;
        let step = 1;
        if (stepText !== undefined) {
            if (!/^\d+$/.test(stepText) || Number(stepText) < 1) return `invalid step in ${spec.name} "${part}"`;
            step = Number(stepText);
        }
        let lo: number;
        let hi: number;
        if (range === '*') {
            lo = spec.min;
            hi = spec.max;
        } else {
            const [a, b, more] = range.split('-');
            if (more !== undefined) return `invalid range in ${spec.name} "${part}"`;
            const start = value(a!, spec);
            if (start === null) return `invalid ${spec.name} "${a}"`;
            lo = start;
            hi = start;
            if (b !== undefined) {
                const end = value(b, spec);
                if (end === null) return `invalid ${spec.name} "${b}"`;
                hi = end;
            } else if (stepText !== undefined) {
                hi = spec.max;
            }
            if (lo > hi) return `${spec.name} range ${range} runs backwards`;
        }
        for (let v = lo; v <= hi; v += step) out.add(v);
    }
    return out;
}

function value(text: string, spec: FieldSpec): number | null {
    const named = spec.names?.indexOf(text) ?? -1;
    if (named >= 0) return named + (spec.namesFrom ?? 0);
    if (!/^\d+$/.test(text)) return null;
    const n = Number(text);
    return n >= spec.min && n <= spec.max ? n : null;
}

function dayMatches(c: Cron, d: Date): boolean {
    const dom = c.days.has(d.getUTCDate());
    const dow = c.weekdays.has(d.getUTCDay());
    if (c.daysRestricted && c.weekdaysRestricted) return dom || dow;
    return dom && dow;
}

/** The next firings strictly after `after`, in UTC minutes. */
export function nextRuns(c: Cron, after: Date, count = 1): Date[] {
    const out: Date[] = [];
    const t = new Date(after.getTime());
    t.setUTCSeconds(0, 0);
    t.setUTCMinutes(t.getUTCMinutes() + 1);
    const limit = after.getTime() + 5 * 366 * 24 * 3600 * 1000;
    while (out.length < count && t.getTime() < limit) {
        if (!c.months.has(t.getUTCMonth() + 1)) {
            t.setUTCMonth(t.getUTCMonth() + 1, 1);
            t.setUTCHours(0, 0);
        } else if (!dayMatches(c, t)) {
            t.setUTCDate(t.getUTCDate() + 1);
            t.setUTCHours(0, 0);
        } else if (!c.hours.has(t.getUTCHours())) {
            t.setUTCHours(t.getUTCHours() + 1, 0);
        } else if (!c.minutes.has(t.getUTCMinutes())) {
            t.setUTCMinutes(t.getUTCMinutes() + 1);
        } else {
            out.push(new Date(t.getTime()));
            t.setUTCMinutes(t.getUTCMinutes() + 1);
        }
    }
    return out;
}

/** A plain-English reading of common expressions, or null for the rest. */
export function describeCron(c: Cron): string | null {
    const [min, hour, dom, month, dow] = c.fields as [string, string, string, string, string];
    const single = (s: string) => /^\d+$/.test(s);
    const pad = (n: string) => n.padStart(2, '0');
    const allDays = dom === '*' && month === '*';

    if (min === '*' && hour === '*' && allDays && dow === '*') return 'Every minute';
    const everyMin = /^\*\/(\d+)$/.exec(min);
    if (everyMin && hour === '*' && allDays && dow === '*') return `Every ${everyMin[1]} minutes`;
    if (!single(min)) return null;

    if (hour === '*' && allDays && dow === '*')
        return min === '0' ? 'Every hour, on the hour' : `Every hour at :${pad(min)}`;
    const everyHour = /^\*\/(\d+)$/.exec(hour);
    if (everyHour && allDays && dow === '*') return `Every ${everyHour[1]} hours at :${pad(min)}`;
    if (!single(hour)) return null;

    const at = `at ${pad(hour)}:${pad(min)} UTC`;
    if (allDays && dow === '*') return `Every day ${at}`;
    if (allDays) {
        const days = weekdayText(c);
        return days ? `Every ${days} ${at}` : null;
    }
    if (single(dom) && dow === '*') {
        if (month === '*') return `On day ${dom} of every month ${at}`;
        if (c.months.size === 1) return `Every year on ${MONTH_NAMES[[...c.months][0]! - 1]} ${dom} ${at}`;
    }
    return null;
}

function weekdayText(c: Cron): string | null {
    const days = [...c.weekdays].sort();
    if (days.join() === '1,2,3,4,5') return 'weekday';
    if (days.join() === '0,6') return 'weekend day';
    if (days.length > 3) return null;
    return days.map((d) => DAY_NAMES[d]).join(', ');
}

export interface CronHint {
    error: string | null;
    description: string | null;
    next: Date | null;
}

export function cronHint(expr: string, now = new Date()): CronHint {
    const { cron, error } = parseCron(expr);
    if (!cron) return { error, description: null, next: null };
    return { error: null, description: describeCron(cron), next: nextRuns(cron, now)[0] ?? null };
}

/** "in 4m", "in 3h", "in 2d"; for times in the future. */
export function timeUntil(value: Date | string | null | undefined): string {
    if (!value) return '—';
    const t = typeof value === 'string' ? new Date(value).getTime() : value.getTime();
    if (Number.isNaN(t)) return String(value);
    const s = Math.round((t - Date.now()) / 1000);
    if (s <= 0) return 'now';
    if (s < 60) return `in ${s}s`;
    const m = Math.round(s / 60);
    if (m < 60) return `in ${m}m`;
    const h = Math.round(m / 60);
    if (h < 48) return `in ${h}h`;
    return `in ${Math.round(h / 24)}d`;
}

/** A UTC timestamp as "Mon 21 Dec, 09:00 UTC". */
export function formatUTC(value: Date | string): string {
    const d = typeof value === 'string' ? new Date(value) : value;
    return (
        d.toLocaleString('en-GB', {
            weekday: 'short',
            day: 'numeric',
            month: 'short',
            hour: '2-digit',
            minute: '2-digit',
            hour12: false,
            timeZone: 'UTC',
        }) + ' UTC'
    );
}
