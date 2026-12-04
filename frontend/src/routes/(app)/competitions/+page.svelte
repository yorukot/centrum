<script lang="ts">
	import { goto } from '$app/navigation';
	import { Archive, Ellipsis, Flag, Plus, Trophy } from '@lucide/svelte';
	import { api, notifyError, unwrap, type Schema } from '$lib/api';
	import { realtime } from '$lib/api/events';
	import SyncStatusIndicator, {
		syncIndicatorStatus
	} from '$lib/components/domain/SyncStatusIndicator.svelte';
	import Page from '$lib/components/shell/Page.svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import ConfirmDialog from '$lib/components/ui/ConfirmDialog.svelte';
	import * as ContextMenu from '$lib/components/ui/context-menu';
	import * as DropdownMenu from '$lib/components/ui/dropdown-menu';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import GroupHeader from '$lib/components/ui/GroupHeader.svelte';
	import List from '$lib/components/ui/List.svelte';
	import ListRow from '$lib/components/ui/ListRow.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import SkeletonList from '$lib/components/ui/SkeletonList.svelte';
	import { toast } from '$lib/components/ui/toast';
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import CompetitionMenu, {
		type CompetitionActions
	} from '$lib/features/competitions/CompetitionMenu.svelte';
	import { hostOf } from '$lib/features/competitions/integration';
	import { triggerSync } from '$lib/features/competitions/sync';
	import { useCommands, useListNavigation } from '$lib/keyboard';
	import { Persisted } from '$lib/stores/persisted.svelte';
	import { app } from '$lib/stores/app.svelte';
	import { Resource } from '$lib/utils/resource.svelte';

	type Competition = Schema<'Competition'>;

	// Active competitions come with the session; archived ones need include_archived.
	const all = new Resource(async () => {
		const teamId = app.teamId;
		if (!teamId) return [] as Competition[];
		const list = await unwrap(
			api.GET('/competitions', { params: { query: { include_archived: true } } })
		);
		return list.items;
	});

	$effect(() => {
		void app.teamId;
		void all.reload();
	});

	$effect(() => {
		const offs = [
			realtime.on('sync.completed', () => void all.reload({ silent: true })),
			realtime.onReconnect(() => void all.reload({ silent: true }))
		];
		return () => offs.forEach((off) => off());
	});

	const active = $derived(
		all.data
			? all.data.filter((c) => !c.archived_at)
			: app.competitionsLoaded
				? app.competitions
				: []
	);
	const archived = $derived(all.data?.filter((c) => !!c.archived_at) ?? []);
	const loading = $derived(!all.data && (all.loading || !app.competitionsLoaded));
	const failed = $derived(!all.data && !!all.error && (!!app.competitionsError || !active.length));

	const openGroups = new Persisted<Record<string, boolean>>('centrum:competitions-groups', {
		active: true,
		archived: false
	});

	const visible = $derived([
		...(openGroups.current.active !== false ? active : []),
		...(openGroups.current.archived ? archived : [])
	]);

	const nav = useListNavigation<Competition>({
		items: () => visible,
		getId: (c) => c.id,
		onOpen: (c) => actions.open(c),
		selectable: false
	});

	let archiveTarget = $state<Competition | null>(null);
	let archiveOpen = $state(false);

	const actions: CompetitionActions = {
		open(c) {
			if (!c.archived_at) app.selectCompetition(c.id);
			void goto(`/competitions/${c.id}`);
		},
		settings(c) {
			void goto(`/settings/integrations?competition=${c.id}`);
		},
		async sync(c) {
			if (await triggerSync(c.id)) void all.reload({ silent: true });
		},
		archive(c) {
			archiveTarget = c;
			archiveOpen = true;
		},
		async restore(c) {
			try {
				const next = await unwrap(
					api.PATCH('/competitions/{competitionId}', {
						params: { path: { competitionId: c.id } },
						body: { archived: false }
					})
				);
				app.patchCompetition(next);
				toast.success(`Restored ${c.name}`);
				void all.reload({ silent: true });
			} catch (e) {
				notifyError(e, 'Could not restore the competition');
			}
		}
	};

	async function archive() {
		const c = archiveTarget;
		if (!c) return;
		try {
			await unwrap(
				api.DELETE('/competitions/{competitionId}', { params: { path: { competitionId: c.id } } })
			);
			app.patchCompetition({ ...c, archived_at: new Date().toISOString() });
			toast.success(`Archived ${c.name}`, { description: 'Restore it from the Archived group.' });
			void all.reload({ silent: true });
			void app.refreshCategories();
		} catch (e) {
			notifyError(e, 'Could not archive the competition');
			throw e;
		}
	}

	function solved(c: Competition): number {
		return c.provider_kind === 'manual' ? c.internal_solved_count : c.official_solved_count;
	}

	useCommands(() => [
		{
			id: 'competitions.archived.toggle',
			label: openGroups.current.archived
				? 'Hide archived competitions'
				: 'Show archived competitions',
			group: 'Competitions',
			icon: Archive,
			when: () => archived.length > 0,
			run: () => {
				openGroups.current = { ...openGroups.current, archived: !openGroups.current.archived };
			}
		},
		...(nav.focusedItem && app.isAdmin && !nav.focusedItem.archived_at
			? [
					{
						id: 'competitions.focused.archive',
						label: `Archive ${nav.focusedItem.name}…`,
						group: 'Competitions',
						icon: Archive,
						run: () => nav.focusedItem && actions.archive(nav.focusedItem)
					}
				]
			: [])
	]);
