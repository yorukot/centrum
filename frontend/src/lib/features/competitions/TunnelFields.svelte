<script lang="ts">
	import { FileUp, KeyRound } from '@lucide/svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import SegmentedControl from '$lib/components/ui/SegmentedControl.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';
	import {
		MAX_CONF_LENGTH,
		TUNNEL_KINDS,
		TUNNEL_KIND_LABEL,
		fieldMessage,
		isRequiredField,
		noTunnelClears,
		storedField,
		type TunnelClears,
		type TunnelConfigForm,
		type TunnelField,
		type TunnelKind,
		type TunnelSummary
	} from './tunnel';

	/**
	 * A tunnel's kind and the config fields of that kind, shared by TunnelDialog and "New
	 * competition". Configs are write-only: on edit (`stored`), every field starts blank and
	 * blank keeps the stored value; an optional one can be cleared, as IntegrationFields does.
	 */
	interface Props {
		kind: TunnelKind;
		form: TunnelConfigForm;
		/** Fields to clear on save (edit only). */
		clears?: TunnelClears;
		/** The stored config's summary when editing; the kind is then fixed. */
		stored?: TunnelSummary | null;
		/** 422 field errors keyed by config field (`conf`, `url`…), plus `kind`. */
		errors?: Record<string, string>;
		disabled?: boolean;
		idPrefix?: string;
	}

	let {
		kind = $bindable(),
		form = $bindable(),
		clears = $bindable(noTunnelClears()),
		stored = null,
		errors = {},
		disabled = false,
		idPrefix = 'tunnel'
	}: Props = $props();

	const LABEL: Record<TunnelField, string> = $derived({
		conf: kind === 'wireguard' ? 'WireGuard config' : 'OpenVPN config',
		username: 'Username',
		password: 'Password',
		url: kind === 'ssh' ? 'SSH address' : 'Proxy URL',
		private_key: 'Private key',
		host_key: 'Host key'
	});

	/** What the field takes, for a new config. */
	const HINT: Record<TunnelField, string> = $derived({
		conf:
			kind === 'wireguard'
				? 'Paste it or load the file. PreUp, PostUp, PreDown and PostDown are refused, and every peer needs an Endpoint.'
				: 'Certificates and keys inline. File references, scripts, plugin, fragment, dev tap and compress lz4 are refused.',
		username: '',
		password: kind === 'ssh' ? 'When the host takes a password instead of a key.' : '',
		url:
			kind === 'ssh'
				? 'ssh://user@host:port. A password goes in Password, not in the address.'
				: kind === 'socks5'
					? 'socks5://host:port, with user:password@ before the host when the proxy asks for them.'
					: 'http:// or https://, with user:password@ before the host when the proxy asks for them.',
		private_key: 'OpenSSH or PEM, without a passphrase.',
		host_key:
			'An authorized_keys or known_hosts line. Left blank, Centrum reads the host’s key on save and pins it.'
	});

	const PLACEHOLDER: Partial<Record<TunnelField, string>> = $derived({
		url:
			kind === 'ssh'
				? 'ssh://user@jump.example.org:22'
				: kind === 'socks5'
					? 'socks5://proxy.example.org:1080'
					: 'http://proxy.example.org:3128',
		private_key: '-----BEGIN OPENSSH PRIVATE KEY-----',
		host_key: 'ssh-ed25519 AAAA…'
	});

	/** Whether the stored config has the field: true, false, or null when unknown. */
	function has(field: TunnelField): boolean | null {
		return stored ? storedField(kind, stored, field) : false;
	}

	function hint(field: TunnelField): string | undefined {
		if (!stored || has(field) === false) return HINT[field] || undefined;
		if (clears[field])
			return field === 'host_key'
				? 'Removed on save: Centrum reads the host’s key again and pins it.'
				: 'Removed on save.';
		if (field === 'host_key' && stored.host_key_fingerprint)
			return `Pinned: ${stored.host_key_fingerprint}. Leave blank to keep it.`;
		return has(field)
			? 'Leave blank to keep the stored value.'
			: 'Leave blank to keep what is stored.';
	}

	function placeholder(field: TunnelField): string | undefined {
		if (has(field) === true && !clears[field])
			return field === 'conf'
				? 'Stored. Paste or load a new config to replace it.'
				: '••••••••  configured';
		return PLACEHOLDER[field];
	}

	function error(field: TunnelField): string | undefined {
		return fieldMessage(errors[field], LABEL[field]);
	}

	function clear(field: TunnelField, value: boolean) {
		clears[field] = value;
		if (value) form[field] = '';
	}

	// --- loading a .conf or .ovpn, read in the browser (nothing is uploaded) -----------------
	let fileInput = $state<HTMLInputElement | null>(null);
	let fileError = $state<string | null>(null);

	async function loadFile(event: Event & { currentTarget: HTMLInputElement }) {
		const input = event.currentTarget;
		const file = input.files?.[0];
		input.value = ''; // the same file can be picked again
		if (!file) return;
		if (file.size > MAX_CONF_LENGTH) {
			fileError = `${file.name} is larger than 64 KB: it isn’t a ${TUNNEL_KIND_LABEL[kind]} config.`;
			return;
		}
		fileError = null;
		form.conf = await file.text();
	}

	const kindHint = $derived(TUNNEL_KINDS.find((k) => k.value === kind)?.description);
