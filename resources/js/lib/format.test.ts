import { describe, expect, it } from 'vitest';
import { toCSV } from './format';

describe('toCSV', () => {
    it('keeps formula-like text from running in a spreadsheet', () => {
        const csv = toCSV(
            ['note', 'n'],
            [
                ['=HYPERLINK("https://evil","x")', -3],
                ['@SUM(A1)', 2],
                ['plain', 1],
            ],
        );
        expect(csv).toBe(`note,n\n"'=HYPERLINK(""https://evil"",""x"")",-3\n'@SUM(A1),2\nplain,1`);
    });
});
