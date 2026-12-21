<script setup lang="ts">
import { Head, usePage } from '@inertiajs/vue3';
import { ArrowLeft } from '@lucide/vue';
import { computed } from 'vue';
import AppLogo from '@/components/AppLogo.vue';
import { Button } from '@/components/ui/button';
import type { SharedProps } from '@/types';

const props = defineProps<{ error: { status: number; message: string } }>();
const page = usePage<SharedProps>();

const title = computed(() => {
    switch (props.error.status) {
        case 401:
            return 'Sign in required';
        case 403:
            return 'Access denied';
        case 404:
            return 'Page not found';
        case 419:
            return 'Page expired';
        case 429:
            return 'Too many requests';
        case 503:
            return 'Down for maintenance';
        default:
            return props.error.status >= 500 ? 'Something went wrong' : 'Request failed';
    }
});

const detail = computed(() => {
    switch (props.error.status) {
        case 404:
            return "The page you're looking for doesn't exist, or the project was deleted.";
        case 419:
            return 'Your session expired. Refresh the page and try again.';
        case 403:
            return props.error.message || "You don't have access to this resource.";
        default:
            return props.error.status >= 500
                ? 'The server hit an error. It has been logged; try again in a moment.'
                : props.error.message;
    }
});

const home = computed(() => (page.props.auth?.user ? '/projects' : '/'));
</script>

<template>
    <Head :title="title" />
    <div class="relative flex min-h-dvh flex-col items-center justify-center gap-6 overflow-hidden bg-background px-6 text-center">
        <div class="absolute inset-0 bg-grid [mask-image:radial-gradient(ellipse_at_center,black_10%,transparent_65%)]" />
        <div class="relative flex flex-col items-center gap-5">
            <AppLogo />
            <p class="font-mono text-6xl font-medium tracking-tight text-brand-text tabular-nums">{{ error.status }}</p>
            <div class="flex flex-col gap-2">
                <h1 class="text-xl font-semibold tracking-tight">{{ title }}</h1>
                <p class="max-w-md text-sm text-muted-foreground">{{ detail }}</p>
            </div>
            <Button variant="outline" as-child>
                <Link :href="home"><ArrowLeft /> Back to {{ page.props.auth?.user ? 'projects' : 'home' }}</Link>
            </Button>
        </div>
    </div>
</template>
