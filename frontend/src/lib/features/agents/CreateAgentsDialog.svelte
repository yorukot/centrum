<script lang="ts">
	import { untrack } from 'svelte';
	import { ArrowRight, Check, Flag, X } from '@lucide/svelte';
	import { api, unwrap } from '$lib/api';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Spinner from '$lib/components/ui/Spinner.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';
	import { toast } from '$lib/components/ui/toast';
	import { cn } from '$lib/utils';
	import AgentsMdHandoff from './AgentsMdHandoff.svelte';
	import AgentsMdResults from './AgentsMdResults.svelte';
	import {
		MAX_BULK,
		assignmentFor,
		cleanPrefix,
		createAgents,
		planNames,
		prefixFromHarness,
		prefixOf,
		takenNames,
		type CreateResult
	} from './bulk';
	import { ChallengeChoices } from './challenge-choices.svelte';
	import ChallengePicker from './ChallengePicker.svelte';
	import HarnessChips from './HarnessChips.svelte';

	/**
	 * Create one agent or many (up to 50), each with its first token, optionally assigned to
	 * challenges: one challenge is shared by all, several are assigned round-robin (agent i
	 * gets challenge i mod n). Names are `<prefix>-1…N` (skipping names already used).
	 *
	 * The result stays in the dialog: one agent shows "Copy AGENTS.md" (the file carries the
	 * token); several are listed with a copy button each and "Download all (.zip)".
	 */
	interface Props {
		open?: boolean;
		/**
		 * Preselected challenges, applied each time the dialog opens. One: every agent goes
		 * there (default 1 agent). Several: one agent per challenge (count = N, round-robin).
		 */
		challengeIds?: string[];
		/**
		 * After a run, with every attempt (successful or not). The results carry the tokens and
		 * AGENTS.md copies: use them, don't keep them (the dialog drops its own on close).
		 */
		onCreated?: (results: CreateResult[]) => void;
	}

	let { open = $bindable(false), challengeIds = [], onCreated }: Props = $props();

	type Phase = 'form' | 'running' | 'results';

	const choices = new ChallengeChoices();

	let phase = $state<Phase>('form');
	let countInput = $state<number | string | null>(1);
	let harness = $state('');
	let model = $state('');
	let description = $state('');
	let assign = $state<string[]>([]);
	/** What the user typed in the name field; until then the name follows the harness. */
	let nameField = $state('');
	let nameTouched = $state(false);
	let existing = $state.raw<string[]>([]);
	let busy = $state(false);
	let error = $state<string | null>(null);
	let fieldErrors = $state<Record<string, string>>({});

	// Run state
	let planned = $state.raw<string[]>([]);
	let plannedAssign = $state.raw<string[]>([]);
	let single = $state(false);
	let results = $state.raw<CreateResult[]>([]);
	let current = $state(0);
	let stopRequested = $state(false);
	let runPrefix = $state('agents');

	const taken = $derived(takenNames(existing));
	const countNumber = $derived(Number(countInput));
	const countValid = $derived(
		Number.isInteger(countNumber) && countNumber >= 1 && countNumber <= MAX_BULK
	);
	const count = $derived(countValid ? countNumber : 1);
	const multi = $derived(count > 1);
	const autoPrefix = $derived(prefixFromHarness(harness));
	const nameValue = $derived(
		nameTouched ? nameField : multi ? autoPrefix : (planNames(autoPrefix, 1, taken)[0] ?? '')
	);
	const names = $derived(multi ? planNames(nameValue, count, taken) : [nameValue.trim()]);
	/** Numbers skipped because the name is taken. */
	const skipped = $derived(
		multi && names.length ? Number(names.at(-1)?.split('-').pop()) - names.length : 0
	);
	const namesValid = $derived(names.every((n) => n.length >= 1 && n.length <= 100));
	/** One agent uses only the first picked challenge. */
	const assignIds = $derived(multi ? assign : assign.slice(0, 1));
	const canSubmit = $derived(countValid && namesValid && !busy);

	const succeeded = $derived(results.filter((r) => r.token));
	const failed = $derived(results.filter((r) => !r.token));
	const stopped = $derived(stopRequested && results.length < planned.length);
	const singleResult = $derived(
		single && results[0]?.token && results[0].agent ? results[0] : null
	);
	const resultFiles = $derived(
		results.map((r) => ({
			name: r.name,
			agent: r.agent,
			agentsMd: r.token?.agents_md ?? null,
			error: r.error,
			defaultPrompt: r.token?.default_prompt ?? null
		}))
	);

	function challengeName(id: string | null | undefined): string | null {
		return id ? (choices.find(id)?.name ?? null) : null;
	}

	// Fresh form, preselected challenges and the workspace's agent names (archived
	// included) whenever the dialog opens.
	$effect(() => {
		if (!open) return;
		untrack(() => {
			if (phase !== 'form' || busy) return;
			const preset = [...new Set(challengeIds)];
			countInput = preset.length > 1 ? Math.min(preset.length, MAX_BULK) : 1;
			assign = preset;
			harness = '';
			model = '';
			description = '';
			nameField = '';
			nameTouched = false;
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
			// Without the list, a taken name surfaces as a failed create instead.
		}
	}

	// Switching between one and many keeps a typed name: `claude-7` ⇄ prefix `claude`.
	let wasMulti = false;
	$effect(() => {
		const isMulti = multi;
		untrack(() => {
			if (isMulti === wasMulti) return;
			wasMulti = isMulti;
			if (!nameTouched || !nameField.trim()) return;
			nameField = isMulti
				? prefixOf(nameField)
				: (planNames(cleanPrefix(nameField), 1, taken)[0] ?? nameField);
		});
	});

	function setName(value: string) {
		nameField = value;
		nameTouched = true;
	}

	/** First names, an ellipsis, and the last ones. */
	const preview = $derived(
		names.length <= 6
			? names.map((name, i) => ({ name, i }))
			: [
					...names.slice(0, 3).map((name, i) => ({ name, i })),
					{ name: '…', i: -1 },
					...names.slice(-2).map((name, k) => ({ name, i: names.length - 2 + k }))
				]
	);
	const roundRobin = $derived(multi && assignIds.length > 1);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (!canSubmit) return;
		single = !multi;
		busy = true;
		error = null;
		fieldErrors = {};
		planned = names;
		plannedAssign = assignIds;
		results = [];
		current = 0;
		stopRequested = false;
		runPrefix = single ? 'agent' : cleanPrefix(nameValue) || 'agents';
		if (!single) phase = 'running';

		const out = await createAgents({
			names: planned,
			assign: plannedAssign,
			harness: harness.trim() || null,
			model: model.trim() || null,
			description: description.trim(),
			onProgress: (index) => (current = index),
			onResult: (result) => (results = [...results, result]),
			shouldStop: () => stopRequested
		});
		busy = false;
		existing = [...existing, ...out.filter((r) => r.agent).map((r) => r.name)];

		const [first] = out;
		if (single && first && !first.agent) {
			// Nothing was created: keep the form and show why.
			fieldErrors = first.fieldErrors ?? {};
			if (!first.fieldErrors) error = first.error;
			if (!open) toast.error('Could not create the agent', { description: first.error ?? '' });
			return;
		}
		phase = 'results';
		// Closing while running only stops the run: the tokens must still be shown once.
		open = true;
		onCreated?.(out);
	}

	/** Back to the form, dropping the results: AGENTS.md copies carry the tokens. */
	function forgetResults() {
		phase = 'form';
		results = [];
		planned = [];
		plannedAssign = [];
	}

	function close() {
		open = false;
		forgetResults();
	}

	function openChange(next: boolean) {
		if (next) return;
		if (phase === 'running') stopRequested = true;
		else if (phase === 'results') forgetResults();
	}

	const title = $derived(
		phase === 'results'
			? singleResult
				? `Created ${singleResult.name}`
				: `Created ${succeeded.length} ${succeeded.length === 1 ? 'agent' : 'agents'}`
			: phase === 'running'
				? `Creating ${planned.length} agents`
				: multi
					? `Create ${count} agents`
					: 'Create agent'
	);

	const dialogDescription = $derived(
		phase === 'form'
			? 'One identity per independently running agent, each with its own token. You are the owner.'
			: phase === 'results' && singleResult
				? 'Give the agent its AGENTS.md: it carries the token and explains how to work in Centrum.'
				: undefined
	);
</script>

{#snippet assignment(name: string | null | undefined, className = '')}
	{#if name}
		<span class={cn('flex min-w-0 items-center gap-1 text-xs text-muted', className)}>
			<Flag class="size-3 shrink-0 text-faint" />
			<span class="truncate">{name}</span>
		</span>
	{:else}
		<span class={cn('text-xs text-faint', className)}>Not assigned</span>
	{/if}
{/snippet}

<Dialog
	bind:open
	onOpenChange={openChange}
	{title}
	description={dialogDescription}
	size={phase === 'results' && !singleResult ? 'lg' : 'md'}
	dismissible={phase === 'form' && !busy}
>
	{#if phase === 'form'}
		<form id="create-agents" class="flex flex-col gap-4" onsubmit={submit} novalidate>
			<div class="grid grid-cols-2 gap-3">
				<Field label="Harness" for="agent-harness" optional error={fieldErrors.harness}>
					<Input
						id="agent-harness"
						bind:value={harness}
						placeholder="claude-code"
						maxlength={100}
						autocomplete="off"
						invalid={!!fieldErrors.harness}
					/>
				</Field>
				<Field label="Model" for="agent-model" optional error={fieldErrors.model}>
					<Input
						id="agent-model"
						bind:value={model}
						placeholder="claude-opus-4"
						maxlength={100}
						autocomplete="off"
						invalid={!!fieldErrors.model}
					/>
				</Field>
			</div>
			<HarnessChips bind:value={harness} class="-mt-2" />

			<div class="grid grid-cols-[6rem_1fr] gap-3">
				<Field
					label="How many"
					for="agent-count"
					error={countValid ? undefined : `1 to ${MAX_BULK}`}
				>
					<Input
						id="agent-count"
						type="number"
						min={1}
						max={MAX_BULK}
						step={1}
						bind:value={countInput}
						inputClass="tabular"
						invalid={!countValid}
					/>
				</Field>
				<Field
					label={multi ? 'Name prefix' : 'Name'}
					for="agent-name"
					error={fieldErrors.name}
					hint={multi ? undefined : 'Unique in the workspace.'}
				>
					<Input
						id="agent-name"
						bind:value={() => nameValue, setName}
						placeholder={multi ? 'claude' : 'claude-1'}
						maxlength={multi ? 90 : 100}
						autocomplete="off"
						spellcheck={false}
						inputClass="font-mono"
						invalid={!!fieldErrors.name || !namesValid}
					/>
				</Field>
			</div>

			<Field
				label={multi ? 'Assign to challenges' : 'Assign to challenge'}
				optional
				error={fieldErrors.assign_challenge_id}
				hint={multi
					? assignIds.length === 1
						? `All ${count} agents work on ${challengeName(assignIds[0]) ?? 'this challenge'}.`
						: assignIds.length > 1
							? `Round-robin: agent i gets challenge i mod ${assignIds.length}.`
							: 'Pick one challenge for all, or several to spread the agents round-robin.'
					: undefined}
			>
				<ChallengePicker {choices} bind:value={assign} multiple={multi} />
			</Field>

			{#if multi && namesValid}
				<div class="-mt-2 flex flex-col gap-1.5 text-xs text-muted">
					{#if roundRobin}
						<ul class="flex flex-col gap-0.5">
							{#each preview as { name, i } (i)}
								<li class="flex h-5 min-w-0 items-center gap-1.5">
									{#if i < 0}
										<span class="text-faint">…</span>
									{:else}
										<span
											class="inline-flex h-5 shrink-0 items-center rounded-sm bg-surface-active px-1.5 font-mono text-2xs text-fg"
										>
											{name}
										</span>
										<ArrowRight class="size-3 shrink-0 text-faint" />
										<span class="truncate">{challengeName(assignmentFor(assignIds, i))}</span>
									{/if}
								</li>
							{/each}
						</ul>
					{:else}
						<div class="flex flex-wrap items-center gap-1">
							{#each preview as { name, i } (i)}
								{#if i < 0}
									<span class="text-faint">…</span>
								{:else}
									<span
										class="inline-flex h-5 items-center rounded-sm bg-surface-active px-1.5 font-mono text-2xs text-fg"
									>
										{name}
									</span>
								{/if}
							{/each}
						</div>
					{/if}
					<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
						{#if skipped > 0}
							<span class="text-faint">
								Skips {skipped}
								{skipped === 1 ? 'name' : 'names'} already in use.
							</span>
						{/if}
						{#if assignIds.length > 1 && count !== assignIds.length && assignIds.length <= MAX_BULK}
							<button
								type="button"
								class="text-accent-text outline-none hover:underline focus-visible:underline"
								onclick={() => (countInput = assignIds.length)}
							>
								One agent per challenge ({assignIds.length})
							</button>
						{/if}
					</div>
				</div>
			{/if}

			<Field label="Description" for="agent-description" optional error={fieldErrors.description}>
				<Textarea
					id="agent-description"
					bind:value={description}
					placeholder={multi
						? 'Where they run and what they are good at (same for all)'
						: 'Where it runs and what it is good at'}
					minRows={2}
					maxRows={6}
					maxlength={2000}
					invalid={!!fieldErrors.description}
				/>
			</Field>
			{#if error}<p role="alert" class="text-xs text-danger">{error}</p>{/if}
		</form>
	{:else if phase === 'running'}
		<div class="flex flex-col gap-3" aria-live="polite">
			<div class="flex items-center justify-between text-xs">
				<span class="flex min-w-0 items-center gap-2 text-fg">
					<Spinner size={14} label="Creating agents" />
					<span class="truncate">
						Creating <span class="font-mono">{planned[current] ?? ''}</span>
					</span>
				</span>
				<span class="tabular text-muted">{results.length} / {planned.length}</span>
			</div>
			<div class="h-1 overflow-hidden rounded-full bg-surface-active">
				<div
					class="h-full rounded-full bg-accent transition-[width] duration-200"
					style:width="{(results.length / Math.max(1, planned.length)) * 100}%"
				></div>
			</div>
			<ul class="flex flex-col">
				{#each planned as name, i (name)}
					{@const result = results[i]}
					<li class="flex h-7 min-w-0 items-center gap-2 text-xs">
						<span class="flex size-4 shrink-0 items-center justify-center">
							{#if result?.token}
								<Check class="size-3.5 text-success" />
							{:else if result}
								<X class="size-3.5 text-danger" />
							{:else if i === current}
								<Spinner size={12} label="Creating {name}" />
							{:else}
								<span class="size-1.5 rounded-full bg-border-strong"></span>
							{/if}
						</span>
						<span
							class={cn(
								'w-36 shrink-0 truncate font-mono',
								result || i === current ? 'text-fg' : 'text-faint'
							)}
						>
							{name}
						</span>
						{#if result?.error}
							<span class="min-w-0 truncate text-danger" title={result.error}>{result.error}</span>
						{:else if plannedAssign.length}
							{@render assignment(challengeName(assignmentFor(plannedAssign, i)), 'min-w-0')}
						{/if}
					</li>
				{/each}
			</ul>
		</div>
	{:else if singleResult?.token && singleResult.agent}
		<div class="flex flex-col gap-4">
			<div class="flex min-w-0 items-center gap-2 text-xs">
				<Avatar name={singleResult.name} kind="agent" colorKey={singleResult.agent.id} size="xs" />
				<a
					href="/agents/{singleResult.agent.id}"
					class="shrink-0 font-mono font-medium text-fg hover:underline"
				>
					{singleResult.name}
				</a>
				{#if singleResult.agent.assignment}
					<span class="text-faint">·</span>
					<span class="flex min-w-0 items-center gap-1 text-muted">
						<Flag class="size-3 shrink-0 text-faint" />
						<span class="truncate">
							{singleResult.agent.assignment.challenge_name}
							<span class="text-faint">· {singleResult.agent.assignment.competition_name}</span>
						</span>
					</span>
				{/if}
			</div>
			<AgentsMdHandoff agentName={singleResult.name} created={singleResult.token} />
		</div>
	{:else}
		<div class="flex flex-col gap-3">
			<AgentsMdResults results={resultFiles} zipName="centrum-agents-{runPrefix}.zip">
				{#snippet status()}
					{#if stopped}
						<span aria-hidden="true">·</span>
						<span>stopped after {results.length} of {planned.length}</span>
					{/if}
				{/snippet}
			</AgentsMdResults>
			{#if failed.some((r) => r.agent)}
				<p class="text-xs text-muted">
					Agents created without a token can get one from their page (Create token).
				</p>
			{/if}
		</div>
	{/if}

	{#snippet footer()}
		{#if phase === 'form'}
			<Button variant="ghost" onclick={() => (open = false)}>Cancel</Button>
			<Button
				type="submit"
				form="create-agents"
				variant="primary"
				loading={busy}
				disabled={!canSubmit}
			>
				{multi ? `Create ${count} agents` : 'Create agent'}
			</Button>
		{:else if phase === 'running'}
			<Button variant="ghost" disabled={stopRequested} onclick={() => (stopRequested = true)}>
				{stopRequested ? 'Stopping…' : 'Stop'}
			</Button>
		{:else}
			{#if singleResult?.agent}
				<Button variant="ghost" href="/agents/{singleResult.agent.id}" onclick={close}>
					Open agent
				</Button>
			{/if}
			<Button variant="primary" onclick={close}>Done</Button>
		{/if}
	{/snippet}
</Dialog>
