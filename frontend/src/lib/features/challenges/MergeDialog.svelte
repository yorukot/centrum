<script lang="ts">
	import { ArrowLeft, GitMerge } from '@lucide/svelte';
	import { ApiError, type Schema } from '$lib/api';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import PointsLabel from '$lib/components/domain/PointsLabel.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ComboboxList from '$lib/components/ui/combobox/ComboboxList.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import { toast } from '$lib/components/ui/toast';
	import { mergeChallenge } from './merge';
	import ProgressStateIcon from './ProgressStateIcon.svelte';

	type Row = Schema<'ChallengeSummary'>;
	export interface MergeItem {
		id: string;
		name: string;
	}

	/**
	 * Merge challenges into one collaboration workspace
	 * (docs/src/content/docs/product/challenges.md, "Merging"). Either the sources are fixed and
	 * the user picks the target ("Merge into…"), or the target is fixed and the user picks a
	 * source ("Merge another challenge into this…"). Candidates are challenges of the same
	 * competition.
	 */
	interface Props {
		open?: boolean;
		/** Challenges to merge. Empty when `target` is fixed: the user picks one. */
		sources?: MergeItem[];
		/** Fixed target (its workspace receives the source). */
		target?: MergeItem | null;
		/** Challenges of the same competition (list rows). */
		candidates: readonly Row[];
		onMerged?: (primary: Schema<'Challenge'>) => void;
	}

	let {
		open = $bindable(false),
		sources = [],
		target = null,
		candidates,
		onMerged
	}: Props = $props();

	let pickedSource = $state<MergeItem | null>(null);
	let pickedTarget = $state<MergeItem | null>(null);
	let busy = $state(false);
	let error = $state<string | null>(null);

	$effect(() => {
		if (open) {
			pickedSource = null;
			pickedTarget = null;
			error = null;
		}
	});

	const byId = $derived(new Map(candidates.map((c) => [c.id, c])));
	const workspaceOf = (id: string) => {
		const row = byId.get(id);
		return row?.merged_into_id ?? id;
	};

	const finalSources = $derived(target ? (pickedSource ? [pickedSource] : []) : sources);
	const finalTarget = $derived(target ?? pickedTarget);
	const picking = $derived(target ? !pickedSource : !pickedTarget);

	/** Rows that can be picked: not already in the same workspace as the fixed side. */
	const options = $derived.by(() => {
		const fixed = target ? [target.id] : sources.map((s) => s.id);
		const fixedWorkspaces = new Set(fixed.map(workspaceOf));
		return candidates
			.filter((c) => !fixed.includes(c.id) && !fixedWorkspaces.has(workspaceOf(c.id)))
			.filter((c) => (target ? true : !sources.some((s) => workspaceOf(c.id) === s.id)))
			.map((c) => {
				const parent = c.merged_into_id;
				return {
					value: c.id,
					label: c.name,
					keywords: [c.category],
					group: c.category,
					description: parent ? `in ${byId.get(parent)?.name ?? 'a workspace'}` : undefined
				};
			});
	});

	/** The workspace primary that will receive the sources. */
	const primary = $derived.by(() => {
		if (!finalTarget) return null;
		const id = workspaceOf(finalTarget.id);
		return { id, name: byId.get(id)?.name ?? finalTarget.name };
	});

	function pick(id: string) {
		const row = byId.get(id);
		if (!row) return;
		if (target) pickedSource = { id: row.id, name: row.name };
		else pickedTarget = { id: row.id, name: row.name };
	}

	async function confirm() {
		if (!finalTarget || finalSources.length === 0) return;
		busy = true;
		error = null;
		try {
			let result: Schema<'Challenge'> | null = null;
			for (const source of finalSources) {
				result = await mergeChallenge(source.id, finalTarget.id);
			}
			open = false;
			toast.success(
				finalSources.length === 1
					? `Merged ${finalSources[0]?.name} into ${primary?.name}`
					: `Merged ${finalSources.length} challenges into ${primary?.name}`
			);
			if (result) onMerged?.(result);
		} catch (e) {
			error =
				e instanceof ApiError && e.status === 422
					? `${e.message} Only challenges of the same competition can be merged.`
					: e instanceof Error
						? e.message
						: 'Could not merge';
		} finally {
			busy = false;
		}
	}

	const title = $derived(
		target
			? `Merge into ${target.name}`
			: sources.length === 1
				? `Merge ${sources[0]?.name} into…`
				: `Merge ${sources.length} challenges into…`
	);
</script>

<Dialog bind:open {title} size="md" class={picking ? '[&>div]:p-0' : ''}>
	{#if picking}
		<ComboboxList
			{options}
			multiple={false}
			isSelected={() => false}
			onSelect={pick}
			searchPlaceholder={target
				? 'Pick the challenge to merge in…'
				: 'Pick the challenge to merge into…'}
			emptyText="No other challenges in this competition"
		>
			{#snippet item({ option })}
				{@const row = byId.get(option.value)}
				{#if row}
					<ProgressStateIcon state={row.progress_state} />
					<span class="min-w-0 flex-1 truncate">{row.name}</span>
					{#if option.description}
						<span class="truncate text-xs text-faint">{option.description}</span>
					{/if}
					<PointsLabel points={row.points} unit={false} class="text-xs" />
				{/if}
			{/snippet}
		</ComboboxList>
	{:else if primary}
		<div class="flex flex-col gap-4 text-sm">
			<div class="flex flex-col gap-1.5 rounded-lg border border-border bg-bg-subtle p-3">
				{#each finalSources as source (source.id)}
					{@const row = byId.get(source.id)}
					<div class="flex items-center gap-2">
						{#if row}<ProgressStateIcon state={row.progress_state} />{/if}
						<span class="truncate">{source.name}</span>
						{#if row}<CategoryBadge category={row.category} />{/if}
					</div>
				{/each}
				<div class="flex items-center gap-2 pl-0.5 text-xs text-faint">
					<GitMerge class="size-3.5" /> into the workspace of
				</div>
				<div class="flex items-center gap-2 font-medium">
					{#if byId.get(primary.id)}
						{@const row = byId.get(primary.id)}
						{#if row}<ProgressStateIcon state={row.progress_state} />{/if}
					{/if}
					<span class="truncate">{primary.name}</span>
				</div>
			</div>
			<ul class="flex list-disc flex-col gap-1 pl-5 text-muted">
				<li>
					One shared timeline, participant list and agent inboxes; the messages of the merged
					challenge move to {primary.name}.
				</li>
				<li>Name, description, points, attachments and status stay per challenge.</li>
				<li>
					You can unmerge later: the unmerged challenge then starts with an empty thread and no
					participants, and all messages stay with {primary.name}.
				</li>
			</ul>
			{#if error}<p role="alert" class="text-xs text-danger">{error}</p>{/if}
		</div>
	{/if}
	{#snippet footer()}
		{#if !picking}
			<Button
				variant="ghost"
				icon={ArrowLeft}
				class="mr-auto"
				onclick={() => (target ? (pickedSource = null) : (pickedTarget = null))}
			>
				Back
			</Button>
		{/if}
		<Button variant="ghost" onclick={() => (open = false)}>Cancel</Button>
		<Button variant="primary" icon={GitMerge} loading={busy} disabled={picking} onclick={confirm}>
			Merge
		</Button>
	{/snippet}
</Dialog>
