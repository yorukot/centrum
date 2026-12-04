<script lang="ts">
	import { CalendarClock, Hash, Shapes, Target } from '@lucide/svelte';
	import CategoryBadge from '$lib/components/domain/CategoryBadge.svelte';
	import ChallengeStatusIcon from '$lib/components/domain/ChallengeStatusIcon.svelte';
	import FreshnessIndicator from '$lib/components/domain/FreshnessIndicator.svelte';
	import MessageKindBadge from '$lib/components/domain/MessageKindBadge.svelte';
	import MessageKindIcon from '$lib/components/domain/MessageKindIcon.svelte';
	import OfficialSolveBadge from '$lib/components/domain/OfficialSolveBadge.svelte';
	import ParticipantChip from '$lib/components/domain/ParticipantChip.svelte';
	import PointsLabel from '$lib/components/domain/PointsLabel.svelte';
	import ReportedStatusBadge from '$lib/components/domain/ReportedStatusBadge.svelte';
	import SyncStatusIndicator from '$lib/components/domain/SyncStatusIndicator.svelte';
	import PropertyGroup from '$lib/components/ui/PropertyGroup.svelte';
	import PropertyRow from '$lib/components/ui/PropertyRow.svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import { toast } from '$lib/components/ui/toast';
	import FlagStatusBadge from '$lib/features/flags/FlagStatusBadge.svelte';
	import type { FlagStatus } from '$lib/features/flags/flags';
	import { MESSAGE_KINDS, REPORTED_STATUSES } from '$lib/types/domain';
	import { agents, humans, minutesAgo } from '../fixtures';
	import Section from '../Section.svelte';
	import Specimen from '../Specimen.svelte';

	const statusStates = [
		{ status: 'unsolved', official: 'unsolved', label: 'Unsolved' },
		{ status: 'solved', official: 'unknown', label: 'Solved (no provider)' },
		{ status: 'solved', official: 'unsolved', label: 'Solved · awaiting official' },
		{ status: 'unsolved', official: 'solved', label: 'Officially solved' }
	] as const;

	const flagStatuses: FlagStatus[] = [
		'pending',
		'submitting',
		'rate_limited',
		'error',
		'correct',
		'already_solved',
		'incorrect',
		'dismissed'
	];

	const categories = [
		'Web',
		'Pwn',
		'Reverse',
		'Crypto',
		'Forensics',
		'Misc',
		'Blockchain',
		'OSINT',
		'Hardware'
	];
</script>

<Section
	id="domain"
	title="Domain"
	description="CTF-specific building blocks. Reported status is self-reported by participants; freshness is computed from API requests. Neither claims an agent is running."
