<script setup lang="ts">
import { Form } from '@inertiajs/vue3';
import { Loader2 } from '@lucide/vue';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import AuthLayout from '@/layouts/AuthLayout.vue';

const transform = (data: Record<string, unknown>) => ({ ...data, remember: data.remember === 'on' || data.remember === true });
</script>

<template>
    <AuthLayout title="Welcome back" description="Sign in to your Tidepool dashboard.">
        <Form
            action="/login"
            method="post"
            :transform="transform"
            :reset-on-error="['password']"
            class="flex flex-col gap-4"
            #default="{ errors, processing }"
        >
            <Field label="Email" for="email" :error="errors.email">
                <Input
                    id="email"
                    name="email"
                    type="email"
                    autocomplete="email"
                    placeholder="you@example.com"
                    required
                    autofocus
                    :aria-invalid="!!errors.email"
                />
            </Field>
            <Field label="Password" for="password" :error="errors.password">
                <Input
                    id="password"
                    name="password"
                    type="password"
                    autocomplete="current-password"
                    placeholder="••••••••"
                    required
                    :aria-invalid="!!errors.password"
                />
            </Field>
            <label class="flex cursor-pointer items-center gap-2 text-sm text-muted-foreground select-none">
                <input
                    type="checkbox"
                    name="remember"
                    class="size-4 rounded border-input bg-surface-2 accent-[var(--brand-button)]"
                />
                Keep me signed in
            </label>
            <Button type="submit" size="lg" class="mt-2 w-full" :disabled="processing">
                <Loader2 v-if="processing" class="animate-spin" />
                Sign in
            </Button>
        </Form>
        <p class="text-center text-sm text-muted-foreground">
            Don't have an account?
            <Link href="/register" class="text-foreground underline underline-offset-4 hover:text-brand-text">Sign up</Link>
        </p>
    </AuthLayout>
</template>