</script>

{#snippet storedState(field: TunnelField)}
	{#if stored && has(field) !== false}
		{#if clears[field]}
			<span class="flex items-center gap-1.5 text-xs text-warning">
				Cleared on save
				<button
					type="button"
					class="text-muted underline-offset-2 hover:text-fg hover:underline"
					onclick={() => clear(field, false)}
				>
					Undo
				</button>
			</span>
		{:else}
			<span class="flex items-center gap-2">
				{#if has(field)}<Badge tone="success" icon={KeyRound}>Configured</Badge>{/if}
				{#if !isRequiredField(field)}
					<button
						type="button"
						class="text-xs text-muted underline-offset-2 hover:text-fg hover:underline"
						onclick={() => clear(field, true)}
						{disabled}
					>
						Clear
					</button>
				{/if}
			</span>
		{/if}
	{/if}
{/snippet}

{#snippet textField(field: TunnelField, secret = false)}
	<Field
		label={LABEL[field]}
		for="{idPrefix}-{field}"
		hint={hint(field)}
		error={error(field)}
		optional={!isRequiredField(field) && !stored}
	>
		{#snippet aside()}{@render storedState(field)}{/snippet}
		<Input
			id="{idPrefix}-{field}"
			type={secret ? 'password' : 'text'}
			autocomplete={secret ? 'new-password' : 'off'}
			spellcheck={false}
			placeholder={placeholder(field)}
			bind:value={form[field]}
			invalid={!!errors[field]}
			inputClass={secret ? undefined : 'font-mono text-[12.5px] [font-variant-ligatures:none]'}
			disabled={disabled || clears[field]}
		/>
	</Field>
{/snippet}

<div class="flex flex-col gap-4">
	<Field
		label="Kind"
		for="{idPrefix}-kind"
		hint={stored ? undefined : kindHint}
		error={errors['kind']}
	>
		{#if stored}
			<span class="flex h-8 items-center gap-2 text-sm text-fg">
				{TUNNEL_KIND_LABEL[kind]}
				<span class="text-xs text-faint">The kind can’t change: add another tunnel instead.</span>
			</span>
		{:else}
			<SegmentedControl
				aria-label="Tunnel kind"
				options={TUNNEL_KINDS.map((k) => ({ value: k.value, label: k.label, disabled }))}
				value={kind}
				onValueChange={(v) => (kind = v as TunnelKind)}
				size="md"
				class="self-start"
			/>
		{/if}
	</Field>

	{#if kind === 'wireguard' || kind === 'openvpn'}
		<Field
			label={LABEL.conf}
			for="{idPrefix}-conf"
			hint={hint('conf')}
			error={fileError ?? error('conf')}
		>
			{#snippet aside()}
				<span class="flex items-center gap-2">
					{@render storedState('conf')}
					<Button
						size="xs"
						variant="ghost"
						icon={FileUp}
						onclick={() => fileInput?.click()}
						{disabled}
					>
						Load file
					</Button>
				</span>
			{/snippet}
			<Textarea
				id="{idPrefix}-conf"
				bind:value={form.conf}
				minRows={6}
				maxRows={14}
				maxlength={MAX_CONF_LENGTH}
				spellcheck={false}
				autocomplete="off"
				placeholder={placeholder('conf') ?? (kind === 'wireguard' ? '[Interface]' : 'client')}
				invalid={!!errors['conf'] || !!fileError}
				oninput={() => (fileError = null)}
				class="font-mono text-[12px] [font-variant-ligatures:none]"
				{disabled}
			/>
			<input
				bind:this={fileInput}
				type="file"
				accept={kind === 'wireguard' ? '.conf,.txt' : '.ovpn,.conf,.txt'}
				class="hidden"
				onchange={loadFile}
			/>
		</Field>
	{/if}

	{#if kind === 'openvpn'}
		<div class="flex flex-col gap-1.5">
			<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
				{@render textField('username')}
				{@render textField('password', true)}
			</div>
			{#if !stored}
				<p class="text-xs text-muted">Only when the .ovpn has auth-user-pass.</p>
			{/if}
		</div>
	{:else if kind === 'ssh'}
		{@render textField('url')}
		<Field
			label={LABEL.private_key}
			for="{idPrefix}-private_key"
			hint={hint('private_key')}
			error={error('private_key')}
		>
			{#snippet aside()}{@render storedState('private_key')}{/snippet}
			<Textarea
				id="{idPrefix}-private_key"
				bind:value={form.private_key}
				minRows={3}
				maxRows={10}
				maxlength={16384}
				spellcheck={false}
				autocomplete="off"
				placeholder={placeholder('private_key')}
				invalid={!!errors['private_key']}
				class="font-mono text-[12px] [font-variant-ligatures:none]"
				disabled={disabled || clears.private_key}
			/>
		</Field>
		{@render textField('password', true)}
		{@render textField('host_key')}
	{:else if kind === 'socks5' || kind === 'http'}
		{@render textField('url')}
	{/if}
</div>
