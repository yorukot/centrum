<script lang="ts">
	import { goto } from '$app/navigation';
	import { untrack } from 'svelte';
	import { AppWindow, Archive, Bot, Ellipsis, ExternalLink, Flag, Unlink } from '@lucide/svelte';
	import { api, notifyError, realtime, unwrap, type ApiError, type Schema } from '$lib/api';
	import FreshnessIndicator from '$lib/components/domain/FreshnessIndicator.svelte';
	import HealthBadge from '$lib/components/domain/HealthBadge.svelte';
	import PointsLabel from '$lib/components/domain/PointsLabel.svelte';
	import ReportedStatusBadge from '$lib/components/domain/ReportedStatusBadge.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import GroupHeader from '$lib/components/ui/GroupHeader.svelte';
	import ListRow from '$lib/components/ui/ListRow.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import { toast } from '$lib/components/ui/toast';
	import AssignChallengeDialog from '$lib/features/assignments/AssignChallengeDialog.svelte';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import { useListNavigation } from '$lib/keyboard/list-navigation.svelte';
	import { debounce } from '$lib/utils';
	import { Resource } from '$lib/utils/resource.svelte';
	import { canManageAgent, type Agent } from './agents';
	import { ChallengeChoices } from './challenge-choices.svelte';
	import { windowsFor } from './supervisors';

	type Participant = Schema<'Participant'>;

	/**
	 * A supervisor's workers, one group per challenge (its tmux windows: 8 workers each).
	 * Each row: the health the supervisor reported, freshness, the worker's reported status on
	 * its challenge, and Move and Archive.
	 */
	interface Props {
		supervisor: Agent;
		/** The supervisor's active workers (`listSupervisorWorkers`). */
		workers: Agent[] | undefined;
		loading: boolean;
		error: ApiError | null;
		onRetry: () => void;
		/** After a move or an archive. */
		onChanged: () => void;
		/** The owner may add workers (empty state). */
		onAddWorkers?: () => void;
	}

	let { supervisor, workers, loading, error, onRetry, onChanged, onAddWorkers }: Props = $props();

	interface Group {
		key: string;
		challengeId: string | null;
		label: string;
		competitionName: string | null;
		workers: Agent[];
	}

	const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

	const groups = $derived.by(() => {
		const byKey: Record<string, Group> = {};
		for (const worker of workers ?? []) {
			const a = worker.assignment;
			const key = a ? a.challenge_id : 'none';
			byKey[key] ??= {
				key,
				challengeId: a?.challenge_id ?? null,
				label: a?.challenge_name ?? 'Not assigned',
				competitionName: a?.competition_name ?? null,
				workers: []
			};
			byKey[key].workers.push(worker);
		}
		return Object.values(byKey)
			.map((g) => ({ ...g, workers: g.workers.sort((a, b) => collator.compare(a.name, b.name)) }))
			.sort(
				(a, b) =>
					Number(!a.challengeId) - Number(!b.challengeId) || collator.compare(a.label, b.label)
			);
	});
	const rows = $derived(groups.flatMap((g) => g.workers));
	const unsupervised = $derived(!!supervisor.archived_at);

	// Points for the headers (the current competition's come with the app).
	const choices = new ChallengeChoices();
	const challengeIds = $derived(
		groups.flatMap((g) => (g.challengeId ? [g.challengeId] : [])).sort()
	);
	$effect(() => {
		if (challengeIds.some((id) => !choices.find(id))) untrack(() => void choices.loadOthers());
	});

	// Each worker's participation on its challenge: one request per challenge, not per worker.
	const participants = new Resource(async () => {
		const ids = challengeIds;
		const lists = await Promise.all(
			ids.map((challengeId) =>
				unwrap(
					api.GET('/challenges/{challengeId}/participants', {
						params: { path: { challengeId }, query: { kind: 'agent' } }
					})
				)
					.then((r) => r.items)
					.catch(() => [] as Participant[])
			)
		);
		const byAgent: Record<string, Participant> = {};
		for (const p of lists.flat()) if (p.agent) byAgent[p.agent.id] = p;
		return byAgent;
	});
	const challengeKey = $derived(challengeIds.join(','));
	$effect(() => {
		void challengeKey;
		untrack(() => void participants.reload({ silent: true }));
	});
	const refreshParticipants = debounce(() => void participants.reload({ silent: true }), 500);
	$effect(() => {
		const off = realtime.on('participation.updated', (e) => {
			if (e.challenge_id && challengeIds.includes(e.challenge_id)) refreshParticipants();
		});
		return () => {
			off();
			refreshParticipants.cancel();
		};
	});

	const nav = useListNavigation<Agent>({
		items: () => rows,
		getId: (w) => w.id,
		onOpen: (w) => goto(`/agents/${w.id}`),
		selectable: false,
		group: 'Workers'
	});

	let moveOpen = $state(false);
	let moveTarget = $state<Agent | null>(null);
	function openMove(worker: Agent) {
		moveTarget = worker;
		moveOpen = true;
	}

	let archiveOpen = $state(false);
	let archiveTarget = $state<Agent | null>(null);
	function openArchive(worker: Agent) {
		archiveTarget = worker;
		archiveOpen = true;
	}
	async function archive() {
		const worker = archiveTarget;
		if (!worker) return;
		try {
			await unwrap(
				api.PATCH('/agents/{agentId}', {
					params: { path: { agentId: worker.id } },
					body: { archived: true }
				})
			);
			toast.success(`Archived ${worker.name}`);
			onChanged();
		} catch (e) {
			notifyError(e, `Could not archive ${worker.name}`);
			throw e;
		}
	}

	function stop(event: MouseEvent) {
		event.preventDefault();
		event.stopPropagation();
	}