>
	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen
			label="ChallengeStatusIcon"
			code="<ChallengeStatusIcon status official tooltip />"
			class="flex-col items-start gap-2"
		>
			{#each statusStates as s (s.label)}
				<div class="flex items-center gap-2.5 text-sm">
					<ChallengeStatusIcon status={s.status} official={s.official} tooltip />
					<span class="text-fg">{s.label}</span>
					<code class="font-mono text-2xs text-faint">status={s.status} official={s.official}</code>
				</div>
			{/each}
		</Specimen>
		<Specimen
			label="OfficialSolveBadge"
			code="<OfficialSolveBadge official status solvedAt />"
			class="flex-col items-start gap-2"
		>
			<OfficialSolveBadge official="solved" solvedAt={minutesAgo(42)} />
			<OfficialSolveBadge official="unsolved" status="solved" />
			<OfficialSolveBadge official="unsolved" />
			<OfficialSolveBadge official="unknown" />
			<OfficialSolveBadge official="solved" solvedAt={minutesAgo(5)} size="md" />
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen
			label="CategoryBadge"
			code="<CategoryBadge category variant=&quot;pill|dot|swatch&quot; />"
			class="flex-col items-start"
		>
			<div class="flex flex-wrap gap-1.5">
				{#each categories as c (c)}<CategoryBadge category={c} />{/each}
			</div>
			<div class="flex flex-wrap gap-4">
				{#each categories.slice(0, 6) as c (c)}<CategoryBadge category={c} variant="dot" />{/each}
			</div>
			<div class="flex flex-wrap items-center gap-3">
				{#each categories.slice(0, 6) as c (c)}<CategoryBadge
						category={c}
						variant="swatch"
					/>{/each}
			</div>
		</Specimen>
		<Specimen
			label="PointsLabel · RelativeTime"
			code="<PointsLabel points /> · <RelativeTime date />"
			class="flex-col items-start"
		>
			<div class="flex items-center gap-4">
				<PointsLabel points={500} />
				<PointsLabel points={50} size="md" />
				<PointsLabel points={1337} unit={false} />
				<PointsLabel points={null} />
			</div>
			<div class="flex flex-wrap items-center gap-4 text-xs text-muted">
				<RelativeTime date={new Date().toISOString()} />
				<RelativeTime date={minutesAgo(3)} />
				<RelativeTime date={minutesAgo(130)} prefix="updated" />
				<RelativeTime date={minutesAgo(60 * 30)} format="long" />
				<RelativeTime date={minutesAgo(60 * 24 * 9)} />
				<RelativeTime date={null} fallback="never" />
			</div>
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen
			label="FlagStatusBadge"
			code="<FlagStatusBadge status size tooltip />"
			class="flex-col items-start"
		>
			<div class="flex flex-wrap gap-2">
				{#each flagStatuses as s (s)}<FlagStatusBadge status={s} />{/each}
			</div>
			<div class="flex flex-wrap gap-2">
				{#each flagStatuses.slice(4) as s (s)}<FlagStatusBadge status={s} size="md" />{/each}
			</div>
		</Specimen>
		<Specimen
			label="ReportedStatusBadge"
			code="<ReportedStatusBadge status variant prefixed />"
			class="flex-col items-start"
		>
			<div class="flex flex-wrap gap-2">
				{#each REPORTED_STATUSES as s (s)}<ReportedStatusBadge status={s} />{/each}
			</div>
			<div class="flex flex-wrap gap-4">
				{#each REPORTED_STATUSES as s (s)}<ReportedStatusBadge status={s} variant="inline" />{/each}
			</div>
			<div class="flex flex-wrap items-center gap-4 text-xs text-muted">
				<ReportedStatusBadge status="working" prefixed size="md" />
				{#each REPORTED_STATUSES as s (s)}<ReportedStatusBadge status={s} variant="dot" />{/each}
			</div>
		</Specimen>
		<Specimen
			label="FreshnessIndicator"
			code="<FreshnessIndicator freshness lastSeenAt />"
			class="flex-col items-start"
		>
			<FreshnessIndicator freshness="recent" lastSeenAt={minutesAgo(2)} />
			<FreshnessIndicator freshness="stale" lastSeenAt={minutesAgo(23)} />
			<FreshnessIndicator freshness="unknown" />
			<div class="flex items-center gap-3">
				<FreshnessIndicator freshness="recent" lastSeenAt={minutesAgo(1)} showLabel={false} />
				<FreshnessIndicator freshness="stale" lastSeenAt={minutesAgo(40)} showLabel={false} />
				<FreshnessIndicator freshness="unknown" showLabel={false} />
			</div>
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen
			label="MessageKindIcon · MessageKindBadge"
			code="<MessageKindBadge kind hideDiscussion />"
			class="flex-col items-start"
		>
			<div class="flex flex-wrap items-center gap-4">
				{#each MESSAGE_KINDS as k (k)}<MessageKindIcon kind={k} />{/each}
			</div>
			<div class="flex flex-wrap gap-2">
				{#each MESSAGE_KINDS as k (k)}<MessageKindBadge kind={k} />{/each}
			</div>
			<div class="flex flex-wrap gap-2">
				{#each MESSAGE_KINDS as k (k)}<MessageKindBadge kind={k} size="md" />{/each}
			</div>
		</Specimen>
		<Specimen
			label="ParticipantChip"
			code="<ParticipantChip kind name freshness variant />"
			class="flex-col items-start"
		>
			<div class="flex flex-wrap items-center gap-4">
				{#each humans.slice(0, 2) as p (p.id)}<ParticipantChip
						kind="human"
						name={p.name}
						id={p.id}
					/>{/each}
				{#each agents.slice(0, 2) as a (a.id)}
					<ParticipantChip
						kind="agent"
						name={a.name}
						id={a.id}
						freshness={a.freshness}
						meta={a.owner}
					/>
				{/each}
			</div>
			<div class="flex flex-wrap items-center gap-1.5">
				{#each agents as a (a.id)}
					<ParticipantChip
						kind="agent"
						name={a.name}
						id={a.id}
						freshness={a.freshness}
						variant="chip"
						onRemove={() => {}}
					/>
				{/each}
				<ParticipantChip kind="human" name="Ada Park" variant="chip" size="md" />
			</div>
		</Specimen>
	</div>

	<div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
		<Specimen
			label="SyncStatusIndicator"
			code="<SyncStatusIndicator status lastSuccessAt error onSync />"
			class="flex-col items-start"
		>
			<SyncStatusIndicator
				status="ok"
				lastSuccessAt={minutesAgo(1)}
				onSync={() => toast('Sync started')}
			/>
			<SyncStatusIndicator status="syncing" lastSuccessAt={minutesAgo(5)} />
			<SyncStatusIndicator
				status="failed"
				lastSuccessAt={minutesAgo(14)}
				error="CTFd answered 429 Too Many Requests"
				onSync={() => {}}
			/>
			<SyncStatusIndicator status="never" onSync={() => {}} />
			<SyncStatusIndicator status="manual" />
		</Specimen>
		<Specimen
			label="PropertyGroup · PropertyRow"
			code="<PropertyRow label icon>…</PropertyRow>"
			flush
		>
			<div class="p-3">
				<PropertyGroup title="Properties">
					<PropertyRow label="Status">
						<span class="flex items-center gap-2">
							<ChallengeStatusIcon status="unsolved" />Unsolved
						</span>
					</PropertyRow>
					<PropertyRow label="Official"><OfficialSolveBadge official="unsolved" /></PropertyRow>
					<PropertyRow label="Category" icon={Shapes}><CategoryBadge category="Web" /></PropertyRow>
					<PropertyRow label="Points" icon={Hash}><PointsLabel points={500} /></PropertyRow>
					<PropertyRow label="Objective" icon={Target} align="start">
						<span class="text-fg">Escaping the Jinja2 sandbox through the export path</span>
					</PropertyRow>
					<PropertyRow label="Last finding" icon={CalendarClock}>
						<RelativeTime date={minutesAgo(11)} class="text-muted" />
					</PropertyRow>
				</PropertyGroup>
			</div>
		</Specimen>
	</div>
</Section>
