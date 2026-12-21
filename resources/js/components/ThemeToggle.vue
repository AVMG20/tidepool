<script setup lang="ts">
import { Moon, Sun } from '@lucide/vue';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useTheme } from '@/composables/useTheme';

const { theme, toggle } = useTheme();
</script>

<template>
    <Tooltip>
        <TooltipTrigger as-child>
            <Button variant="ghost" size="icon-sm" :aria-label="`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`" @click="toggle">
                <Sun v-if="theme === 'dark'" />
                <Moon v-else />
            </Button>
        </TooltipTrigger>
        <TooltipContent>{{ theme === 'dark' ? 'Light theme' : 'Dark theme' }}</TooltipContent>
    </Tooltip>
</template>
