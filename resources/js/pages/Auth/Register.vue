<script setup lang="ts">
import { Form } from '@inertiajs/vue3';
import { Loader2 } from '@lucide/vue';
import Field from '@/components/Field.vue';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import AuthLayout from '@/layouts/AuthLayout.vue';
</script>

<template>
    <AuthLayout title="Create your account" description="Start a project in seconds. Your first database is one click away.">
        <Form
            action="/register"
            method="post"
            :reset-on-error="['password', 'password_confirmation']"
            class="flex flex-col gap-4"
            #default="{ errors, processing }"
        >
            <Field label="Name" for="name" :error="errors.name">
                <Input id="name" name="name" autocomplete="name" placeholder="Ada Lovelace" required autofocus :aria-invalid="!!errors.name" />
            </Field>
            <Field label="Email" for="email" :error="errors.email">
                <Input
                    id="email"
                    name="email"
                    type="email"
                    autocomplete="email"
                    placeholder="you@example.com"
                    required
                    :aria-invalid="!!errors.email"
                />
            </Field>
            <Field label="Password" for="password" :error="errors.password" hint="At least 8 characters.">
                <Input
                    id="password"
                    name="password"
                    type="password"
                    autocomplete="new-password"
                    minlength="8"
                    required
                    :aria-invalid="!!errors.password"
                />
            </Field>
            <Field label="Confirm password" for="password_confirmation" :error="errors.password_confirmation">
                <Input
                    id="password_confirmation"
                    name="password_confirmation"
                    type="password"
                    autocomplete="new-password"
                    required
                    :aria-invalid="!!errors.password_confirmation"
                />
            </Field>
            <Button type="submit" size="lg" class="mt-2 w-full" :disabled="processing">
                <Loader2 v-if="processing" class="animate-spin" />
                Create account
            </Button>
        </Form>
        <p class="text-center text-sm text-muted-foreground">
            Already have an account?
            <Link href="/login" class="text-foreground underline underline-offset-4 hover:text-brand-text">Sign in</Link>
        </p>
    </AuthLayout>
</template>
