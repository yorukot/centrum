<script lang="ts">
	import {
		CircleCheck,
		CircleDot,
		CircleX,
		Info,
		NotebookPen,
		Plus,
		RefreshCw,
		Send,
		TriangleAlert
	} from '@lucide/svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { ApiError, toProblem, type Schema } from '$lib/api';
	import Button from '$lib/components/ui/Button.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import Textarea from '$lib/components/ui/Textarea.svelte';
	import { FlagActions } from '$lib/features/flags/actions.svelte';
	import DismissFlagDialog from '$lib/features/flags/DismissFlagDialog.svelte';
	import FlagRow from '$lib/features/flags/FlagRow.svelte';
	import {
		createFlag,
		createdOutcome,
		flagErrorText,
		isOpen,
		type Flag,
		type Outcome
	} from '$lib/features/flags/flags';
	import { app } from '$lib/stores/app.svelte';
	import { cn } from '$lib/utils';

	/**
	 * The challenge's flags: enter one (submitted to the CTF in the same step when Centrum can,
	 * otherwise recorded for a manual verdict) and review the workspace's flags with the same
	 * actions as the flag list. Agents' proposals arrive here live.
	 */
	interface Props {
		challenge: Schema<'Challenge'>;
		/** Flags of the challenge's workspace (`listChallengeFlags`), newest first. */
		flags: Flag[] | undefined;
		loading?: boolean;
		error?: ApiError | null;
		/** Names of workspace challenges, to label flags of a merged one. */
		challengeNames?: Map<string, string>;
		/** A flag was created or changed here (patch it into `flags`). */
		onChange: (flag: Flag) => void;
		/** Our copy is out of date: refetch. */
		onStale?: () => void;
		onRetry?: () => void;
	}

	let {
		challenge,
		flags,
		loading = false,
		error = null,
		challengeNames,
		onChange,
		onStale,
		onRetry
	}: Props = $props();

	const VISIBLE = 8;

	const actions = new FlagActions({
		onChange: (flag) => onChange(flag),
		onStale: () => onStale?.()
	});

	let value = $state('');
	let note = $state('');
	let noteOpen = $state(false);
	let sending = $state(false);
	let fieldError = $state<string | null>(null);
	let result = $state<Outcome | null>(null);
	let input = $state<HTMLInputElement | null>(null);
	let sectionEl = $state<HTMLElement | null>(null);
	let showAll = $state(false);
	let highlighted = $state<string | null>(null);
	const expanded = new SvelteSet<string>();

	const canSubmit = $derived(challenge.can_submit_flags);
	const provider = $derived(challenge.competition.provider_kind === 'ctfd' ? 'CTFd' : 'the CTF');
	const list = $derived(flags ?? []);
	const openCount = $derived(list.filter(isOpen).length);
	const shown = $derived(showAll ? list : list.slice(0, VISIBLE));
	const unavailable = $derived(!flags && !!error && (error.status === 404 || error.status === 501));

	/** Scroll the section into view (sidebar "flag waiting for review" icon, `?flags=1`). */
	export function reveal() {
		sectionEl?.scrollIntoView({ block: 'start', behavior: 'smooth' });
	}

	/** Focus the flag field (`f`, palette "Submit a flag"). */
	export function focus() {
		input?.scrollIntoView({ block: 'center', behavior: 'smooth' });
		input?.focus({ preventScroll: true });
	}

	function toggle(id: string) {
		if (expanded.has(id)) expanded.delete(id);
		else expanded.add(id);
	}

	function highlight(id: string) {
		highlighted = id;
		const index = list.findIndex((f) => f.id === id);
		if (index >= VISIBLE) showAll = true;
		setTimeout(() => {
			if (highlighted === id) highlighted = null;
		}, 2500);
	}

	async function send(event?: Event) {
		event?.preventDefault();
		if (sending) return;
		const flag = value.trim();
		fieldError = null;
		if (!flag) {
			fieldError = 'Enter the flag.';
			return;
		}
		if (/[\r\n]/.test(flag)) {
			fieldError = 'A flag is a single line.';
			return;
		}
		sending = true;
		result = null;
		try {
			const created = await createFlag(challenge.id, {
				value: flag,
				note: noteOpen ? note : null,
				submit: true
			});
			onChange(created);
			// A duplicate that was still open is sent by this request: it reads like a new result.
			const sentNow =
				created.duplicate &&
				created.submitted_by?.id === app.user?.id &&
				!!created.submitted_at &&
				Math.abs(Date.parse(created.submitted_at) - Date.now()) < 60_000;
			result = createdOutcome(created, sentNow);
			value = '';
			note = '';
			noteOpen = false;
			highlight(created.id);
		} catch (e) {
			const failure = e instanceof ApiError ? e : new ApiError(toProblem(e));
			if (failure.is('validation')) {
				const fields = failure.fieldErrors;
				fieldError = fields.value ?? fields.note ?? failure.message;
			} else {
				result = flagErrorText(failure, 'Could not add the flag');
			}
		} finally {
			sending = false;
		}
	}

	/** Icon tint and title colour; warning text is too light on the light theme, so it uses fg. */
	const RESULT_STYLE = {
		success: { icon: CircleCheck, class: 'text-success', title: 'text-success' },
		error: { icon: CircleX, class: 'text-danger', title: 'text-danger' },
		warning: { icon: TriangleAlert, class: 'text-warning', title: 'text-fg' },
		info: { icon: Info, class: 'text-info', title: 'text-info' },
		neutral: { icon: CircleDot, class: 'text-muted', title: 'text-fg' }
	} as const;
