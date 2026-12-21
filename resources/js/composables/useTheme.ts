import { ref } from 'vue';

export type Theme = 'dark' | 'light';

function initial(): Theme {
    if (typeof document === 'undefined') return 'dark';
    return document.documentElement.classList.contains('dark') ? 'dark' : 'light';
}

/** The active colour theme. Dark is the default; the choice is kept in localStorage. */
export const theme = ref<Theme>(initial());

export function setTheme(next: Theme) {
    theme.value = next;
    document.documentElement.classList.toggle('dark', next === 'dark');
    try {
        localStorage.setItem('tidepool.theme', next);
    } catch {
        // Private mode: the theme just won't persist.
    }
}

export function useTheme() {
    return {
        theme,
        setTheme,
        toggle: () => setTheme(theme.value === 'dark' ? 'light' : 'dark'),
    };
}
