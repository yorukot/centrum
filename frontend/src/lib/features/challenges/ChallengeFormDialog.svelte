<script lang="ts">
	import { ApiError, api, unwrap, type Schema } from '$lib/api';
	import Button from '$lib/components/ui/Button.svelte';
	import Combobox from '$lib/components/ui/combobox/Combobox.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';

	/**
	 * Create a local challenge (POST /competitions/{id}/challenges) or edit the provider-owned
	 * fields of a local one (PATCH /challenges/{id}, only allowed when `is_local`).
	 */
	interface Props {
		open?: boolean;
		competitionId: string;
		/** Existing categories (suggestions); a new one can be typed. */
		categories: string[];
		/** Edit this challenge instead of creating one. */
		challenge?: Schema<'Challenge'> | null;
		/** Preselected category for new challenges. */
		defaultCategory?: string | null;
		onSaved?: (challenge: Schema<'Challenge'>) => void;
	}

	let {
		open = $bindable(false),
		competitionId,
		categories,
		challenge = null,
		defaultCategory = null,
		onSaved
	}: Props = $props();

	let name = $state('');
	let category = $state('');
	let newCategory = $state('');
	let points = $state<number | string>('');
	let description = $state('');
	let connection = $state('');
	let tags = $state('');
	let busy = $state(false);
	let errors = $state<Record<string, string>>({});
	let formError = $state<string | null>(null);

	$effect(() => {
		if (!open) return;
		name = challenge?.name ?? '';
		category = challenge?.category ?? defaultCategory ?? categories[0] ?? '';
		newCategory = '';
		points = challenge?.points ?? '';
		description = challenge?.description ?? '';
		connection = challenge?.connection_info ?? '';
		tags = challenge?.tags.join(', ') ?? '';
		errors = {};
		formError = null;
	});

	const NEW = '__new__';
	const categoryOptions = $derived([
		...categories.map((c) => ({ value: c, label: c })),
		{ value: NEW, label: 'New category…' }
	]);
	const finalCategory = $derived(
		category === NEW || categories.length === 0 ? newCategory.trim() : category
	);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		busy = true;
		errors = {};
		formError = null;
		const body = {
			name: name.trim(),
			category: finalCategory,
			points: Number(points) || 0,
			description,
			connection_info: connection,
			tags: tags
				.split(',')
				.map((t) => t.trim())
				.filter(Boolean)
		};
		try {
			const saved = challenge
				? await unwrap(
						api.PATCH('/challenges/{challengeId}', {
							params: { path: { challengeId: challenge.id } },
							body
						})
					)
				: await unwrap(
						api.POST('/competitions/{competitionId}/challenges', {
							params: { path: { competitionId } },
							body
						})
					);
			open = false;
			onSaved?.(saved);
		} catch (e) {
			if (e instanceof ApiError && e.is('validation')) errors = e.fieldErrors;
			else formError = e instanceof Error ? e.message : 'Could not save';
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	bind:open
	title={challenge ? 'Edit challenge' : 'New challenge'}
	description={challenge
		? 'Local challenge: these fields are owned by Centrum.'
		: 'A local challenge owned by Centrum. Provider sync never touches it.'}
	size="lg"
>
	<form id="challenge-form" class="flex flex-col gap-4" onsubmit={submit}>
		<Field label="Name" for="ch-name" error={errors.name}>
			<Input id="ch-name" bind:value={name} placeholder="Heap of Trouble" invalid={!!errors.name} />
		</Field>
		<div class="grid grid-cols-[1fr_120px] gap-3">
			<Field label="Category" for="ch-category" error={errors.category}>
				{#if categories.length}
					<div class="flex gap-2">
						<Combobox
							options={categoryOptions}
							bind:value={category}
							placeholder="Category"
							searchPlaceholder="Find a category…"
							class="min-w-0 flex-1"
						/>
						{#if category === NEW}
							<Input bind:value={newCategory} placeholder="e.g. Hardware" class="flex-1" />
						{/if}
					</div>
				{:else}
					<Input id="ch-category" bind:value={newCategory} placeholder="Web, Pwn, Crypto…" />
				{/if}
			</Field>
			<Field label="Points" for="ch-points" error={errors.points}>
				<Input
					id="ch-points"
					type="number"
					min={0}
					bind:value={points}
					placeholder="0"
					inputClass="tabular"
				/>
			</Field>
		</div>
		<Field label="Description" for="ch-desc" optional hint="Markdown." error={errors.description}>
			<Textarea id="ch-desc" bind:value={description} minRows={4} maxRows={14} />
		</Field>
		<Field label="Connection info" for="ch-conn" optional error={errors.connection_info}>
			<Input
				id="ch-conn"
				bind:value={connection}
				placeholder="nc host 31337"
				inputClass="font-mono text-xs"
			/>
		</Field>
		<Field label="Tags" for="ch-tags" optional hint="Comma separated." error={errors.tags}>
			<Input id="ch-tags" bind:value={tags} placeholder="heap, glibc" />
		</Field>
		{#if formError}<p role="alert" class="text-xs text-danger">{formError}</p>{/if}
	</form>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (open = false)}>Cancel</Button>
		<Button
			type="submit"
			form="challenge-form"
			variant="primary"
			loading={busy}
			disabled={!name.trim() || !finalCategory}
		>
			{challenge ? 'Save' : 'Create challenge'}
		</Button>
	{/snippet}
</Dialog>
