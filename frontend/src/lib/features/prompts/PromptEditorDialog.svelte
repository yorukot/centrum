<script lang="ts">
	import { Copy, Eye, Pencil, Star, StarOff, Trash2 } from '@lucide/svelte';
	import { ApiError, api, unwrap, type Schema } from '$lib/api';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Checkbox from '$lib/components/ui/Checkbox.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Markdown from '$lib/components/ui/Markdown.svelte';
	import SegmentedControl from '$lib/components/ui/SegmentedControl.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';
	import { cn } from '$lib/utils';
	import {
		copyPromptContent,
		DEFAULT_PROMPT_HINT,
		PROMPT_MAX_BYTES,
		promptBytes,
		setDefaultPrompt
	} from './prompts';

	type Prompt = Schema<'Prompt'>;

	/**
	 * Create a prompt (`promptId` null) or view and edit one. An existing prompt opens in
	 * Preview; new ones open in Edit. `mod+enter` saves.
	 */
	interface Props {
		open?: boolean;
		/** The prompt to edit; null creates a new one. */
		promptId?: string | null;
		onSaved?: (prompt: Prompt) => void;
		onDelete?: (prompt: Prompt) => void;
		/** The prompt became (or stopped being) the caller's default. */
		onDefaultChange?: (prompt: Prompt) => void;
	}

	let {
		open = $bindable(false),
		promptId = null,
		onSaved,
		onDelete,
		onDefaultChange
	}: Props = $props();

	let loaded = $state<Prompt | null>(null);
	let loading = $state(false);
	let loadError = $state<string | null>(null);
	let title = $state('');
	let content = $state('');
	let mode = $state<'edit' | 'preview'>('edit');
	let saving = $state(false);
	let error = $state<string | null>(null);
	let fieldErrors = $state<Record<string, string>>({});
	/** New prompt: "Use as your default". */
	let makeDefault = $state(false);
	let defaultBusy = $state(false);

	// Reset on every open; load the full prompt (the list only has an excerpt).
	$effect(() => {
		if (!open) return;
		const id = promptId;
		loaded = null;
		loadError = null;
		error = null;
		fieldErrors = {};
		saving = false;
		makeDefault = false;
		if (!id) {
			title = '';
			content = '';
			mode = 'edit';
			return;
		}
		loading = true;
		mode = 'preview';
		unwrap(api.GET('/prompts/{promptId}', { params: { path: { promptId: id } } }))
			.then((prompt) => {
				if (promptId !== id) return;
				loaded = prompt;
				title = prompt.title;
				content = prompt.content;
			})
			.catch((e) => (loadError = e instanceof Error ? e.message : 'Could not load the prompt'))
			.finally(() => (loading = false));
	});

	const bytes = $derived(promptBytes(content));
	const tooLarge = $derived(bytes > PROMPT_MAX_BYTES);
	const dirty = $derived(
		loaded ? title.trim() !== loaded.title || content !== loaded.content : !!title.trim()
	);
	const canSave = $derived(!!title.trim() && dirty && !tooLarge && !saving && !loading);

	async function save() {
		if (!canSave) return;
		saving = true;
		error = null;
		fieldErrors = {};
		try {
			const saved = loaded
				? await unwrap(
						api.PATCH('/prompts/{promptId}', {
							params: { path: { promptId: loaded.id } },
							body: { title: title.trim(), content }
						})
					)
				: await unwrap(
						api.POST('/prompts', {
							body: { title: title.trim(), content, is_default: makeDefault }
						})
					);
			onSaved?.(saved);
			open = false;
		} catch (e) {
			if (e instanceof ApiError && e.is('validation')) {
				fieldErrors = e.fieldErrors;
				if (!fieldErrors.title && !fieldErrors.content) error = e.message;
			} else if (e instanceof ApiError && e.status === 413) {
				fieldErrors = { content: 'The prompt is larger than 64 KiB.' };
			} else error = e instanceof Error ? e.message : 'Could not save the prompt';
		} finally {
			saving = false;
		}
	}

	async function toggleDefault() {
		if (!loaded || defaultBusy) return;
		defaultBusy = true;
		const saved = await setDefaultPrompt(loaded, !loaded.is_default);
		defaultBusy = false;
		if (!saved || !loaded) return;
		// Keep unsaved edits: only the flag changes here.
		loaded = { ...loaded, is_default: saved.is_default };
		onDefaultChange?.(saved);
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
			event.preventDefault();
			void save();
		}
	}

	function formatBytes(n: number): string {
		return n < 1024 ? `${n} B` : `${(n / 1024).toFixed(1)} KiB`;
	}
