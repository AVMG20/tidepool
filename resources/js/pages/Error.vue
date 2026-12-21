<script setup lang="ts">
import { Head, usePage } from '@inertiajs/vue3';
import { computed } from 'vue';
import DepthContours from '@/components/marketing/DepthContours.vue';
import MarketingHeader from '@/components/MarketingHeader.vue';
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
    <div class="min-h-dvh overflow-x-clip bg-background">
        <MarketingHeader />
        <main
            class="shell grid items-center gap-16 py-16 lg:min-h-[calc(100svh-3.5rem)] lg:grid-cols-[1fr_1.1fr] lg:gap-8 lg:py-0"
        >
            <div class="relative z-10">
                <h1
                    class="text-6xl leading-[0.95] font-semibold tracking-[-0.045em] text-balance sm:text-7xl xl:text-8xl"
                >
                    {{ title }}
                </h1>
                <p class="mt-8 max-w-md text-lg leading-8 text-foreground/80">{{ detail }}</p>
                <Button size="lg" as-child class="mt-10">
                    <Link :href="home">Back to {{ page.props.auth?.user ? 'projects' : 'home' }}</Link>
                </Button>
            </div>
            <DepthContours class="mx-auto w-full max-w-[calc(100svh-6rem)]">
                <p class="text-3xl font-medium tabular-nums sm:text-5xl">{{ error.status }}</p>
            </DepthContours>
        </main>
    </div>
</template>