</script>

{#snippet row(c: Competition)}
	{@const current = !c.archived_at && app.competition?.id === c.id}
	{@const total = c.challenge_count}
	{@const done = solved(c)}
	<ContextMenu.Root>
		<ContextMenu.Trigger>
			{#snippet child({ props })}
				<ListRow
					{...props}
					{...nav.rowProps(c)}
					href="/competitions/{c.id}"
					onclick={() => {
						if (!c.archived_at) app.selectCompetition(c.id);
					}}
					class="gap-3 pr-2"
				>
					<span
						class="grid size-6 shrink-0 place-items-center rounded-md border border-border bg-bg-subtle"
					>
						<Flag class="size-3.5 {c.archived_at ? 'text-faint' : 'text-muted'}" />
					</span>
					<span class="flex min-w-0 flex-1 items-center gap-2">
						<span
							class="max-w-[24rem] shrink-0 truncate font-medium {c.archived_at
								? 'text-muted'
								: 'text-fg'}"
						>
							{c.name}
						</span>
						{#if current}
							<Badge tone="accent" size="sm">Current</Badge>
						{:else if !c.archived_at}
							<button
								type="button"
								class="hidden shrink-0 rounded-md border border-border px-1.5 py-px text-2xs font-medium text-muted group-hover/row:inline-flex hover:border-border-strong hover:text-fg focus-visible:inline-flex"
								onclick={(e) => {
									e.preventDefault();
									e.stopPropagation();
									app.selectCompetition(c.id);
									toast.success(`${c.name} is now the current competition`);
								}}
							>
								Set as current
							</button>
						{/if}
						{#if c.description}
							<span class="hidden min-w-0 truncate text-xs text-faint xl:inline">
								{c.description}
							</span>
						{/if}
					</span>

					<span class="hidden w-44 shrink-0 items-center gap-1.5 text-xs text-muted lg:flex">
						{#if c.provider_kind === 'ctfd'}
							<span class="rounded-sm bg-surface-active px-1 text-2xs font-medium text-muted">
								CTFd
							</span>
							<span class="truncate font-mono text-2xs text-faint">
								{hostOf(c.integration?.base_url)}
							</span>
						{:else}
							<span class="rounded-sm bg-surface-active px-1 text-2xs font-medium text-muted">
								Manual
							</span>
						{/if}
					</span>

					<span class="hidden w-48 shrink-0 md:flex">
						{#if c.archived_at}
							<span class="text-xs text-faint">
								Archived <RelativeTime date={c.archived_at} tooltip={false} />
							</span>
						{:else}
							<SyncStatusIndicator
								status={syncIndicatorStatus(c.last_sync_status, c.provider_kind)}
								lastSuccessAt={c.last_successful_sync_at}
								error={c.last_sync_error}
							/>
						{/if}
					</span>

					<Tooltip
						content={c.provider_kind === 'manual'
							? `${done} of ${total} marked solved in Centrum`
							: `${done} of ${total} officially solved (${c.internal_solved_count} marked solved in Centrum)`}
					>
						{#snippet trigger({ props: tip })}
							<span {...tip} class="flex w-24 shrink-0 items-center gap-2">
								<span
									class="relative hidden h-1 w-10 overflow-hidden rounded-full bg-surface-active sm:block"
								>
									<span
										class="absolute inset-y-0 left-0 rounded-full bg-status-solved"
										style:width="{total ? Math.round((done / total) * 100) : 0}%"
									></span>
								</span>
								<span class="w-12 tabular text-xs text-muted">
									{done}<span class="text-faint">/{total}</span>
								</span>
							</span>
						{/snippet}
					</Tooltip>

					<span class="hidden w-24 shrink-0 justify-end tabular text-xs text-muted sm:flex">
						{#if c.score !== null}
							{new Intl.NumberFormat().format(c.score)}<span class="ml-0.5 text-faint">pts</span>
							{#if c.rank !== null}<span class="ml-1.5 text-faint">#{c.rank}</span>{/if}
						{:else}
							<span class="text-faint">—</span>
						{/if}
					</span>

					<span class="hidden w-16 shrink-0 justify-end text-xs text-faint sm:flex">
						<RelativeTime date={c.created_at} tooltip={false} />
					</span>

					<DropdownMenu.Root>
						<DropdownMenu.Trigger>
							{#snippet child({ props: trigger })}
								<Button
									{...trigger}
									variant="ghost"
									size="xs"
									icon={Ellipsis}
									aria-label="Actions for {c.name}"
									class="opacity-0 group-hover/row:opacity-100 group-data-focused/row:opacity-100 data-[state=open]:opacity-100"
									onclick={(e: MouseEvent) => {
										e.preventDefault();
										e.stopPropagation();
									}}
								/>
							{/snippet}
						</DropdownMenu.Trigger>
						<DropdownMenu.Content align="end" class="w-52">
							<CompetitionMenu competition={c} {actions} canAdmin={app.isAdmin} />
						</DropdownMenu.Content>
					</DropdownMenu.Root>
				</ListRow>
			{/snippet}
		</ContextMenu.Trigger>
		<ContextMenu.Content class="w-52">
			<CompetitionMenu competition={c} {actions} canAdmin={app.isAdmin} />
		</ContextMenu.Content>
	</ContextMenu.Root>
{/snippet}

<Page breadcrumbs={[{ label: 'Competitions', icon: Trophy }]}>
	{#snippet actions()}
		<Button variant="primary" size="sm" icon={Plus} href="/competitions/new">
			New competition
		</Button>
	{/snippet}

	{#if loading}
		<SkeletonList rows={4} />
	{:else if failed}
		<LoadError error={all.error} what="competitions" onRetry={() => void all.reload()} />
	{:else if active.length === 0 && archived.length === 0}
		<EmptyState
			icon={Trophy}
			title="No competitions yet"
			description="Connect a CTFd instance to import its challenges, or create a manual competition for practice and unsupported platforms."
		>
			<Button variant="primary" size="sm" icon={Plus} href="/competitions/new">
				New competition
			</Button>
		</EmptyState>
	{:else}
		<List label="Competitions">
			<GroupHeader
				label="Active"
				count={active.length}
				bind:open={
					() => openGroups.current.active !== false,
					(v) => (openGroups.current = { ...openGroups.current, active: v })
				}
				controls="competitions-active"
			>
				{#snippet actions()}
					<Button
						variant="ghost"
						size="xs"
						icon={Plus}
						tooltip="New competition"
						href="/competitions/new"
					/>
				{/snippet}
			</GroupHeader>
			{#if openGroups.current.active !== false}
				<div id="competitions-active">
					{#each active as c (c.id)}
						{@render row(c)}
					{:else}
						<p class="px-4 py-3 text-sm text-muted">
							Every competition is archived. <a
								href="/competitions/new"
								class="font-medium text-fg hover:text-accent-text"
							>
								Create one
							</a> or restore an archived one.
						</p>
					{/each}
				</div>
			{/if}

			{#if archived.length}
				<GroupHeader
					label="Archived"
					count={archived.length}
					bind:open={
						() => !!openGroups.current.archived,
						(v) => (openGroups.current = { ...openGroups.current, archived: v })
					}
					controls="competitions-archived"
				>
					{#snippet icon()}<Archive class="size-3.5 text-faint" />{/snippet}
				</GroupHeader>
				{#if openGroups.current.archived}
					<div id="competitions-archived">
						{#each archived as c (c.id)}
							{@render row(c)}
						{/each}
					</div>
				{/if}
			{/if}
		</List>
	{/if}
</Page>

<ConfirmDialog
	bind:open={archiveOpen}
	title="Archive {archiveTarget?.name ?? 'competition'}?"
	description="Synchronisation stops and it leaves the sidebar. Nothing is deleted: challenges, messages and activity are kept, and you can restore it from the Archived group."
	confirmLabel="Archive"
	variant="danger"
	onConfirm={archive}
/>