</script>

<Dialog bind:open title={promptId ? 'Prompt' : 'New prompt'} size="lg">
	{#if loading}
		<div class="flex flex-col gap-3">
			<Skeleton class="h-8 w-2/3" />
			<Skeleton class="h-48 w-full" />
		</div>
	{:else if loadError}
		<p role="alert" class="text-sm text-danger">{loadError}</p>
	{:else}
		<!-- svelte-ignore a11y_no_static_element_interactions -->
		<div class="flex flex-col gap-4" {onkeydown}>
			{#if loaded?.is_default}
				<p class="-mt-1 flex items-center gap-2 text-xs text-muted">
					<Badge tone="accent" icon={Star}>Your default</Badge>
					{DEFAULT_PROMPT_HINT}
				</p>
			{/if}
			<Field label="Title" for="prompt-title" error={fieldErrors.title}>
				<Input
					id="prompt-title"
					bind:value={title}
					maxlength={200}
					placeholder="e.g. Pwn solving playbook"
					invalid={!!fieldErrors.title}
					data-autofocus={promptId ? undefined : true}
				/>
			</Field>
			<div class="flex flex-col gap-1.5">
				<div class="flex items-center gap-2">
					<span class="text-xs font-medium text-fg">Content</span>
					<span class="text-2xs text-faint">Markdown</span>
					<span class="flex-1"></span>
					<span
						class={cn('tabular text-2xs', tooLarge ? 'text-danger' : 'text-faint')}
						title="Limit: 64 KiB"
					>
						{formatBytes(bytes)}
					</span>
					<SegmentedControl
						size="sm"
						aria-label="Editor mode"
						options={[
							{ value: 'edit', label: 'Edit', icon: Pencil },
							{ value: 'preview', label: 'Preview', icon: Eye }
						]}
						bind:value={() => mode, (v) => (mode = v as 'edit' | 'preview')}
					/>
				</div>
				{#if mode === 'edit'}
					<Textarea
						bind:value={content}
						minRows={12}
						maxRows={22}
						placeholder="Write the prompt in Markdown…"
						aria-label="Prompt content"
						class="font-mono text-[13px]"
						invalid={!!fieldErrors.content || tooLarge}
					/>
				{:else}
					<div
						class="max-h-[440px] min-h-[200px] overflow-y-auto rounded-md border border-border bg-bg-subtle px-4 py-3"
					>
						{#if content.trim()}
							<Markdown {content} class="text-sm" />
						{:else}
							<p class="text-sm text-faint">Nothing to preview</p>
						{/if}
					</div>
				{/if}
				{#if fieldErrors.content}
					<p role="alert" class="text-xs text-danger">{fieldErrors.content}</p>
				{:else if tooLarge}
					<p role="alert" class="text-xs text-danger">The prompt is larger than 64 KiB.</p>
				{/if}
			</div>
			{#if !promptId}
				<div class="flex flex-col gap-0.5">
					<Checkbox bind:checked={makeDefault} label="Use as your default for AGENTS.md" />
					<p class="pl-5.5 text-xs text-faint">
						{DEFAULT_PROMPT_HINT} It replaces your current default.
					</p>
				</div>
			{/if}
			{#if error}<p role="alert" class="text-xs text-danger">{error}</p>{/if}
		</div>
	{/if}
	{#snippet footer()}
		{#if loaded}
			<Button
				variant="ghost"
				icon={Trash2}
				class="mr-auto"
				onclick={() => {
					if (!loaded) return;
					const prompt = loaded;
					open = false;
					onDelete?.(prompt);
				}}
			>
				Delete
			</Button>
			<Button
				variant="ghost"
				icon={Copy}
				onclick={() => void copyPromptContent(title.trim() || 'prompt', content)}
			>
				Copy
			</Button>
			<Button
				variant="ghost"
				icon={loaded.is_default ? StarOff : Star}
				loading={defaultBusy}
				tooltip={loaded.is_default ? undefined : DEFAULT_PROMPT_HINT}
				onclick={toggleDefault}
			>
				{loaded.is_default ? 'Remove as your default' : 'Set as your default'}
			</Button>
		{/if}
		<Button variant="ghost" onclick={() => (open = false)}>Cancel</Button>
		<Button
			variant="primary"
			loading={saving}
			disabled={!canSave}
			tooltip={loaded ? 'Save changes' : 'Create prompt'}
			shortcut="mod+enter"
			onclick={save}
		>
			{loaded ? 'Save' : 'Create prompt'}
		</Button>
	{/snippet}
</Dialog>
