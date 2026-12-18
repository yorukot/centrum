<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { AppWindow, Bot, Network, Plus, X } from '@lucide/svelte';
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
		MAX_WORKER_GROUPS,
		MAX_WORKER_PREFIX,
		MAX_WORKERS_PER_CHALLENGE,
		PANES_PER_WINDOW,
		WORKER_PREFIX_PATTERN,
		createSupervisor,
		fleetSummary,
		type SupervisorCreated
	} from './supervisors';

	/**
	 * Create a supervisor and its workers in one request: every picked challenge gets the same
	 * worker groups (a harness, a model and a count each, such as 2 Claude Code and 2 Codex
	 * workers), each worker with a stored token. The result shows only the supervisor's
	 * AGENTS.md: the supervisor fetches its workers' files itself, so their tokens are never
	 * shown here.
	 */
	interface Props {
		open?: boolean;
		/** After a create. The result carries the supervisor's token: don't keep it. */
		onCreated?: (created: SupervisorCreated) => void;
	}

	let { open = $bindable(false), onCreated }: Props = $props();

	/** A worker group: `prefix` is null until it is edited, so it follows the harness. */
	interface Group {
		key: number;
		harness: string;
		model: string;
		count: number;
		prefix: string | null;
	}

	let groupKey = 0;
	function newGroup(): Group {
		return { key: groupKey++, harness: '', model: '', count: 1, prefix: null };
	}

	/** The groups' fields in the server's errors, with the column each is shown as. */
	const GROUP_FIELDS: Record<string, string> = {
		workers: 'Workers',
		'workers.harness': 'Harness',
		'workers.model': 'Model',
		'workers.count': 'Per challenge',
		'workers.name_prefix': 'Name prefix'
	};
	/** Fields the form shows next to a control; any other error goes in the general line. */
	const SHOWN = ['name', 'harness', 'model', 'challenge_ids', ...Object.keys(GROUP_FIELDS)];

	const choices = new ChallengeChoices();

	let phase = $state<'form' | 'results'>('form');
	let nameField = $state('');
	let nameTouched = $state(false);
	let harness = $state('');
	let model = $state('');
	let challengeIds = $state<string[]>([]);
	let groups = $state<Group[]>([newGroup()]);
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

	/** Every challenge gets every group: this many workers each. */
	const perChallenge = $derived(groups.reduce((sum, g) => sum + g.count, 0));
	const summary = $derived(fleetSummary(challengeIds.map(() => perChallenge)));
	const groupsValid = $derived(groups.every((g) => prefixValid(groupPrefix(g))));

	/**
	 * The workers' names in the server's order: challenge by challenge, group by group, each
	 * skipping the names in use and the ones planned before it. None over the limit: the form
	 * can't be sent then.
	 */
	const workerNames = $derived.by(() => {
		if (!groupsValid || summary.workers > MAX_FLEET_WORKERS) return [];
		// eslint-disable-next-line svelte/prefer-svelte-reactivity -- transient, local to the plan
		const used = new Set(taken);
		const names: string[] = [];
		for (const _id of challengeIds) {
			for (const group of groups) {
				for (const workerName of planNames(groupPrefix(group), group.count, used)) {
					used.add(workerName.toLowerCase());
					names.push(workerName);
				}
			}
		}
		return names;
	});
	/**
	 * Numbers skipped because the name is in use. A prefix gets its lowest free numbers, in
	 * order, so it skipped its highest number minus its names.
	 */
	const skipped = $derived.by(() => {
		// eslint-disable-next-line svelte/prefer-svelte-reactivity -- transient, local to the count
		const highest = new Map<string, number>();
		for (const workerName of workerNames) {
			const dash = workerName.lastIndexOf('-');
			highest.set(workerName.slice(0, dash).toLowerCase(), Number(workerName.slice(dash + 1)));
		}
		return [...highest.values()].reduce((sum, n) => sum + n, 0) - workerNames.length;
	});

	const nameInvalid = $derived(name.trim().length < 1 || name.trim().length > 100);
	const nameError = $derived(
		fieldErrors.name ?? (name.trim().length > 100 ? 'At most 100 characters.' : undefined)
	);
	const challengesError = $derived(
		challengeIds.length > MAX_FLEET_CHALLENGES
			? `At most ${MAX_FLEET_CHALLENGES} challenges.`
			: summary.workers > MAX_FLEET_WORKERS
				? `A supervisor has at most ${MAX_FLEET_WORKERS} active workers; this makes ${summary.workers}.`
				: fieldErrors.challenge_ids
	);
	/** The server's errors about the groups, under them all: they don't say which group. */
	const groupsErrors = $derived(
		Object.entries(fieldErrors)
			.filter(([field]) => field in GROUP_FIELDS)
			.map(([field, message]) => `${GROUP_FIELDS[field]}: ${message}`)
	);
	// Only what the form checks itself: a server error clears when its field changes.
	const canSubmit = $derived(
		!nameInvalid &&
			groupsValid &&
			challengeIds.length <= MAX_FLEET_CHALLENGES &&
			summary.workers <= MAX_FLEET_WORKERS &&
			!busy
	);

	function groupPrefix(group: Group): string {
		return group.prefix ?? prefixFromHarness(group.harness);
	}

	function prefixValid(value: string): boolean {
		return value.length <= MAX_WORKER_PREFIX && WORKER_PREFIX_PATTERN.test(value);
	}

	function prefixError(group: Group): string | undefined {
		const prefix = groupPrefix(group);
		return prefix && !prefixValid(prefix)
			? 'Letters, digits, dots, dashes and underscores; starts with a letter or digit.'
			: undefined;
	}

	async function addGroup() {
		const group = newGroup();
		groups.push(group);
		await tick();
		document.getElementById(`worker-harness-${group.key}`)?.focus();
	}

	/** Edited fields lose the server's error. */
	function edited(...fields: string[]) {
		if (!fields.some((f) => f in fieldErrors)) return;
		fieldErrors = Object.fromEntries(
			Object.entries(fieldErrors).filter(([f]) => !fields.includes(f))
		);
	}

	// A changed group or pick drops the server's errors about the workers and challenges.
	$effect(() => {
		void [$state.snapshot(groups), [...challengeIds]];
		untrack(() => edited('challenge_ids', ...Object.keys(GROUP_FIELDS)));
	});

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
			groups = [newGroup()];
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

	function challengeName(id: string): string {
		return choices.find(id)?.name ?? 'Challenge';
	}

	/** The first challenge's names (up to 6), an ellipsis, and the last one. */
	const namePreview = $derived.by(() => {
		const head = workerNames.slice(0, Math.min(perChallenge, 6));
		return workerNames.length <= head.length + 1
			? workerNames
			: [...head, '…', ...workerNames.slice(-1)];
	});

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
				challenge_ids: challengeIds,
				workers: groups.map((g) => ({
					harness: g.harness.trim() || null,
					model: g.model.trim() || null,
					count: g.count,
					name_prefix: groupPrefix(g)
				}))
			});
			created = result;
			phase = 'results';
			onCreated?.(result);
		} catch (e) {
			if (e instanceof ApiError && e.is('name-taken')) {
				fieldErrors = { name: 'Another agent already uses this name.' };
			} else if (e instanceof ApiError && e.is('validation')) {
				fieldErrors = e.fieldErrors;
				const other = Object.entries(e.fieldErrors).filter(([field]) => !SHOWN.includes(field));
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
				<!-- One row per group; the columns line up across rows (subgrid). -->
				<div class="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto_minmax(0,1fr)_auto] gap-x-3">
					<div
						class="col-span-full mb-1.5 grid grid-cols-subgrid text-xs font-medium text-fg"
						aria-hidden="true"
					>
						<span>Harness <span class="font-normal text-faint">(optional)</span></span>
						<span>Model <span class="font-normal text-faint">(optional)</span></span>
						<span>Per challenge</span>
						<span>Name prefix</span>
					</div>
					<ul class="col-span-full grid grid-cols-subgrid gap-y-3" aria-label="Worker groups">
						{#each groups as group, i (group.key)}
							{@const n = i + 1}
							{@const groupPrefixError = prefixError(group)}
							<li class="col-span-full grid grid-cols-subgrid gap-y-1.5">
								<Input
									id="worker-harness-{group.key}"
									bind:value={group.harness}
									aria-label="Group {n} harness"
									placeholder="claude-code"
									maxlength={100}
									autocomplete="off"
								/>
								<div>
									<label for="worker-model-{group.key}" class="sr-only">Group {n} model</label>
									<ModelInput id="worker-model-{group.key}" bind:value={group.model} />
								</div>
								<CountStepper
									bind:value={group.count}
									max={MAX_WORKERS_PER_CHALLENGE}
									label="Group {n} workers per challenge, 1 to {MAX_WORKERS_PER_CHALLENGE}"
									class="h-8 justify-self-start"
								/>
								<Input
									bind:value={() => groupPrefix(group), (v) => (group.prefix = v)}
									aria-label="Group {n} name prefix"
									placeholder={prefixFromHarness(group.harness)}
									maxlength={MAX_WORKER_PREFIX}
									autocomplete="off"
									spellcheck={false}
									inputClass="font-mono"
									invalid={!!groupPrefixError}
								/>
								<Button
									variant="ghost"
									size="sm"
									icon={X}
									tooltip="Remove group {n}"
									disabled={groups.length === 1}
									class="self-center"
									onclick={() => (groups = groups.filter((g) => g.key !== group.key))}
								/>
								<HarnessChips bind:value={group.harness} class="col-span-3 self-start" />
								{#if groupPrefixError}
									<p class="col-span-2 text-xs text-danger" role="alert">{groupPrefixError}</p>
								{/if}
							</li>
						{/each}
					</ul>
				</div>
				{#if groupsErrors.length}
					<div role="alert" class="flex flex-col gap-0.5 text-xs text-danger">
						{#each groupsErrors as message (message)}<p>{message}</p>{/each}
					</div>
				{/if}
				<div class="-mt-1 flex items-center gap-2">
					<Button
						variant="ghost"
						size="xs"
						icon={Plus}
						disabled={groups.length >= MAX_WORKER_GROUPS}
						onclick={addGroup}
					>
						Add group
					</Button>
					{#if groups.length >= MAX_WORKER_GROUPS}
						<span class="text-xs text-faint">At most {MAX_WORKER_GROUPS} groups.</span>
					{/if}
				</div>

				<Field
					label="Challenges"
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

				{#if challengeIds.length}
					<ul
						class="-mt-1 flex max-h-56 flex-col overflow-y-auto rounded-md border border-border"
						aria-label="Picked challenges"
					>
						{#each challengeIds as id (id)}
							<li
								class="flex h-9 shrink-0 items-center gap-2 border-b border-border pr-1.5 pl-3 text-sm last:border-b-0"
							>
								<span class="min-w-0 flex-1 truncate text-fg">{challengeName(id)}</span>
								<PointsLabel points={choices.find(id)?.points} class="w-16 justify-end" />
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
						{#if challengeIds.length > 1}
							<span class="font-normal text-muted">· {perChallenge} on each challenge</span>
						{/if}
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
