/// <reference types="vite/client" />

declare module '*.vue' {
    import type { DefineComponent } from 'vue';
    const component: DefineComponent<object, object, unknown>;
    export default component;
}

declare module '*.md?raw' {
    const content: string;
    export default content;
}

declare module 'vue' {
    interface GlobalComponents {
        Link: (typeof import('@inertiajs/vue3'))['Link'];
    }
}

export {};
