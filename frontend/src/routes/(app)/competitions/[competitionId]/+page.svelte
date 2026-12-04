<script lang="ts">
	import { page } from '$app/state';
	import {
		Bot,
		ChevronRight,
		CircleAlert,
		ListTodo,
		RefreshCw,
		Settings,
		Trophy,
		UserRound
	} from '@lucide/svelte';
	import { untrack } from 'svelte';
	import { api, unwrap, type Schema } from '$lib/api';
	import { realtime } from '$lib/api/events';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import FreshnessIndicator from '$lib/components/domain/FreshnessIndicator.svelte';
	import PointsLabel from '$lib/components/domain/PointsLabel.svelte';
	import SyncStatusIndicator, {
		syncIndicatorStatus
	} from '$lib/components/domain/SyncStatusIndicator.svelte';
	import Page from '$lib/components/shell/Page.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import AvatarStack from '$lib/components/ui/AvatarStack.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import { onMergeEvent } from '$lib/features/challenges/merge';
	import {
		ATTENTION_LABEL,
		attentionText,
		formatThreshold,
		progressTooltip
	} from '$lib/features/challenges/progress-state';
	import ProgressStateIcon from '$lib/features/challenges/ProgressStateIcon.svelte';
	import SyncHistory from '$lib/features/competitions/SyncHistory.svelte';
	import { triggerSync } from '$lib/features/competitions/sync';
	import LoadError from '$lib/features/common/LoadError.svelte';
	import { useCommands } from '$lib/keyboard';
	import { app } from '$lib/stores/app.svelte';
	import { clock, cn, debounce, formatAbsolute, userAvatarUrl } from '$lib/utils';
	import { Resource } from '$lib/utils/resource.svelte';

	type Summary = Schema<'ChallengeSummary'>;

	const competitionId = $derived(page.params.competitionId ?? '');

	const overview = new Resource(() =>
		unwrap(
			api.GET('/competitions/{competitionId}/overview', {
				params: { path: { competitionId } }
			})
		)
	);
	const agents = new Resource(() => unwrap(api.GET('/agents')).then((r) => r.items));

	$effect(() => {
		const id = competitionId;
		untrack(() => {
			app.selectCompetition(id);
			void overview.reload({ silent: overview.data?.competition.id === id });
		});
	});
	$effect(() => {
		void app.teamId;
		untrack(() => void agents.reload({ silent: !!agents.data }));
	});

	const refresh = debounce(() => {
		void overview.reload({ silent: true });
		void agents.reload({ silent: true });
	}, 800);
	$effect(() => {
		const offs = [
			realtime.onAny((e) => {
				if (e.competition_id === competitionId) refresh();
			}),
			realtime.on('agent.assigned', () => refresh()),
			onMergeEvent(() => refresh()),
			realtime.onReconnect(() => refresh())
		];
		// Progress states are time-based on the server: refetch every minute.
		const timer = setInterval(() => refresh(), 60_000);
		return () => {
			offs.forEach((off) => off());
			clearInterval(timer);
			refresh.cancel();
		};
	});

	const o = $derived(overview.data?.competition.id === competitionId ? overview.data : undefined);
	const c = $derived(o?.competition ?? app.competitions.find((x) => x.id === competitionId));
	const provider = $derived(c?.provider_kind === 'ctfd');
	/**
	 * One solved count everywhere: a challenge is solved when it is marked solved or solved
	 * officially, the server's rule for `done` (`progress.done`). Per category it is counted
	 * from the challenge list (present challenges, like the category stats).
	 */
	const solvedTooltip = $derived(
		provider ? 'Marked solved by the team or solved officially on CTFd' : 'Marked solved'
	);
	const doneByCategory = $derived.by(() => {
		const counts: Record<string, number> = {};
		for (const ch of app.challenges) {
			if (ch.competition_id !== competitionId || ch.provider_presence !== 'present') continue;
			if (ch.progress_state === 'done') counts[ch.category] = (counts[ch.category] ?? 0) + 1;
		}
		return counts;
	});
	const listLoaded = $derived(app.challenges.some((ch) => ch.competition_id === competitionId));
	const stallWindow = $derived(formatThreshold(app.info?.stall_after_seconds) ?? '30m');
	const recentAgents = $derived(
		(agents.data ?? [])
			.filter((a) => !a.archived_at && a.freshness === 'recent')
			.sort((a, b) => Date.parse(b.last_seen_at ?? '') - Date.parse(a.last_seen_at ?? ''))
	);

	let syncing = $state(false);
	async function syncNow() {
		syncing = true;
		try {
			const run = await triggerSync(competitionId);
			if (run) void overview.reload({ silent: true });
		} finally {
			syncing = false;
		}
	}

	const challengesHref = $derived(`/competitions/${competitionId}/challenges`);

	useCommands(() => [
		{
			id: 'overview.challenges',
			label: 'Open challenge list',
			group: 'Competition',
			icon: ListTodo,
			href: challengesHref,
			priority: 10
		},
		...(provider
			? [
					{
						id: 'overview.sync',
						label: 'Sync now',
						group: 'Competition',
						icon: RefreshCw,
						priority: 9,
						run: syncNow
					}
				]
			: [])
	]);
