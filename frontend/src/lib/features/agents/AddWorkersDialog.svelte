<script lang="ts">
	import { untrack } from 'svelte';
	import { AppWindow } from '@lucide/svelte';
	import { ApiError } from '$lib/api';
	import Button from '$lib/components/ui/Button.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import { toast } from '$lib/components/ui/toast';
	import type { Agent } from './agents';
	import { prefixOf } from './bulk';
	import { ChallengeChoices } from './challenge-choices.svelte';
	import ChallengePicker from './ChallengePicker.svelte';
	import CountStepper from './CountStepper.svelte';
	import HarnessChips from './HarnessChips.svelte';
	import ModelInput from './ModelInput.svelte';
	import {
		MAX_WORKER_PREFIX,
		MAX_WORKERS_PER_CHALLENGE,
		WORKER_PREFIX_PATTERN,
		addSupervisorWorkers,
		fleetSummary,
		type AddWorkersRequest
	} from './supervisors';

	/**
	 * "Add workers" on a supervisor's page (its owner only): N new workers on one challenge,
	 * each with a stored token. The supervisor launches them after its next check-in.
	 */
	interface Props {
		open?: boolean;
		supervisor: Agent;
		/** Its current workers: the defaults come from the newest one. */
		workers: readonly Agent[];
		onAdded?: (workers: Agent[]) => void;
	}

	let { open = $bindable(false), supervisor, workers, onAdded }: Props = $props();

	const choices = new ChallengeChoices();

	let challenge = $state<string[]>([]);
	let count = $state(1);
	let harness = $state('');
	let model = $state('');
	let prefix = $state('');
	let busy = $state(false);
	let error = $state<string | null>(null);
	let fieldErrors = $state<Record<string, string>>({});

	/** What the server uses for a field left empty: the newest worker's. */
	const newest = $derived(
		[...workers].sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at))[0]
	);
	const defaults = $derived({
		harness: newest?.harness ?? '',
		model: newest?.model ?? '',
		prefix: newest ? prefixOf(newest.name) : 'agent'
	});

	const challengeId = $derived(challenge[0] ?? null);
	const challengeName = $derived(
		challengeId ? (choices.find(challengeId)?.name ?? 'the challenge') : null
	);
	/** Workers the challenge already has from this supervisor. */
	const already = $derived(
		challengeId ? workers.filter((w) => w.assignment?.challenge_id === challengeId).length : 0
	);
	const after = $derived(fleetSummary([already + count]));
	const prefixInvalid = $derived(
		!!prefix.trim() &&
			(prefix.trim().length > MAX_WORKER_PREFIX || !WORKER_PREFIX_PATTERN.test(prefix.trim()))
	);
	const prefixError = $derived(
		fieldErrors.name_prefix ??
			(prefixInvalid
				? 'Letters, digits, dots, dashes and underscores; starts with a letter or digit.'
				: undefined)
	);
	// Only what the form checks itself: the server's errors clear on the next change.
	const canSubmit = $derived(!!challengeId && !prefixInvalid && !busy);
	$effect(() => {
		void [challenge, count, harness, model, prefix];
		untrack(() => {
			if (Object.keys(fieldErrors).length) fieldErrors = {};
		});
	});

	$effect(() => {
		if (!open) return;
		untrack(() => {
			if (busy) return;
			challenge = [];
			count = 1;
			harness = '';
			model = '';
			prefix = '';
			error = null;
			fieldErrors = {};
		});
	});

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (!canSubmit || !challengeId) return;
		busy = true;
		error = null;
		fieldErrors = {};
		// Empty fields are left out, so the server uses the newest worker's.
		const body: AddWorkersRequest = { challenge_id: challengeId, count };
		if (harness.trim()) body.harness = harness.trim();
		if (model.trim()) body.model = model.trim();
		if (prefix.trim()) body.name_prefix = prefix.trim();
		try {
			const added = await addSupervisorWorkers(supervisor.id, body);
			toast.success(
				`Added ${added.length} ${added.length === 1 ? 'worker' : 'workers'} to ${challengeName}`,
				{ description: `${supervisor.name} launches them after its next check-in.` }
			);
			open = false;
			onAdded?.(added);
		} catch (e) {
			if (e instanceof ApiError && e.is('validation') && Object.keys(e.fieldErrors).length) {
				fieldErrors = e.fieldErrors;
				const shown = ['challenge_id', 'harness', 'model', 'name_prefix'];
				const other = Object.entries(e.fieldErrors).filter(([field]) => !shown.includes(field));
				error = other.length ? other.map(([, m]) => m).join(' ') : null;
			} else {
				error = e instanceof Error ? e.message : 'Could not add workers';
			}
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	bind:open
	title="Add workers to {supervisor.name}"
	description="Centrum creates the workers and their tokens; {supervisor.name} launches them after its next check-in."
	dismissible={!busy}
>
	<form id="add-workers" class="flex flex-col gap-4" onsubmit={submit} novalidate>
		<div class="grid grid-cols-[1fr_auto] items-start gap-3">
			<Field label="Challenge" error={fieldErrors.challenge_id}>
				<ChallengePicker
					{choices}
					bind:value={challenge}
					placeholder="Pick a challenge"
					aria-label="Challenge"
				/>
			</Field>
			<Field label="How many" for="add-count">
				<CountStepper
					id="add-count"
					bind:value={count}
					max={MAX_WORKERS_PER_CHALLENGE}
					label="How many workers"
					class="h-8"
				/>
			</Field>
		</div>

		<div class="grid grid-cols-3 gap-3">
			<Field label="Harness" for="add-harness" optional error={fieldErrors.harness}>
				<Input
					id="add-harness"
					bind:value={harness}
					placeholder={defaults.harness || 'claude-code'}
					maxlength={100}
					autocomplete="off"
					invalid={!!fieldErrors.harness}
				/>
			</Field>
			<Field label="Model" for="add-model" optional error={fieldErrors.model}>
				<ModelInput
					id="add-model"
					bind:value={model}
					placeholder={defaults.model || undefined}
					invalid={!!fieldErrors.model}
				/>
			</Field>
			<Field label="Name prefix" for="add-prefix" optional error={prefixError}>
				<Input
					id="add-prefix"
					bind:value={prefix}
					placeholder={defaults.prefix}
					maxlength={MAX_WORKER_PREFIX}
					autocomplete="off"
					spellcheck={false}
					inputClass="font-mono"
					invalid={!!prefixError}
				/>
			</Field>
		</div>
		<HarnessChips bind:value={harness} class="-mt-2" />
		<p class="-mt-2 text-xs text-muted">
			{newest
				? `Empty fields copy ${newest.name}, the newest worker.`
				: 'Empty fields use the defaults shown.'}
		</p>

		{#if challengeId}
			<p
				class="flex items-center gap-1.5 rounded-md border border-border bg-bg-subtle px-3 py-2 text-xs text-fg"
				aria-live="polite"
			>
				<AppWindow class="size-3.5 shrink-0 text-faint" />
				<span>
					{challengeName} then has {after.text}{already ? ` (${already} already there)` : ''}.
				</span>
			</p>
		{/if}
		{#if error}<p role="alert" class="text-xs text-danger">{error}</p>{/if}
	</form>

	{#snippet footer()}
		<Button variant="ghost" onclick={() => (open = false)}>Cancel</Button>
		<Button type="submit" form="add-workers" variant="primary" loading={busy} disabled={!canSubmit}>
			Add {count}
			{count === 1 ? 'worker' : 'workers'}
		</Button>
	{/snippet}
</Dialog>
