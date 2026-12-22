import { describe, expect, it } from 'vitest';
import type { Column, Table } from '@/types';
import { filtersFrom, parseInput, primaryKey, userOf } from './editor';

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

const column = (name: string, more: Partial<Column> = {}) =>
    ({ name, kind: 'text', primary_key: false, ...more }) as Column;
const table = (name: string, columns: Column[], system = false) =>
    ({ name, type: 'table', columns, system }) as unknown as Table;

describe('filtersFrom', () => {
    const sessions = table('_tp_sessions', [column('user_id'), column('token_hash', { secret: true })], true);

    it('reads REST-style filters on columns the table has', () => {
        const rules = filtersFrom('/project/x/editor/_tp_sessions?user_id=eq.a.b&view=hooks&nope=eq.1', sessions);
        expect(rules.map(({ column, op, value }) => [column, op, value])).toEqual([['user_id', 'eq', 'a.b']]);
    });

    it('leaves out secrets and unknown operators', () => {
        expect(filtersFrom('/x?token_hash=eq.1&user_id=nope.1', sessions)).toEqual([]);
        expect(filtersFrom('/x?user_id=eq.1', null)).toEqual([]);
    });
});

describe('userOf', () => {
    it('finds the user of a row by its table', () => {
        const users = table('users', [column('id', { system: true })]);
        expect(userOf(users, { id: 'u1', email: 'ada@example.com' })).toEqual({ id: 'u1', label: 'ada@example.com' });
        expect(userOf(table('_tp_sessions', [], true), { id: 's1', user_id: 'u1' })).toEqual({ id: 'u1', label: 'u1' });
        expect(userOf(table('todos', [column('user_id')]), { id: 't1', user_id: 'u1' })).toBeNull();
    });
});

it('does not use a masked key to tell rows apart', () => {
    expect(primaryKey(table('_tp_auth_codes', [column('code_hash', { primary_key: true, secret: true })], true))).toEqual([]);
});