</script>

{#snippet stat(value: number | string, label: string, href?: string, tone?: string, title?: string)}
	<svelte:element
		this={href ? 'a' : 'div'}
		{href}
		{title}
		class={cn(
			'flex min-w-0 flex-col gap-0.5 px-4 py-3',
			href && 'rounded-md hover:bg-surface-hover/70'
		)}
	>
		<span class={cn('tabular text-xl leading-7 font-semibold tracking-[-0.01em] text-fg', tone)}>
			{value}
		</span>
		<span class="truncate text-xs text-muted">{label}</span>
	</svelte:element>
{/snippet}

{#snippet challengeRow(ch: Summary, meta: 'progress' | 'attention')}
	<a
		href="/challenges/{ch.id}"
		class="group/row flex h-9 min-w-0 items-center gap-2.5 px-3 text-sm hover:bg-surface-hover/70"
	>
		<ProgressStateIcon
			state={ch.progress_state}
			tooltip={progressTooltip(ch, clock.now)}
			attention={attentionText(ch, clock.now, app.thresholds)}
			reasons={ch.attention}
		/>
		<span class="min-w-0 truncate text-fg">{ch.name}</span>
		<CategoryBadge
			category={ch.category}
			variant="dot"
			class="hidden shrink-0 text-xs text-muted sm:flex"
		/>
		<span class="flex-1"></span>
		{#if ch.active_agent_count}
			<span
				class="flex shrink-0 items-center gap-1 tabular text-xs text-muted"
				title="Agents reporting working, seen recently"
			>
				<Bot class="size-3.5 text-faint" />{ch.active_agent_count}
			</span>
		{/if}
		{#if ch.human_participants.length}
			<AvatarStack
				people={ch.human_participants.map((u) => ({
					name: u.display_name,
					id: u.id,
					src: userAvatarUrl(u)
				}))}
				max={3}
				size="xs"
				class="shrink-0"
			/>
		{/if}
		{#if meta === 'attention'}
			<span
				class={cn(
					'w-36 shrink-0 truncate text-right text-xs',
					ch.attention.includes('blocked') ? 'text-danger' : 'text-muted'
				)}
			>
				{ch.attention.map((r) => ATTENTION_LABEL[r]).join(' · ')}
			</span>
		{:else}
			<span class="w-16 shrink-0 text-right text-xs text-faint">
				{#if ch.last_progress_at}
					<RelativeTime date={ch.last_progress_at} />
				{/if}
			</span>
		{/if}
	</a>
{/snippet}

{#snippet section(
	title: string,
	icon: typeof Bot,
	rows: Summary[],
	empty: string,
	meta: 'progress' | 'attention',
	hint?: string,
	tone?: string
)}
	{@const Icon = icon}
	<section class="flex min-w-0 flex-col overflow-hidden rounded-lg border border-border">
		<header class="flex h-9 items-center gap-2 border-b border-border bg-bg-subtle px-3">
			<Icon class={cn('size-3.5 text-faint', tone)} />
			<h2 class="text-xs font-medium text-fg">{title}</h2>
			<span class="tabular text-xs text-faint">{rows.length}</span>
			<span class="flex-1"></span>
			{#if hint}<span class="truncate text-2xs text-faint">{hint}</span>{/if}
		</header>
		{#if rows.length === 0}
			<p class="px-3 py-4 text-xs text-faint">{empty}</p>
		{:else}
			<div class="flex max-h-[324px] flex-col overflow-y-auto">
				{#each rows as ch (ch.id)}{@render challengeRow(ch, meta)}{/each}
			</div>
		{/if}
	</section>
{/snippet}

<Page
	title={c ? `${c.name} · Overview` : 'Overview'}
	breadcrumbs={[
		{ label: 'Competitions', href: '/competitions', icon: Trophy },
		{ label: c?.name ?? 'Competition', href: challengesHref },
		{ label: 'Overview' }
	]}
>
	{#snippet actions()}
		{#if o && provider}
			<SyncStatusIndicator
				status={syncing
					? 'syncing'
					: syncIndicatorStatus(o.sync.current_run ? 'running' : o.sync.last_sync_status, 'ctfd')}
				lastSuccessAt={o.sync.last_successful_sync_at}
				error={o.sync.last_sync_error}
				onSync={syncNow}
			/>
		{/if}
		<Button size="sm" icon={ListTodo} href={challengesHref}>Challenges</Button>
	{/snippet}

	{#if overview.error && !o}
		<LoadError
			error={overview.error}
			what="the competition overview"
			onRetry={() => overview.reload()}
		/>
	{:else if !o}
		<div class="mx-auto flex w-full max-w-[1120px] flex-col gap-6 px-8 py-8">
			<Skeleton class="h-7 w-64" />
			<Skeleton class="h-20 w-full" />
			<div class="grid grid-cols-2 gap-4">
				<Skeleton class="h-56 w-full" />
				<Skeleton class="h-56 w-full" />
			</div>
		</div>
	{:else}
		{@const comp = o.competition}
		<div class="h-full overflow-y-auto">
			<div class="mx-auto flex w-full max-w-[1120px] flex-col gap-6 px-8 pt-7 pb-12">
				<header class="flex flex-col gap-1">
					<h1 class="text-2xl font-semibold tracking-[-0.018em] text-fg">{comp.name}</h1>
					<p class="flex flex-wrap items-center gap-x-2 text-sm text-muted">
						<span>{provider ? 'CTFd' : 'Manual competition'}</span>
						{#if comp.integration}
							<span class="text-faint">·</span>
							<a
								href={comp.integration.base_url}
								target="_blank"
								rel="noreferrer"
								class="hover:text-fg hover:underline"
							>
								{comp.integration.base_url.replace(/^https?:\/\//, '')}
							</a>
						{/if}
						{#if comp.starts_at || comp.ends_at}
							<span class="text-faint">·</span>
							<span title="{formatAbsolute(comp.starts_at)} – {formatAbsolute(comp.ends_at)}">
								{#if comp.ends_at && Date.parse(comp.ends_at) > Date.now()}
									ends <RelativeTime date={comp.ends_at} />
								{:else if comp.ends_at}
									ended <RelativeTime date={comp.ends_at} />
								{:else}
									started <RelativeTime date={comp.starts_at} />
								{/if}
							</span>
						{/if}
						{#if !provider}
							<span class="text-faint">·</span>
							<span>Solves are marked by the team; there is no official result.</span>
						{/if}
					</p>
					{#if comp.description.trim()}
						<p class="max-w-3xl pt-1 text-sm text-muted">{comp.description}</p>
					{/if}
				</header>

				<div
					class="flex flex-wrap items-stretch divide-x divide-border rounded-lg border border-border"
				>
					{@render stat(o.totals.present, 'challenges', challengesHref)}
					{@render stat(
						o.progress.done,
						'solved',
						undefined,
						o.progress.done ? 'text-status-solved' : '',
						solvedTooltip
					)}
					{@render stat(
						o.progress.active,
						'in progress',
						undefined,
						'',
						`Meaningful activity within ${stallWindow}`
					)}
					{@render stat(
						o.progress.stalled,
						'stalled',
						undefined,
						o.progress.stalled ? 'text-warning' : '',
						`Agents attached, no progress for more than ${stallWindow}`
					)}
					{@render stat(o.progress.idle, 'no one', undefined, '', 'No progress, no agent attached')}
					{#if o.totals.missing}
						{@render stat(o.totals.missing, 'missing from provider', undefined, 'text-warning')}
					{/if}
					{#if comp.score !== null}
						{@render stat(comp.score.toLocaleString(), 'score')}
					{/if}
					{#if comp.rank !== null}
						{@render stat(`#${comp.rank}`, 'rank')}
					{/if}
					<div
						class="flex min-w-0 flex-1 flex-col justify-center gap-1 px-4 py-3 text-xs text-muted"
					>
						<span class="flex items-center gap-1.5">
							<Bot class="size-3.5 text-faint" />
							<span class="tabular font-medium text-fg">{o.active_agent_count}</span> agents working
							<span class="text-faint">· {o.recently_seen_agent_count} seen recently</span>
						</span>
						<span class="flex items-center gap-1.5">
							<UserRound class="size-3.5 text-faint" />
							<span class="tabular font-medium text-fg">{o.active_human_count}</span> humans working
						</span>
					</div>
				</div>

				<section class="flex flex-col overflow-hidden rounded-lg border border-border">
					<div
						class="grid h-9 grid-cols-[minmax(0,1.3fr)_minmax(0,2fr)_72px_64px_72px_20px] items-center gap-4 border-b border-border bg-bg-subtle px-3 text-2xs font-medium text-faint"
					>
						<span>Category</span>
						<span>Progress</span>
						<span class="text-right">Solved</span>
						<span class="text-right">Agents</span>
						<span class="text-right">Points</span>
						<span></span>
					</div>
					{#each o.categories as cat (cat.name)}
						<!-- Before the list loads, the larger of the two counts is a lower bound. -->
						{@const solved = listLoaded
							? (doneByCategory[cat.name] ?? 0)
							: Math.max(cat.official_solved_count, cat.internal_solved_count)}
						{@const pct = cat.challenge_count ? (solved / cat.challenge_count) * 100 : 0}
						<a
							href="{challengesHref}?category={encodeURIComponent(cat.name)}"
							class="group/cat grid h-9 grid-cols-[minmax(0,1.3fr)_minmax(0,2fr)_72px_64px_72px_20px] items-center gap-4 border-b border-border/60 px-3 text-sm last:border-0 hover:bg-surface-hover/70"
						>
							<CategoryBadge category={cat.name} variant="dot" size="md" class="min-w-0" />
							<span
								class="relative h-1.5 overflow-hidden rounded-full bg-bg-muted"
								aria-hidden="true"
							>
								<span
									class="absolute inset-y-0 left-0 rounded-full bg-status-solved"
									style:width="{pct}%"
								></span>
							</span>
							<span class="text-right tabular text-xs text-muted">
								<span class="text-fg">{solved}</span> / {cat.challenge_count}
							</span>
							<span class="text-right tabular text-xs text-muted">
								{cat.active_agent_count || '—'}
							</span>
							<span class="text-right">
								<PointsLabel points={cat.points_total} unit={false} class="text-xs text-muted" />
							</span>
							<ChevronRight class="size-3.5 text-faint opacity-0 group-hover/cat:opacity-100" />
						</a>
					{:else}
						<p class="px-3 py-4 text-xs text-faint">No challenges yet.</p>
					{/each}
				</section>

				<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
					{@render section(
						'Needs attention',
						CircleAlert,
						o.attention,
						'Nothing needs a human right now.',
						'attention',
						'most urgent first',
						o.attention.some((ch) => ch.attention.includes('blocked')) ? 'text-danger' : ''
					)}
					{@render section(
						'Being worked on',
						ListTodo,
						o.working_on,
						`No progress anywhere in the last ${stallWindow}.`,
						'progress',
						'last progress'
					)}

					<section class="flex min-w-0 flex-col overflow-hidden rounded-lg border border-border">
						<header class="flex h-9 items-center gap-2 border-b border-border bg-bg-subtle px-3">
							<Bot class="size-3.5 text-faint" />
							<h2 class="text-xs font-medium text-fg">Agents seen recently</h2>
							<span class="tabular text-xs text-faint">{recentAgents.length}</span>
							<span class="flex-1"></span>
							<a href="/agents" class="text-2xs text-faint hover:text-muted">All agents</a>
						</header>
						{#if agents.loading && !agents.data}
							<div class="p-3"><Skeleton class="h-16 w-full" /></div>
						{:else if recentAgents.length === 0}
							<p class="px-3 py-4 text-xs text-faint">
								No agent has made an API request within the stale threshold.
							</p>
						{:else}
							<div class="flex max-h-[324px] flex-col overflow-y-auto">
								{#each recentAgents as agent (agent.id)}
									<a
										href="/agents/{agent.id}"
										class="flex h-9 items-center gap-2.5 px-3 text-sm hover:bg-surface-hover/70"
									>
										<Avatar name={agent.name} kind="agent" colorKey={agent.id} size="xs" />
										<span class="min-w-0 truncate text-fg">{agent.name}</span>
										<span class="hidden truncate text-xs text-faint sm:inline">
											{agent.owner.display_name}
										</span>
										<span class="flex-1"></span>
										{#if agent.assignment}
											<span
												class="max-w-40 shrink truncate text-xs text-muted"
												title="Assigned to {agent.assignment.challenge_name}"
											>
												on {agent.assignment.challenge_name}
											</span>
										{:else}
											<span class="shrink-0 text-xs text-faint">unassigned</span>
										{/if}
										<FreshnessIndicator
											freshness={agent.freshness}
											lastSeenAt={agent.last_seen_at}
											class="w-28 shrink-0 justify-end text-xs"
										/>
									</a>
								{/each}
							</div>
						{/if}
					</section>
				</div>

				{#if provider}
					<section class="flex flex-col overflow-hidden rounded-lg border border-border">
						<header class="flex h-9 items-center gap-2 border-b border-border bg-bg-subtle px-3">
							<RefreshCw class="size-3.5 text-faint" />
							<h2 class="text-xs font-medium text-fg">Sync</h2>
							<span class="truncate text-2xs text-faint">
								{#if o.sync.last_successful_sync_at}
									Last successful <RelativeTime
										date={o.sync.last_successful_sync_at}
										class="text-2xs"
									/>
								{:else}
									Never synced successfully
								{/if}
								{#if o.sync.sync_enabled && o.sync.next_sync_at}
									· next <RelativeTime date={o.sync.next_sync_at} class="text-2xs" />
								{:else if !o.sync.sync_enabled}
									· automatic sync off
								{/if}
							</span>
							<span class="flex-1"></span>
							<Button
								variant="ghost"
								size="xs"
								icon={Settings}
								href="/settings/integrations?competition={comp.id}"
							>
								Settings
							</Button>
							<Button
								variant="ghost"
								size="xs"
								icon={RefreshCw}
								loading={syncing || !!o.sync.current_run}
								onclick={syncNow}
							>
								Sync now
							</Button>
						</header>
						{#if o.sync.last_sync_status === 'failed' && o.sync.last_sync_error}
							<p class="border-b border-border px-3 py-2 text-xs text-danger">
								Last run failed: {o.sync.last_sync_error}. Showing data from the last successful
								sync.
							</p>
						{/if}
						{#if o.sync.recent_runs.length}
							<SyncHistory runs={o.sync.recent_runs.slice(0, 5)} />
						{:else}
							<p class="px-3 py-4 text-xs text-faint">No sync runs yet.</p>
						{/if}
					</section>
				{/if}

				<p class="text-2xs text-faint">
					Updated <RelativeTime date={o.generated_at} class="text-2xs" />. Agent statuses are
					reported by the agents; "seen" means Centrum observed an API request.
				</p>
			</div>
		</div>
	{/if}
</Page>
