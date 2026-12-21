import '@fontsource-variable/inter';
import '@fontsource-variable/jetbrains-mono';
import 'vue-sonner/style.css';
import '../css/app.css';

import { createInertiaApp, Link } from '@inertiajs/vue3';
import { createApp, h, Fragment } from 'vue';
import ConfirmDialog from '@/components/ConfirmDialog.vue';
import { Toaster } from '@/components/ui/sonner';
import { TooltipProvider } from '@/components/ui/tooltip';
import { theme } from '@/composables/useTheme';

void createInertiaApp({
    serverHead: true,
    progress: { color: '#3ecf8e', showSpinner: false },
    setup({ el, App, props, plugin }) {
        createApp({
            render: () =>
                h(TooltipProvider, { delayDuration: 150 }, () =>
                    h(Fragment, [
                        h(App, props),
                        h(Toaster, { theme: theme.value, position: 'bottom-right', closeButton: true }),
                        h(ConfirmDialog),
                    ]),
                ),
        })
            .use(plugin)
            .component('Link', Link)
            .mount(el!);
    },
});
