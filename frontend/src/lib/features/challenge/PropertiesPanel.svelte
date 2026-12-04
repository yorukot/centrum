<script lang="ts">
	import {
		Bot,
		CircleSlash,
		CloudDownload,
		GitMerge,
		Hash,
		Lightbulb,
		Plus,
		Split,
		UserPlus,
		X,
		User,
		UserRound
	} from '@lucide/svelte';
	import type { Schema } from '$lib/api';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import ChallengeStatusIcon from '$lib/components/domain/ChallengeStatusIcon.svelte';
	import FreshnessIndicator from '$lib/components/domain/FreshnessIndicator.svelte';
	import OfficialSolveBadge from '$lib/components/domain/OfficialSolveBadge.svelte';
	import PointsLabel from '$lib/components/domain/PointsLabel.svelte';
	import ReportedStatusBadge from '$lib/components/domain/ReportedStatusBadge.svelte';
	import Avatar from '$lib/components/ui/Avatar.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import PropertyGroup from '$lib/components/ui/PropertyGroup.svelte';
	import PropertyRow from '$lib/components/ui/PropertyRow.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import ProgressBadge from '$lib/features/challenges/ProgressBadge.svelte';
	import ProgressStateIcon from '$lib/features/challenges/ProgressStateIcon.svelte';
	import { progressTooltip } from '$lib/features/challenges/progress-state';
	import { app } from '$lib/stores/app.svelte';
	import { clock, cn, userAvatarUrl } from '$lib/utils';

	type Participant = Schema<'Participant'>;
	type ChallengeRef = Schema<'ChallengeRef'>;

	interface Props {
		challenge: Schema<'Challenge'>;
		participants: Participant[] | undefined;
		/** Former participants (left), shown on demand. */
		former?: Participant[];
		currentUserId: string | null;
		/** Provider name for the progress explanation ("CTFd"); null for manual competitions. */
		provider?: string | null;
		onMergeInto: () => void;
		onMergeFrom: () => void;
		onUnmerge: (ref: ChallengeRef, primary: { id: string; name: string }) => void;
		onToggleFormer?: (show: boolean) => void;
		/** Assign an existing agent here. */
		onAssignAgent?: () => void;
		/** Create a new agent assigned here. */
		onNewAgent?: () => void;
		onUnassignAgent?: (agent: Schema<'AgentRef'>) => void;
	}

	let {
		challenge,
		participants,
		former = [],
		currentUserId,
		provider = null,
		onMergeInto,
		onMergeFrom,
		onUnmerge,
		onToggleFormer,
		onAssignAgent,
		onNewAgent,
		onUnassignAgent
	}: Props = $props();

	/** Assigned agents that have not joined (yet): `assigned_not_started` until they check in. */
	const joinedAgentIds = $derived(
		new Set(
			(participants ?? []).flatMap((p) => (p.kind === 'agent' && p.agent ? [p.agent.id] : []))
		)
	);

	const humans = $derived((participants ?? []).filter((p) => p.kind === 'human'));
	const agents = $derived((participants ?? []).filter((p) => p.kind === 'agent'));
	const primary = $derived(challenge.merged_into);
	const merged = $derived(challenge.merged_challenges);

	let showFormer = $state(false);

	// Merge refs carry only the solve status; the sidebar's summaries have the progress fields.
	const summaries = $derived(new Map(app.challenges.map((c) => [c.id, c])));
</script>