</script>

<section
	bind:this={sectionEl}
	id="flags"
	aria-label="Flags"
	class="flex scroll-mt-4 flex-col rounded-lg border border-border"
>
	<header class="flex h-9 items-center gap-2 border-b border-border px-3">
		<h2 class="text-xs font-medium text-muted">Flags</h2>
		<span class="tabular text-xs text-faint">{list.length || ''}</span>
		{#if openCount > 0}
			<span
				class="inline-flex h-5 items-center gap-1 rounded-full bg-warning/14 px-1.5 text-2xs font-medium text-fg"
				title="Flags waiting for someone to submit or dismiss them"
			>
				<span class="size-1.5 rounded-full bg-warning"></span>{openCount} to review
			</span>
		{/if}
		<span class="flex-1"></span>
		<a href="/flags" class="text-2xs text-faint hover:text-muted">All flags</a>
	</header>

	{#if unavailable}
		<p class="px-3 py-3 text-xs text-muted">Flags are not available on this server yet.</p>
	{:else}
		<form class="flex flex-col gap-2 border-b border-border p-3" onsubmit={send}>
			<div class="flex items-center gap-2">
				<Input
					bind:ref={input}
					bind:value
					size="md"
					class="min-w-0 flex-1"
					inputClass="font-mono text-[12.5px]"
					placeholder={'flag{…}'}
					aria-label="Flag"
					autocomplete="off"
					spellcheck={false}
					invalid={!!fieldError}
					onkeydown={(e) => {
						if (e.key === 'Escape' && value) {
							e.stopPropagation();
							value = '';
						}
					}}
				/>
				<Button
					variant="ghost"
					size="md"
					icon={NotebookPen}
					tooltip={noteOpen ? 'Remove the note' : 'Add a note: how you found it'}
					aria-pressed={noteOpen}
					class={cn(noteOpen && 'bg-surface-active text-fg')}
					onclick={() => (noteOpen = !noteOpen)}
				/>
				<Button
					type="submit"
					variant="primary"
					size="md"
					icon={canSubmit ? Send : Plus}
					loading={sending}
					tooltip={canSubmit ? `Send it to ${provider} now` : 'Record it, then set the verdict'}
				>
					{canSubmit ? (sending ? 'Submitting…' : 'Submit') : 'Add flag'}
				</Button>
			</div>
			{#if noteOpen}
				<Textarea
					bind:value={note}
					minRows={2}
					maxRows={6}
					maxlength={4000}
					placeholder="How you found it (optional, Markdown)"
					aria-label="Note"
					onkeydown={(e) => {
						if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) void send(e);
					}}
				/>
			{/if}
			{#if fieldError}
				<p class="text-xs text-danger" role="alert">{fieldError}</p>
			{:else if result}
				{@const style = RESULT_STYLE[result.tone]}
				<p class="flex items-start gap-1.5 text-xs" role="status">
					<style.icon class={cn('mt-px size-3.5 shrink-0', style.class)} />
					<span class="min-w-0 break-words">
						<span class={cn('font-medium', style.title)}>{result.title}</span>
						{#if result.description}
							<span class="text-muted">· {result.description}</span>
						{/if}
					</span>
				</p>
			{:else}
				<p class="text-2xs text-faint">
					{#if canSubmit}
						Submit sends it to {provider} right away. Values already tried are never sent again.
					{:else}
						Centrum can't submit flags for this challenge: add it, try it on the CTF, then mark it
						correct or incorrect.
					{/if}
				</p>
			{/if}
		</form>

		{#if loading && !flags}
			<div class="flex flex-col gap-2 p-3">
				<Skeleton class="h-4 w-64" />
				<Skeleton class="h-4 w-48" />
			</div>
		{:else if error && !flags}
			<div class="flex items-center gap-2 px-3 py-3 text-xs text-muted">
				<span class="min-w-0 flex-1">Could not load flags: {error.message}</span>
				{#if onRetry}
					<Button variant="ghost" size="xs" icon={RefreshCw} onclick={onRetry}>Retry</Button>
				{/if}
			</div>
		{:else if list.length === 0}
			<p class="px-3 py-3 text-xs text-faint">
				No flags yet. Flags your agents propose appear here for review.
			</p>
		{:else}
			<div class="flex flex-col">
				{#each shown as flag (flag.id)}
					<FlagRow
						{flag}
						{actions}
						compact
						via={flag.challenge.id !== challenge.id
							? (challengeNames?.get(flag.challenge.id) ?? flag.challenge.name)
							: null}
						expanded={expanded.has(flag.id)}
						highlighted={highlighted === flag.id}
						onToggle={() => toggle(flag.id)}
					/>
				{/each}
			</div>
			{#if list.length > VISIBLE}
				<button
					type="button"
					class="h-8 border-t border-border/60 text-xs text-faint hover:text-muted"
					onclick={() => (showAll = !showAll)}
				>
					{showAll ? 'Show fewer' : `Show all ${list.length} flags`}
				</button>
			{/if}
		{/if}
	{/if}
</section>

<DismissFlagDialog
	bind:open={actions.dismissOpen}
	flags={actions.dismissTargets}
	onConfirm={(message) => actions.dismiss(message)}
/>
