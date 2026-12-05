<script lang="ts">
	import type { Snippet } from 'svelte';
	import { ChevronRight, KeyRound, TriangleAlert } from '@lucide/svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import SegmentedControl from '$lib/components/ui/SegmentedControl.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';
	import { cn } from '$lib/utils';
	import {
		AUTH_MODES,
		USER_MODES,
		hostOf,
		type AuthMode,
		type IntegrationForm
	} from './integration';

	/**
	 * CTFd connection fields shared by "New competition" and Settings → Integrations.
	 * Credentials are write-only: stored ones are never shown, only reported as configured.
	 */
	interface Props {
		form: IntegrationForm;
		/** 422 field errors keyed relative to IntegrationInput (`base_url`, `credentials.token`…). */
		errors?: Record<string, string>;
		/** Auth mode of the credentials the server already stores (Settings), if any. */
		storedAuthMode?: AuthMode | null;
		/** Ask the server to clear stored credentials on save (`credentials: null`). */
		clearCredentials?: boolean;
		/** `provider-error` detail from the last attempt (connection or login failed). */
		providerError?: string | null;
		disabled?: boolean;
		idPrefix?: string;
		/** Whether the Advanced panel is open. */
		advancedOpen?: boolean;
		/** More fields at the end of the Advanced panel ("New competition": its tunnel). */
		advanced?: Snippet;
	}

	let {
		form = $bindable(),
		errors = {},
		storedAuthMode = null,
		clearCredentials = $bindable(false),
		providerError = null,
		disabled = false,
		idPrefix = 'integration',
		advancedOpen = $bindable(false),
		advanced
	}: Props = $props();

	const mode = $derived(AUTH_MODES.find((m) => m.value === form.auth_mode));
	/** Stored credentials apply only to the auth mode they were saved for. */
	const configured = $derived(
		!!storedAuthMode && storedAuthMode === form.auth_mode && form.auth_mode !== 'none'
	);
	const keepHint = $derived(
		!configured
			? undefined
			: clearCredentials
				? 'The stored credentials are removed on save. Enter new ones, or switch to Public.'
				: 'Leave blank to keep the stored credentials.'
	);
	const secretPlaceholder = $derived(
		configured && !clearCredentials ? '••••••••••••  configured' : undefined
	);
	const credentialError = $derived(errors['credentials']);

	/** Server field messages are fragments ("is required for …"): lead with the field name. */
	function fieldError(key: string, label: string): string | undefined {
		const message = errors[key];
		if (!message) return undefined;
		return /^[a-z]/.test(message)
			? `${label} ${message.replace(/auth_mode (\w+)/, '$1 authentication')}.`
			: message;
	}
</script>

