import { fileURLToPath, URL } from 'node:url';
import inertia from '@inertiajs/vite';
import tailwindcss from '@tailwindcss/vite';
import vue from '@vitejs/plugin-vue';
import laravel from 'laravel-vite-plugin';
import { defineConfig, lazyPlugins } from 'vite-plus';

export default defineConfig(({ isSsrBuild }) => ({
    lint: {
        ignorePatterns: [
            'public/**',
            'bootstrap/ssr/**',
            'storage/**',
            'packages/tidepool-js/dist/**',
            'resources/js/components/ui/**',
        ],
        options: { denyWarnings: false, typeAware: false, typeCheck: false },
    },
    fmt: {
        printWidth: 120,
        tabWidth: 4,
        singleQuote: true,
        ignorePatterns: ['**/*.md', 'resources/views/**', 'public/**', 'packages/tidepool-js/dist/**'],
    },
    test: {
        include: ['packages/tidepool-js/test/**/*.test.ts', 'resources/js/**/*.test.ts'],
    },
    resolve: {
        alias: {
            '@tidepool/js': fileURLToPath(new URL('./packages/tidepool-js/src/index.ts', import.meta.url)),
            '@docs': fileURLToPath(new URL('./resources/docs', import.meta.url)),
        },
    },
    plugins: lazyPlugins(() => [
        laravel({
            input: ['resources/css/app.css', 'resources/js/app.ts'],
            refresh: false,
            detectTls: false,
        }),
        inertia(),
        vue({ template: { transformAssetUrls: { base: null, includeAbsolute: false } } }),
        tailwindcss(),
    ]),
    build: {
        chunkSizeWarningLimit: 1500,
    },
    ssr: isSsrBuild ? { noExternal: true } : undefined,
    server: {
        host: 'localhost',
        watch: { ignored: ['**/storage/**'] },
    },
}));
