<script lang="ts">
	import { untrack } from 'svelte';
	import { AppWindow, Bot, Network, X } from '@lucide/svelte';
	import { ApiError, api, unwrap } from '$lib/api';
	import PointsLabel from '$lib/components/domain/PointsLabel.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import AgentsMdHandoff from './AgentsMdHandoff.svelte';
	import { planNames, prefixFromHarness, takenNames } from './bulk';
	import { ChallengeChoices } from './challenge-choices.svelte';
	import ChallengePicker from './ChallengePicker.svelte';
	import CountStepper from './CountStepper.svelte';
	import HarnessChips from './HarnessChips.svelte';
	import ModelInput from './ModelInput.svelte';
	import {
		MAX_FLEET_CHALLENGES,
		MAX_FLEET_WORKERS,
		MAX_WORKER_PREFIX,
		MAX_WORKERS_PER_CHALLENGE,
		PANES_PER_WINDOW,
		WORKER_PREFIX_PATTERN,
		createSupervisor,
		fleetSummary,
		windowsFor,
		type SupervisorCreated
	} from './supervisors';

	/**
	 * Create a supervisor and its workers in one request: N workers for each picked challenge,
	 * each with a stored token. The result shows only the supervisor's AGENTS.md: the
	 * supervisor fetches its workers' files itself, so their tokens are never shown here.
	 */
	interface Props {
		open?: boolean;
		/** After a create. The result carries the supervisor's token: don't keep it. */
		onCreated?: (created: SupervisorCreated) => void;
	}

	let { open = $bindable(false), onCreated }: Props = $props();

	const choices = new ChallengeChoices();

	let phase = $state<'form' | 'results'>('form');
	let nameField = $state('');
	let nameTouched = $state(false);
	let harness = $state('');
	let model = $state('');
	let challengeIds = $state<string[]>([]);
	/** Workers per challenge, applied to all; `overrides` holds the ones changed per row. */
	let perChallenge = $state(1);
	let overrides = $state<Record<string, number>>({});
	let workerHarness = $state('');
	let workerModel = $state('');
	let prefixField = $state('');
	let prefixTouched = $state(false);
	let existing = $state.raw<string[]>([]);
	let busy = $state(false);
	let error = $state<string | null>(null);
	let fieldErrors = $state<Record<string, string>>({});
	let created = $state.raw<SupervisorCreated | null>(null);

	const taken = $derived(takenNames(existing));
	const defaultName = $derived(
		taken.has('supervisor') ? (planNames('supervisor', 1, taken)[0] ?? '') : 'supervisor'
	);
	const name = $derived(nameTouched ? nameField : defaultName);
	const prefix = $derived(prefixTouched ? prefixField : prefixFromHarness(workerHarness));

	const counts = $derived(challengeIds.map((id) => overrides[id] ?? perChallenge));
	const summary = $derived(fleetSummary(counts));
	const workerNames = $derived(
		prefixValid(prefix) ? planNames(prefix, summary.workers, taken) : []
	);
	/** Numbers skipped because the name is in use. */
	const skipped = $derived(
		workerNames.length ? Number(workerNames.at(-1)?.split('-').pop()) - workerNames.length : 0
	);

	const nameInvalid = $derived(name.trim().length < 1 || name.trim().length > 100);
	const nameError = $derived(
		fieldErrors.name ?? (name.trim().length > 100 ? 'At most 100 characters.' : undefined)
	);
	const prefixError = $derived(
		fieldErrors.worker_name_prefix ??
			(prefix && !prefixValid(prefix)
				? 'Letters, digits, dots, dashes and underscores; starts with a letter or digit.'
				: undefined)
	);
	const challengesError = $derived(
		challengeIds.length > MAX_FLEET_CHALLENGES
			? `At most ${MAX_FLEET_CHALLENGES} challenges.`
			: summary.workers > MAX_FLEET_WORKERS
				? `A supervisor has at most ${MAX_FLEET_WORKERS} active workers.`
				: challengeFieldError(fieldErrors)
	);
	// Only what the form checks itself: a server error clears when its field changes.
	const canSubmit = $derived(
		!nameInvalid &&
			prefixValid(prefix) &&
			challengeIds.length <= MAX_FLEET_CHALLENGES &&
			summary.workers <= MAX_FLEET_WORKERS &&
			!busy
	);

	function prefixValid(value: string): boolean {
		return value.length <= MAX_WORKER_PREFIX && WORKER_PREFIX_PATTERN.test(value);
	}

	/** Errors of `challenges` and `challenges[i].…`, as one line. */
	function challengeFieldError(errors: Record<string, string>): string | undefined {
		const messages = Object.entries(errors)
			.filter(([field]) => field.startsWith('challenges'))
			.map(([, message]) => message);
		return messages.length ? [...new Set(messages)].join(' ') : undefined;
	}

	/** Edited fields lose the server's error. */
	function edited(...fields: string[]) {
		if (!fields.some((f) => f in fieldErrors)) return;
		fieldErrors = Object.fromEntries(
			Object.entries(fieldErrors).filter(([f]) => !fields.includes(f))
		);
	}

	// A changed pick or count drops the server's errors about the challenges.
	$effect(() => {
		void counts;
		untrack(() => edited(...Object.keys(fieldErrors).filter((f) => f.startsWith('challenges'))));
	});

	/** Fields the form shows next to a control; any other error goes in the general line. */
	const SHOWN = [
		'name',
		'harness',
		'model',
		'worker_harness',
		'worker_model',
		'worker_name_prefix'
	];

	// A fresh form, and the names in use (archived agents included), whenever it opens.
	$effect(() => {
		if (!open) return;
		untrack(() => {
			if (phase !== 'form' || busy) return;
			nameField = '';
			nameTouched = false;
			harness = '';
			model = '';
			challengeIds = [];
			perChallenge = 1;
			overrides = {};
			workerHarness = '';
			workerModel = '';
			prefixField = '';
			prefixTouched = false;
			error = null;
			fieldErrors = {};
			void loadExisting();
		});
	});

	async function loadExisting() {
		try {
			const list = await unwrap(
				api.GET('/agents', { params: { query: { include_archived: true } } })
			);
			existing = list.items.map((a) => a.name);
		} catch {
			// Without the list the server still skips names in use; the preview may differ.
		}
	}

	function setPerChallenge(value: number) {
		// "Applied to all": a new default replaces the per-challenge changes.
		perChallenge = value;
		overrides = {};
	}

	function challengeName(id: string): string {
		return choices.find(id)?.name ?? 'Challenge';
	}

	/** First names, an ellipsis, and the last one. */
	const namePreview = $derived(
		workerNames.length <= 4
			? workerNames
			: [...workerNames.slice(0, 2), '…', ...workerNames.slice(-1)]
	);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (!canSubmit) return;
		busy = true;
		error = null;
		fieldErrors = {};
		try {
			const result = await createSupervisor({
				name: name.trim(),
				harness: harness.trim() || null,
				model: model.trim() || null,
				worker_harness: workerHarness.trim() || null,
				worker_model: workerModel.trim() || null,
				worker_name_prefix: prefix,
				challenges: challengeIds.map((id, i) => ({ challenge_id: id, count: counts[i] ?? 1 }))
			});
			created = result;
			phase = 'results';
			onCreated?.(result);
		} catch (e) {
			if (e instanceof ApiError && e.is('name-taken')) {
				fieldErrors = { name: 'Another agent already uses this name.' };
			} else if (e instanceof ApiError && e.is('validation')) {
				fieldErrors = e.fieldErrors;
				const other = Object.entries(e.fieldErrors).filter(
					([field]) => !SHOWN.includes(field) && !field.startsWith('challenges')
				);
				error = other.length ? other.map(([, m]) => m).join(' ') : null;
				if (!Object.keys(e.fieldErrors).length) error = e.message;
			} else {
				error = e instanceof Error ? e.message : 'Could not create the supervisor';
			}
		} finally {
			busy = false;
		}
	}

	/** Back to a blank form: the result carries the supervisor's token. */
	function forget() {
		phase = 'form';
		created = null;
	}

	function close() {
		open = false;
		forget();
	}

	function openChange(next: boolean) {
		if (!next && phase === 'results') forget();
	}

	const workerCountLabel = $derived(
		created
			? `${created.workers.length} ${created.workers.length === 1 ? 'worker' : 'workers'}`
			: ''
	);