{#snippet storedState()}
	{#if configured}
		{#if clearCredentials}
			<span class="flex items-center gap-1.5 text-xs text-warning">
				Cleared on save
				<button
					type="button"
					class="text-muted underline-offset-2 hover:text-fg hover:underline"
					onclick={() => (clearCredentials = false)}
				>
					Undo
				</button>
			</span>
		{:else}
			<span class="flex items-center gap-2">
				<Badge tone="success" icon={KeyRound}>Configured</Badge>
				<button
					type="button"
					class="text-xs text-muted underline-offset-2 hover:text-fg hover:underline"
					onclick={() => (clearCredentials = true)}
					{disabled}
				>
					Clear
				</button>
			</span>
		{/if}
	{/if}
{/snippet}

<div class="flex flex-col gap-4">
	<Field
		label="Instance URL"
		for="{idPrefix}-url"
		hint="The CTFd web address, e.g. https://ctf.example.org"
		error={fieldError('base_url', 'Instance URL')}
	>
		<Input
			id="{idPrefix}-url"
			type="url"
			inputmode="url"
			autocomplete="off"
			spellcheck={false}
			placeholder="https://ctf.example.org"
			bind:value={form.base_url}
			invalid={!!errors['base_url'] || !!providerError}
			inputClass="font-mono text-[12.5px] [font-variant-ligatures:none]"
			{disabled}
		/>
	</Field>

	<Field
		label="Authentication"
		hint={mode?.description}
		error={errors['auth_mode']}
		for="{idPrefix}-auth"
	>
		{#snippet aside()}{@render storedState()}{/snippet}
		<SegmentedControl
			aria-label="Authentication mode"
			options={AUTH_MODES.map((m) => ({
				value: m.value,
				label: m.value === 'none' ? 'Public' : m.label,
				disabled
			}))}
			value={form.auth_mode}
			onValueChange={(v) => (form.auth_mode = v as AuthMode)}
			size="md"
			class="self-start"
		/>
	</Field>

	{#if form.auth_mode === 'token'}
		<Field
			label="Access token"
			for="{idPrefix}-token"
			hint={keepHint ?? 'Stored encrypted. It is never shown again or given to agents.'}
			error={fieldError('credentials.token', 'Access token') ?? credentialError}
		>
			<Input
				id="{idPrefix}-token"
				type="password"
				autocomplete="off"
				spellcheck={false}
				placeholder={secretPlaceholder ?? 'ctfd_…'}
				bind:value={form.token}
				invalid={!!errors['credentials.token']}
				inputClass="font-mono text-[12.5px] [font-variant-ligatures:none]"
				{disabled}
			/>
		</Field>
	{:else if form.auth_mode === 'session'}
		<Field
			label="Session cookie"
			for="{idPrefix}-session"
			hint={keepHint ??
				'Value of the `session` cookie. Stored encrypted; it expires when CTFd ends the session.'}
			error={fieldError('credentials.session_cookie', 'Session cookie') ?? credentialError}
		>
			<Input
				id="{idPrefix}-session"
				type="password"
				autocomplete="off"
				spellcheck={false}
				placeholder={secretPlaceholder ?? 'session cookie value'}
				bind:value={form.session_cookie}
				invalid={!!errors['credentials.session_cookie']}
				inputClass="font-mono text-[12.5px] [font-variant-ligatures:none]"
				{disabled}
			/>
		</Field>
	{:else if form.auth_mode === 'password'}
		<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
			<Field
				label="Username"
				for="{idPrefix}-username"
				error={fieldError('credentials.username', 'Username') ?? credentialError}
			>
				<Input
					id="{idPrefix}-username"
					autocomplete="off"
					spellcheck={false}
					placeholder={configured && !clearCredentials ? 'configured' : 'CTFd username'}
					bind:value={form.username}
					invalid={!!errors['credentials.username']}
					{disabled}
				/>
			</Field>
			<Field
				label="Password"
				for="{idPrefix}-password"
				error={fieldError('credentials.password', 'Password')}
			>
				<Input
					id="{idPrefix}-password"
					type="password"
					autocomplete="new-password"
					placeholder={secretPlaceholder}
					bind:value={form.password}
					invalid={!!errors['credentials.password']}
					{disabled}
				/>
			</Field>
		</div>
		<p class="-mt-2 text-xs text-muted">
			{keepHint ??
				'Best effort: Centrum logs in through the CTFd login form and keeps the session.'}
		</p>
	{/if}

	{#if providerError}
		<div
			role="alert"
			class="flex items-start gap-2.5 rounded-md border border-danger/30 bg-danger/6 px-3 py-2.5"
		>
			<TriangleAlert class="mt-0.5 size-4 shrink-0 text-danger" />
			<div class="flex min-w-0 flex-col gap-0.5">
				<span class="text-sm font-medium text-fg">
					Could not connect{form.base_url ? ` to ${hostOf(form.base_url)}` : ''}
				</span>
				<span class="text-xs break-words text-muted">{providerError}</span>
			</div>
		</div>
	{/if}

	<div class="flex flex-col">
		<button
			type="button"
			class="-ml-1 flex h-7 items-center gap-1.5 self-start rounded-md px-1 text-xs font-medium text-muted focus-ring hover:text-fg"
			aria-expanded={advancedOpen}
			onclick={() => (advancedOpen = !advancedOpen)}
		>
			<ChevronRight class={cn('size-3.5 transition-transform', advancedOpen && 'rotate-90')} />
			Advanced
		</button>
		{#if advancedOpen}
			<div
				class="mt-2 grid grid-cols-1 gap-4 rounded-md border border-border px-3 py-3 sm:grid-cols-2"
			>
				<Field
					label="CTF mode"
					for="{idPrefix}-user-mode"
					hint={USER_MODES.find((m) => m.value === form.user_mode)?.description}
					error={errors['settings.user_mode']}
				>
					<Select
						id="{idPrefix}-user-mode"
						options={USER_MODES.map((m) => ({ value: m.value, label: m.label }))}
						value={form.user_mode}
						onValueChange={(v) => (form.user_mode = v as IntegrationForm['user_mode'])}
						size="md"
						{disabled}
					/>
				</Field>
				<Field
					label="TLS"
					for="{idPrefix}-tls"
					hint={form.verify_tls
						? 'Certificates are verified.'
						: 'Not verified: only for self-signed practice instances.'}
				>
					<div class="flex h-8 items-center">
						<Switch
							id="{idPrefix}-tls"
							bind:checked={form.verify_tls}
							label="Verify certificates"
							{disabled}
						/>
					</div>
				</Field>
				{#if advanced}
					<div class="flex flex-col gap-4 border-t border-border pt-4 sm:col-span-2">
						{@render advanced()}
					</div>
				{/if}
			</div>
		{/if}
	</div>
</div>