</script>

<div class="overflow-hidden rounded-lg border border-border">
	{#if loading && !workers}
		<SkeletonList rows={3} />
	{:else if error && !workers}
		<LoadError {error} what="workers" size="sm" {onRetry} />
	{:else if rows.length === 0}
		<EmptyState
			size="sm"
			icon={Bot}
			title="No workers"
			description={onAddWorkers
				? `Add workers here, or ask ${supervisor.name} to add them.`
				: `${supervisor.owner.display_name} can add workers to this supervisor.`}
		>
			{#if onAddWorkers}
				<Button size="sm" icon={Bot} onclick={onAddWorkers}>Add workers</Button>
			{/if}
		</EmptyState>
	{:else}
		{#each groups as group (group.key)}
			{@const windows = windowsFor(group.workers.length)}
			<GroupHeader
				label={group.label}
				count={group.workers.length}
				sticky={false}
				href={group.challengeId ? `/challenges/${group.challengeId}` : undefined}
				class="border-t border-border first:border-t-0"
			>
				{#snippet icon()}
					{#if group.challengeId}
						<AppWindow class="size-3.5 text-faint" />
					{:else}
						<Unlink class="size-3.5 text-faint" />
					{/if}
				{/snippet}
				{#snippet meta()}
					{#if group.competitionName}
						<span class="truncate">{group.competitionName}</span>
					{/if}
					{#if group.challengeId}
						{@const points = choices.find(group.challengeId)?.points}
						{#if points !== undefined}
							<span aria-hidden="true">·</span>
							<PointsLabel {points} class="text-faint" />
						{/if}
						{#if windows > 1}
							<span aria-hidden="true">·</span>
							<span class="shrink-0">{windows} windows</span>
						{/if}
					{:else}
						<span class="truncate">no folder, so not launched</span>
					{/if}
				{/snippet}
			</GroupHeader>
			<div>
				{#each group.workers as worker (worker.id)}
					{@render row(worker)}
				{/each}
			</div>
		{/each}
	{/if}
</div>

{#snippet row(worker: Agent)}
	{@const participant = participants.data?.[worker.id]}
	<ListRow {...nav.rowProps(worker)} href="/agents/{worker.id}" density="compact" class="gap-2.5">
		<Avatar name={worker.name} kind="agent" colorKey={worker.id} size="xs" />
		<span class="w-28 min-w-0 shrink-0 truncate font-medium text-fg">{worker.name}</span>
		<HealthBadge
			health={worker.health}
			{unsupervised}
			supervisorName={supervisor.name}
			showEmpty
			class="w-24"
		/>
		<span
			class="min-w-0 flex-1 truncate text-xs text-muted"
			title={worker.health?.note ?? undefined}
		>
			{unsupervised ? '' : (worker.health?.note ?? '')}
		</span>
		<span class="hidden w-24 justify-end md:flex">
			{#if participant}
				<ReportedStatusBadge status={participant.status} />
			{:else if worker.assignment}
				<span class="text-xs text-faint" title="It joins its challenge at its first check-in">
					not joined
				</span>
			{/if}
		</span>
		<span class="flex w-28 justify-end">
			<FreshnessIndicator freshness={worker.freshness} lastSeenAt={worker.last_seen_at} />
		</span>
		<!-- Row menu (must not navigate the row). -->
		<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
		<span class="-mr-1 flex w-7 justify-end" onclick={stop}>
			<DropdownMenu.Root>
				<DropdownMenu.Trigger>
					{#snippet child({ props })}
						<Button
							{...props}
							variant="ghost"
							size="xs"
							icon={Ellipsis}
							tabindex={-1}
							aria-label="Actions for {worker.name}"
							class="opacity-0 group-hover/row:opacity-100 group-data-focused/row:opacity-100 data-[state=open]:opacity-100"
						/>
					{/snippet}
				</DropdownMenu.Trigger>
				<DropdownMenu.Content align="end" class="min-w-52">
					<DropdownMenu.Item icon={ExternalLink} onSelect={() => goto(`/agents/${worker.id}`)}>
						Open
					</DropdownMenu.Item>
					<DropdownMenu.Item icon={Flag} onSelect={() => openMove(worker)}>
						Move to another challenge…
					</DropdownMenu.Item>
					{#if canManageAgent(worker)}
						<DropdownMenu.Separator />
						<DropdownMenu.Item variant="danger" icon={Archive} onSelect={() => openArchive(worker)}>
							Archive…
						</DropdownMenu.Item>
					{/if}
				</DropdownMenu.Content>
			</DropdownMenu.Root>
		</span>
	</ListRow>
{/snippet}

<AssignChallengeDialog bind:open={moveOpen} agent={moveTarget} onAssigned={() => onChanged()} />

<ConfirmDialog
	bind:open={archiveOpen}
	title="Archive {archiveTarget?.name ?? 'worker'}?"
	description="Archiving revokes its tokens and ends its participations; its messages stay in the challenges. {supervisor.name} learns about it at its next check-in."
	confirmLabel="Archive worker"
	variant="danger"
	onConfirm={archive}
/>