</script>

<Dialog
	bind:open
	onOpenChange={openChange}
	title={phase === 'results' && created ? `Created ${created.supervisor.name}` : 'New supervisor'}
	description={phase === 'form'
		? 'Centrum creates the supervisor and its workers, each with its own token. You run the supervisor on your machine; it launches the workers in tmux and reports on them.'
		: undefined}
	size={phase === 'form' ? 'lg' : 'md'}
	dismissible={phase === 'form' && !busy}
>
	{#if phase === 'form'}
		<form id="create-supervisor" class="flex flex-col gap-5" onsubmit={submit} novalidate>
			<section class="flex flex-col gap-3" aria-labelledby="supervisor-heading">
				<h3
					id="supervisor-heading"
					class="flex items-center gap-1.5 text-xs font-medium text-muted"
				>
					<Network class="size-3.5 text-faint" />Supervisor
				</h3>
				<div class="grid grid-cols-3 gap-3">
					<Field label="Name" for="supervisor-name" error={nameError}>
						<Input
							id="supervisor-name"
							bind:value={
								() => name,
								(v) => {
									nameField = v ?? '';
									nameTouched = true;
									edited('name');
								}
							}
							placeholder="supervisor"
							maxlength={100}
							autocomplete="off"
							spellcheck={false}
							inputClass="font-mono"
							invalid={!!nameError}
						/>
					</Field>
					<Field label="Harness" for="supervisor-harness" optional error={fieldErrors.harness}>
						<Input
							id="supervisor-harness"
							bind:value={harness}
							placeholder="claude-code"
							maxlength={100}
							autocomplete="off"
							invalid={!!fieldErrors.harness}
						/>
					</Field>
					<Field label="Model" for="supervisor-model" optional error={fieldErrors.model}>
						<ModelInput id="supervisor-model" bind:value={model} invalid={!!fieldErrors.model} />
					</Field>
				</div>
				<HarnessChips bind:value={harness} class="-mt-1.5" />
			</section>

			<section
				class="flex flex-col gap-3 border-t border-border pt-4"
				aria-labelledby="workers-heading"
			>
				<h3 id="workers-heading" class="flex items-center gap-1.5 text-xs font-medium text-muted">
					<Bot class="size-3.5 text-faint" />Workers
				</h3>
				<div class="grid grid-cols-3 gap-3">
					<Field label="Harness" for="worker-harness" optional error={fieldErrors.worker_harness}>
						<Input
							id="worker-harness"
							bind:value={workerHarness}
							placeholder="claude-code"
							maxlength={100}
							autocomplete="off"
							invalid={!!fieldErrors.worker_harness}
						/>
					</Field>
					<Field label="Model" for="worker-model" optional error={fieldErrors.worker_model}>
						<ModelInput
							id="worker-model"
							bind:value={workerModel}
							invalid={!!fieldErrors.worker_model}
						/>
					</Field>
					<Field label="Name prefix" for="worker-prefix" error={prefixError}>
						<Input
							id="worker-prefix"
							bind:value={
								() => prefix,
								(v) => {
									prefixField = v ?? '';
									prefixTouched = true;
									edited('worker_name_prefix');
								}
							}
							placeholder="claude"
							maxlength={MAX_WORKER_PREFIX}
							autocomplete="off"
							spellcheck={false}
							inputClass="font-mono"
							invalid={!!prefixError}
						/>
					</Field>
				</div>
				<HarnessChips bind:value={workerHarness} class="-mt-1.5" />

				<div class="flex items-start gap-3">
					<Field
						label="Challenges"
						class="min-w-0 flex-1"
						error={challengesError}
						hint={challengeIds.length
							? undefined
							: 'With none, the supervisor starts empty; add workers later.'}
					>
						<ChallengePicker
							{choices}
							bind:value={challengeIds}
							multiple
							placeholder="Pick challenges"
							aria-label="Challenges"
						/>
					</Field>
					<Field label="Agents per challenge" for="per-challenge">
						<CountStepper
							id="per-challenge"
							bind:value={() => perChallenge, setPerChallenge}
							max={MAX_WORKERS_PER_CHALLENGE}
							label="Agents per challenge, 1 to {MAX_WORKERS_PER_CHALLENGE}, for every challenge"
							class="h-8 self-start"
						/>
					</Field>
				</div>

				{#if challengeIds.length}
					<ul
						class="-mt-1 flex max-h-56 flex-col overflow-y-auto rounded-md border border-border"
						aria-label="Workers per challenge"
					>
						{#each challengeIds as id (id)}
							{@const count = overrides[id] ?? perChallenge}
							{@const windows = windowsFor(count)}
							<li
								class="flex h-9 shrink-0 items-center gap-2 border-b border-border pr-1.5 pl-3 text-sm last:border-b-0"
							>
								<span class="min-w-0 flex-1 truncate text-fg">{challengeName(id)}</span>
								<PointsLabel points={choices.find(id)?.points} class="w-16 justify-end" />
								<span
									class="hidden w-20 items-center justify-end gap-1 text-2xs text-faint sm:flex"
									title="One tmux window holds {PANES_PER_WINDOW} workers"
								>
									{#if windows > 1}<AppWindow class="size-3" />{windows} windows{/if}
								</span>
								<CountStepper
									bind:value={() => count, (v) => (overrides[id] = v)}
									max={MAX_WORKERS_PER_CHALLENGE}
									size="xs"
									label="Workers for {challengeName(id)}"
								/>
								<Button
									variant="ghost"
									size="xs"
									icon={X}
									tooltip="Remove {challengeName(id)}"
									onclick={() => (challengeIds = challengeIds.filter((c) => c !== id))}
								/>
							</li>
						{/each}
					</ul>
				{/if}
			</section>

			<div
				class="flex flex-col gap-1.5 rounded-md border border-border bg-bg-subtle px-3 py-2.5 text-xs"
				aria-live="polite"
			>
				{#if summary.workers}
					<p class="flex items-center gap-1.5 font-medium text-fg">
						<AppWindow class="size-3.5 text-faint" />{summary.text}
					</p>
					{#if namePreview.length}
						<p class="flex flex-wrap items-center gap-1 text-muted">
							{#each namePreview as workerName, i (i)}
								{#if workerName === '…'}
									<span class="text-faint">…</span>
								{:else}
									<span
										class="inline-flex h-5 items-center rounded-sm bg-surface-active px-1.5 font-mono text-2xs text-fg"
									>
										{workerName}
									</span>
								{/if}
							{/each}
							{#if skipped > 0}
								<span class="ml-1 text-faint">
									Skips {skipped}
									{skipped === 1 ? 'name' : 'names'} in use.
								</span>
							{/if}
						</p>
					{/if}
					<p class="text-faint">
						One window per challenge, with a pane for each worker; a challenge with more than {PANES_PER_WINDOW}
						workers gets more windows.
					</p>
				{:else}
					<p class="text-muted">
						No workers yet: the supervisor starts empty. Add workers from its page, or ask it to.
					</p>
				{/if}
			</div>
			{#if error}<p role="alert" class="text-xs text-danger">{error}</p>{/if}
		</form>
	{:else if created}
		<div class="flex flex-col gap-4">
			<div class="flex min-w-0 items-center gap-2 text-xs">
				<Avatar
					name={created.supervisor.name}
					kind="agent"
					colorKey={created.supervisor.id}
					size="xs"
				/>
				<a
					href="/agents/{created.supervisor.id}"
					class="shrink-0 font-mono font-medium text-fg hover:underline"
				>
					{created.supervisor.name}
				</a>
				<span class="text-faint">·</span>
				<span class="text-muted">{workerCountLabel} created</span>
			</div>
			<AgentsMdHandoff
				agentName={created.supervisor.name}
				created={created.token}
				hint="Paste this into the agent you run as the supervisor, in a terminal on the machine where the workers should run. It needs tmux."
				warning="Contains the supervisor's token. Keep it private; you can copy it again from its page."
			/>
			<p class="text-xs text-muted">
				The supervisor's token can get every worker's token, so guard it like a password. The
				workers' tokens stay in Centrum: the supervisor gets each worker's AGENTS.md when it
				launches it.
			</p>
		</div>
	{/if}

	{#snippet footer()}
		{#if phase === 'form'}
			<Button variant="ghost" onclick={() => (open = false)}>Cancel</Button>
			<Button
				type="submit"
				form="create-supervisor"
				variant="primary"
				loading={busy}
				disabled={!canSubmit}
			>
				{summary.workers
					? `Create supervisor and ${summary.workers} ${summary.workers === 1 ? 'worker' : 'workers'}`
					: 'Create supervisor'}
			</Button>
		{:else}
			{#if created}
				<Button variant="ghost" href="/agents/{created.supervisor.id}" onclick={close}>
					Open supervisor
				</Button>
			{/if}
			<Button variant="primary" onclick={close}>Done</Button>
		{/if}
	{/snippet}
</Dialog>
