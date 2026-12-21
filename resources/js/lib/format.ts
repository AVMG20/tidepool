export function formatBytes(bytes: number | null | undefined, digits = 1): string {
    if (bytes === null || bytes === undefined || Number.isNaN(bytes)) return '—';
    if (bytes < 1024) return `${bytes} B`;
    const units = ['KB', 'MB', 'GB', 'TB'];
    let v = bytes / 1024;
    let i = 0;
    while (v >= 1024 && i < units.length - 1) {
        v /= 1024;
        i++;
    }
    return `${v.toFixed(v < 10 ? digits : 0)} ${units[i]}`;
}

export function formatNumber(n: number | null | undefined): string {
    if (n === null || n === undefined) return '—';
    return new Intl.NumberFormat('en-US').format(n);
}

export function formatDuration(ms: number | null | undefined): string {
    if (ms === null || ms === undefined) return '—';
    if (ms < 1) return `${(ms * 1000).toFixed(0)} µs`;
    if (ms < 1000) return `${ms.toFixed(ms < 10 ? 2 : 0)} ms`;
    return `${(ms / 1000).toFixed(2)} s`;
}

export function formatDate(value: string | null | undefined, withTime = true): string {
    if (!value) return '—';
    const d = new Date(value);
    if (Number.isNaN(d.getTime())) return value;
    return d.toLocaleString('en-US', {
        year: 'numeric',
        month: 'short',
        day: 'numeric',
        ...(withTime ? { hour: '2-digit', minute: '2-digit' } : {}),
    });
}

export function timeAgo(value: string | null | undefined): string {
    if (!value) return 'never';
    const d = new Date(value).getTime();
    if (Number.isNaN(d)) return value;
    const s = Math.round((Date.now() - d) / 1000);
    if (s < 5) return 'just now';
    if (s < 60) return `${s}s ago`;
    const m = Math.round(s / 60);
    if (m < 60) return `${m}m ago`;
    const h = Math.round(m / 60);
    if (h < 24) return `${h}h ago`;
    const days = Math.round(h / 24);
    if (days < 30) return `${days}d ago`;
    return formatDate(value, false);
}

/** Renders any cell value as a compact single-line string. */
export function cellText(value: unknown): string {
    if (value === null || value === undefined) return 'NULL';
    if (typeof value === 'string') return value;
    if (typeof value === 'number' || typeof value === 'boolean' || typeof value === 'bigint') return String(value);
    if (Array.isArray(value) && value.length > 8 && value.every((v) => typeof v === 'number')) {
        return `[${value
            .slice(0, 6)
            .map((v) => +(v as number).toFixed(4))
            .join(', ')}, … ${value.length} dims]`;
    }
    try {
        return JSON.stringify(value);
    } catch {
        return String(value);
    }
}

export function download(filename: string, content: string, type = 'text/plain') {
    const blob = new Blob([content], { type });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function toCSV(columns: string[], rows: unknown[][]): string {
    const esc = (v: unknown) => {
        if (v === null || v === undefined) return '';
        let s = typeof v === 'object' ? JSON.stringify(v) : String(v);
        // Text that a spreadsheet would run as a formula is kept as text.
        if (typeof v === 'string' && /^[=+\-@\t\r]/.test(s)) s = `'${s}`;
        return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
    };
    return [columns.map(esc).join(','), ...rows.map((r) => r.map(esc).join(','))].join('\n');
}

export function pluralize(n: number, one: string, many = `${one}s`): string {
    return `${formatNumber(n)} ${n === 1 ? one : many}`;
}