{#snippet refIcon(ref: ChallengeRef)}
	{@const summary = summaries.get(ref.id)}
	{#if summary}
		<ProgressStateIcon
			state={summary.progress_state}
			tooltip={progressTooltip(summary, clock.now)}
		/>
	{:else}
		<ChallengeStatusIcon status={ref.status} official={ref.official_status} tooltip />
	{/if}
{/snippet}

{#snippet participantRow(p: Participant)}
	{@const isAgent = p.kind === 'agent'}
	<div class="flex flex-col gap-1 rounded-md px-2 py-1.5 hover:bg-surface-hover/60">
		<div class="flex min-w-0 items-center gap-2">
			{#if isAgent && p.agent}
				<Avatar name={p.agent.name} kind="agent" colorKey={p.agent.id} size="sm" />
				<a
					href="/challenges/{challenge.id}/agents/{p.agent.id}"
					class="min-w-0 truncate text-sm font-medium text-fg hover:underline"
				>
					{p.agent.name}
				</a>
			{:else if p.user}
				<Avatar
					name={p.user.display_name}
					src={userAvatarUrl(p.user)}
					colorKey={p.user.id}
					size="sm"
				/>
				<span class="min-w-0 truncate text-sm font-medium text-fg">
					{p.user.display_name}
					{#if p.user.id === currentUserId}<span class="ml-1 font-normal text-faint">
							(you)
						</span>{/if}
				</span>
			{/if}
			<span class="flex-1"></span>
			{#if p.left_at}
				<span class="text-2xs text-faint">
					left <RelativeTime date={p.left_at} class="text-2xs" />
				</span>
			{:else if isAgent}
				<ReportedStatusBadge status={p.status} variant="inline" class="shrink-0 text-xs" />
			{/if}
		</div>
		{#if p.objective}
			<p class="line-clamp-2 pl-7 text-xs text-muted" title={p.objective}>{p.objective}</p>
		{/if}
		{#if isAgent}
			<div class="flex items-center gap-1.5 pl-7 text-2xs text-faint">
				<FreshnessIndicator freshness={p.freshness} lastSeenAt={p.last_seen_at} class="text-2xs" />
				{#if p.agent}<span>· {p.agent.owner.display_name}</span>{/if}
			</div>
		{:else if p.last_activity_at}
			<p class="pl-7 text-2xs text-faint">
				last active <RelativeTime date={p.last_activity_at} class="text-2xs" />
			</p>
		{/if}
	</div>
{/snippet}

<div class="flex flex-col gap-5 px-4 py-4">
	<PropertyGroup title="Properties">
		<PropertyRow label="Progress">
			<ProgressBadge {challenge} {provider} variant="plain" />
		</PropertyRow>
		{#if challenge.competition.provider_kind !== 'manual'}
			<PropertyRow label="Official">
				<OfficialSolveBadge
					official={challenge.official_status}
					status={challenge.status}
					solvedAt={challenge.official_solved_at}
				/>
			</PropertyRow>
		{/if}
		<PropertyRow label="Category">
			<CategoryBadge category={challenge.category} variant="dot" size="md" />
		</PropertyRow>
		<PropertyRow label="Points">
			<PointsLabel points={challenge.points} size="md" />
		</PropertyRow>
		<PropertyRow label="Source">
			{#if challenge.is_local}
				<span class="text-sm text-muted">Local challenge</span>
			{:else if challenge.provider_presence === 'missing'}
				<span
					class="flex items-center gap-1.5 text-sm text-warning"
					title="No longer listed by the provider; history is kept"
				>
					<CircleSlash class="size-3.5" />Missing from provider
				</span>
			{:else}
				<span class="flex min-w-0 items-center gap-1.5 text-sm text-muted">
					<CloudDownload class="size-3.5 shrink-0 text-faint" />
					<span class="truncate">
						{challenge.competition.provider_kind === 'ctfd' ? 'CTFd' : 'Provider'}
						{#if challenge.external_id}<span class="font-mono text-xs text-faint">
								#{challenge.external_id}
							</span>{/if}
					</span>
				</span>
			{/if}
		</PropertyRow>
		{#if challenge.status === 'solved' && challenge.solved_by}
			<PropertyRow label="Marked solved">
				<span class="truncate text-sm text-muted">
					{challenge.solved_by.display_name} · <RelativeTime date={challenge.solved_at} />
				</span>
			</PropertyRow>
		{/if}
	</PropertyGroup>

	<PropertyGroup title="Latest">
		<PropertyRow label="Human" icon={User}>
			<RelativeTime
				date={challenge.last_human_update_at}
				class="text-sm text-muted"
				fallback="None yet"
			/>
		</PropertyRow>
		<PropertyRow label="Agent" icon={Bot}>
			<RelativeTime
				date={challenge.last_agent_activity_at}
				class="text-sm text-muted"
				fallback="None yet"
			/>
		</PropertyRow>
		<PropertyRow label="Finding" icon={Lightbulb}>
			<RelativeTime
				date={challenge.last_finding_at}
				class="text-sm text-muted"
				fallback="None yet"
			/>
		</PropertyRow>
		<PropertyRow label="Messages" icon={Hash}>
			<span class="tabular text-sm text-muted">{challenge.message_count}</span>
		</PropertyRow>
	</PropertyGroup>

	<PropertyGroup title="Assigned agents · {challenge.assigned_agents.length}">
		{#snippet actions()}
			{#if onAssignAgent}
				<Button
					variant="ghost"
					size="xs"
					icon={UserPlus}
					tooltip="Assign an existing agent…"
					onclick={onAssignAgent}
				/>
			{/if}
		{/snippet}
		{#if challenge.assigned_agents.length === 0}
			<p class="py-1 text-xs text-faint">
				No agent is assigned. Assigned agents get this challenge from <code class="font-mono">
					/me
				</code> when they check in.
			</p>
		{:else}
			<div class="-mx-2 flex flex-col">
				{#each challenge.assigned_agents as agent (agent.id)}
					<div
						class="group/assigned flex h-8 items-center gap-2 rounded-md px-2 hover:bg-surface-hover/60"
					>
						<Avatar name={agent.name} kind="agent" colorKey={agent.id} size="sm" />
						<a
							href="/agents/{agent.id}"
							class="min-w-0 flex-1 truncate text-sm font-medium text-fg hover:underline"
						>
							{agent.name}
						</a>
						{#if participants !== undefined && !joinedAgentIds.has(agent.id)}
							<span
								class="shrink-0 text-2xs text-faint"
								title="Assigned, but it has not checked in here yet"
							>
								not started
							</span>
						{/if}
						<span class="shrink-0 truncate text-2xs text-faint">{agent.owner.display_name}</span>
						{#if onUnassignAgent}
							<Button
								variant="ghost"
								size="xs"
								icon={X}
								tooltip="Unassign {agent.name}"
								class="opacity-0 group-hover/assigned:opacity-100 focus-visible:opacity-100"
								onclick={() => onUnassignAgent(agent)}
							/>
						{/if}
					</div>
				{/each}
			</div>
		{/if}
		{#if onNewAgent}
			<Button variant="ghost" size="xs" icon={Plus} class="-ml-1 self-start" onclick={onNewAgent}>
				New agent for this challenge
			</Button>
		{/if}
	</PropertyGroup>

	<PropertyGroup title="Humans · {humans.length}">
		{#if participants === undefined}
			<Skeleton class="h-8 w-full" />
		{:else if humans.length === 0}
			<p class="flex items-center gap-1.5 py-1 text-xs text-faint">
				<UserRound class="size-3.5" />No one yet: posting a message or uploading a file adds you
			</p>
		{:else}
			<div class="-mx-2 flex flex-col">
				{#each humans as p (p.id)}{@render participantRow(p)}{/each}
			</div>
		{/if}
	</PropertyGroup>

	<PropertyGroup title="Agents · {agents.length}">
		{#if participants === undefined}
			<Skeleton class="h-10 w-full" />
		{:else if agents.length === 0}
			<p class="flex items-center gap-1.5 py-1 text-xs text-faint">
				<Bot class="size-3.5" />No agents have joined
			</p>
		{:else}
			<div class="-mx-2 flex flex-col">
				{#each agents as p (p.id)}{@render participantRow(p)}{/each}
			</div>
		{/if}
		<p class="pt-1 text-2xs leading-4 text-faint">
			Statuses are reported by the agents. "Last seen" is the last API request Centrum observed.
		</p>
	</PropertyGroup>

	{#if onToggleFormer}
		<div class="-mt-3">
			<button
				type="button"
				class="text-2xs text-faint hover:text-muted"
				onclick={() => {
					showFormer = !showFormer;
					onToggleFormer?.(showFormer);
				}}
			>
				{showFormer ? 'Hide former participants' : 'Show former participants'}
			</button>
			{#if showFormer}
				<div class="-mx-2 mt-1 flex flex-col">
					{#each former as p (p.id)}{@render participantRow(p)}{:else}
						<p class="px-2 text-2xs text-faint">Nobody has left this challenge.</p>
					{/each}
				</div>
			{/if}
		</div>
	{/if}

	{#if primary}
		<PropertyGroup title="Workspace">
			<div class="flex flex-col gap-2 rounded-md border border-border bg-bg p-2.5">
				<p class="text-xs text-muted">Shares messages and participants with</p>
				<a
					href="/challenges/{primary.id}"
					class="flex min-w-0 items-center gap-2 text-sm font-medium text-fg hover:underline"
				>
					{@render refIcon(primary)}
					<span class="truncate">{primary.name}</span>
				</a>
				<Button
					variant="ghost"
					size="xs"
					icon={Split}
					class="-ml-1 self-start"
					onclick={() =>
						onUnmerge(
							{
								id: challenge.id,
								competition_id: challenge.competition_id,
								name: challenge.name,
								category: challenge.category,
								points: challenge.points,
								status: challenge.status,
								official_status: challenge.official_status
							},
							{ id: primary.id, name: primary.name }
						)}
				>
					Unmerge
				</Button>
			</div>
		</PropertyGroup>
	{:else}
		<PropertyGroup title="Merged challenges{merged.length ? ` · ${merged.length}` : ''}">
			{#snippet actions()}
				<Button
					variant="ghost"
					size="xs"
					icon={Plus}
					tooltip="Merge another challenge into this…"
					onclick={onMergeFrom}
				/>
			{/snippet}
			{#if merged.length === 0}
				<p class="text-xs text-faint">
					Merge related challenges (part 2, revenge, same binary) to share one timeline and one set
					of participants.
				</p>
			{:else}
				<div class="-mx-2 flex flex-col">
					{#each merged as ref (ref.id)}
						<div
							class="group/merged flex h-8 items-center gap-2 rounded-md px-2 hover:bg-surface-hover/60"
						>
							{@render refIcon(ref)}
							<a
								href="/challenges/{ref.id}"
								class="min-w-0 flex-1 truncate text-sm text-fg hover:underline"
							>
								{ref.name}
							</a>
							{#if ref.official_status === 'solved'}
								<span class="text-2xs text-status-official">official</span>
							{/if}
							<PointsLabel points={ref.points} unit={false} class="text-xs text-muted" />
							<Button
								variant="ghost"
								size="xs"
								icon={Split}
								tooltip="Unmerge"
								class={cn('opacity-0 group-hover/merged:opacity-100 focus-visible:opacity-100')}
								onclick={() => onUnmerge(ref, { id: challenge.id, name: challenge.name })}
							/>
						</div>
					{/each}
				</div>
			{/if}
			<Button
				variant="ghost"
				size="xs"
				icon={GitMerge}
				class="mt-1 -ml-1 self-start text-muted"
				onclick={onMergeInto}
			>
				Merge this into another…
			</Button>
		</PropertyGroup>
	{/if}
</div>
