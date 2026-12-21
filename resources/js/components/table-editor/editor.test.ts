import { describe, expect, it } from 'vitest';
import { parseInput } from './editor';

describe('parseInput', () => {
    it('keeps integers beyond 2^53 exact', () => {
        expect(parseInput('integer', '42')).toBe(42);
        expect(parseInput('integer', '9007199254740993')).toBe('9007199254740993');
    });

    it('refuses numbers JSON cannot carry', () => {
        expect(() => parseInput('real', 'Infinity')).toThrow('Enter a number');
        expect(() => parseInput('numeric', '1e400')).toThrow('Enter a number');
        expect(parseInput('real', '1.5')).toBe(1.5);
    });
});
