<script lang="ts" module>
	import type { Schema } from '$lib/api';
	import { FLAG_STATUS_LABEL } from '$lib/features/flags/flags';
	import {
		CHALLENGE_STATUS_LABEL,
		REPORTED_STATUS_LABEL,
		type ChallengeStatus,
		type ReportedStatus
	} from '$lib/types/domain';

	type Activity = Schema<'Activity'>;

	const str = (v: unknown): string =>
		typeof v === 'string' ? v : v === null || v === undefined ? '' : String(v);
	const challengeStatus = (v: unknown) =>
		CHALLENGE_STATUS_LABEL[v as ChallengeStatus]?.toLowerCase() ?? str(v);
	const reported = (v: unknown) =>
		REPORTED_STATUS_LABEL[v as ReportedStatus]?.toLowerCase() ?? str(v);
	type FlagStatus = Schema<'FlagStatus'>;
	const flagStatus = (v: unknown) => FLAG_STATUS_LABEL[v as FlagStatus]?.toLowerCase() ?? str(v);

	/**
	 * A flag activity in parts, so the value can be set in monospace:
	 * `flag.proposed` `{flag_id, value}`, `flag.submitted` `{flag_id, value, status, checked_by,
	 * result_message}`, `flag.dismissed` `{flag_id, value, message}`.
	 */
	export function flagActivity(activity: Activity): {
		verb: string;
		value: string;
		status: FlagStatus | null;
		/** Result or dismissal message (quoted when shown). */
		message: string;
	} | null {
		const d = activity.data ?? {};
		const value = str(d.value);
		switch (activity.kind as string) {
			case 'flag.proposed':
				return {
					verb: activity.actor.kind === 'agent' ? 'proposed flag' : 'entered flag',
					value,
					status: null,
					message: ''
				};
			case 'flag.submitted':
				return {
					verb: d.checked_by === 'manual' ? 'marked flag' : 'submitted flag',
					value,
					status: (str(d.status) || null) as FlagStatus | null,
					message: str(d.result_message)
				};
			case 'flag.dismissed':
				return { verb: 'dismissed flag', value, status: null, message: str(d.message) };
			default:
				return null;
		}
	}

	/** One-line description of an activity (actor name is rendered separately). */
	export function describeActivity(activity: Activity): string {
		const d = activity.data ?? {};
		switch (activity.kind as string) {
			case 'challenge.created':
				return d.source === 'sync'
					? 'imported the challenge from the provider'
					: 'created the challenge';
			case 'challenge.updated':
				return `edited ${Array.isArray(d.fields) ? (d.fields as string[]).join(', ') : 'the challenge'}`;
			case 'challenge.status_changed':
				return `changed status from ${challengeStatus(d.from)} to ${challengeStatus(d.to)}`;
			case 'challenge.official_solved':
				return 'confirmed the official solve on the provider';
			case 'challenge.points_changed':
				return `changed points from ${str(d.from)} to ${str(d.to)}`;
			case 'challenge.description_changed':
				return 'updated the description';
			case 'challenge.connection_info_changed':
				return 'updated the connection info';
			case 'challenge.attachments_changed': {
				const added = Array.isArray(d.added) ? (d.added as string[]) : [];
				const removed = Array.isArray(d.removed) ? (d.removed as string[]) : [];
				return (
					[
						added.length ? `added ${added.join(', ')}` : '',
						removed.length ? `removed ${removed.join(', ')}` : ''
					]
						.filter(Boolean)
						.join(' and ') || 'changed the attachments'
				);
			}
			case 'challenge.missing':
				return 'reports the challenge is no longer listed by the provider';
			case 'challenge.restored':
				return 'reports the challenge is listed by the provider again';
			case 'challenge.merged':
				return 'merged challenges into one workspace';
			case 'challenge.unmerged':
				return 'split a challenge out of the workspace';
			case 'participation.joined':
				return d.objective ? `joined · ${str(d.objective)}` : 'joined';
			case 'participation.left':
				return 'left';
			case 'participation.status_changed':
				return `reported ${reported(d.to)}${d.from ? ` (was ${reported(d.from)})` : ''}`;
			case 'participation.objective_changed':
				return d.objective ? `set objective · ${str(d.objective)}` : 'cleared the objective';
			case 'attachment.uploaded':
				return `uploaded ${str(d.name) || 'a file'}`;
			case 'flag.proposed':
			case 'flag.submitted':
			case 'flag.dismissed': {
				const f = flagActivity(activity);
				if (!f) break;
				const outcome = f.status ? `: ${flagStatus(f.status)}` : '';
				return `${f.verb} ${f.value}${outcome}${f.message ? ` (“${f.message}”)` : ''}`;
			}
			default:
				break;
		}
		return activity.kind.replace(/[._]/g, ' ');
	}
</script>

<script lang="ts">
	import {
		ArrowRightLeft,
		Ban,
		BadgeCheck,
		CircleCheck,
		CircleDot,
		CircleSlash,
		CircleX,
		FileUp,
		FlagTriangleRight,
		GitMerge,
		Hourglass,
		LogIn,
		LogOut,
		Pencil,
		Plus,
		RefreshCw,
		Target,
		TriangleAlert
	} from '@lucide/svelte';
	import RelativeTime from '$lib/components/ui/RelativeTime.svelte';
	import { cn } from '$lib/utils';
	import { actorName } from './format';

	let { activity }: { activity: Activity } = $props();

	const flag = $derived(flagActivity(activity));
	/** Verdict colour (tokens only): success, danger, needs a human. */
	const FLAG_TONE: Partial<Record<string, string>> = {
		correct: 'text-success',
		already_solved: 'text-info',
		incorrect: 'text-danger',
		rate_limited: 'text-warning',
		error: 'text-warning'
	};
	const flagTone = $derived(FLAG_TONE[flag?.status ?? ''] ?? '');

	const icon = $derived.by(() => {
		const kind = activity.kind as string;
		if (kind === 'flag.proposed') return FlagTriangleRight;
		if (kind === 'flag.dismissed') return Ban;
		if (kind === 'flag.submitted') {
			const status = flag?.status;
			if (status === 'correct') return CircleCheck;
			if (status === 'already_solved') return BadgeCheck;
			if (status === 'incorrect') return CircleX;
			if (status === 'rate_limited') return Hourglass;
			return TriangleAlert;
		}
		if (kind === 'participation.joined') return LogIn;
		if (kind === 'participation.left') return LogOut;
		if (kind === 'participation.status_changed') return ArrowRightLeft;
		if (kind === 'participation.objective_changed') return Target;
		if (kind === 'challenge.status_changed') return CircleDot;
		if (kind === 'challenge.official_solved') return BadgeCheck;
		if (kind === 'challenge.created') return Plus;
		if (kind === 'challenge.missing') return CircleSlash;
		if (kind === 'attachment.uploaded') return FileUp;
		if (kind.startsWith('challenge.merged') || kind.startsWith('challenge.unmerged'))
			return GitMerge;
		if (activity.actor.kind === 'system') return RefreshCw;
		return Pencil;
	});
	const Icon = $derived(icon);
</script>

<div class="flex min-h-7 items-center gap-3 px-3 text-xs text-muted">
	<span class="grid w-6 shrink-0 place-items-center">
		<Icon class={cn('size-3.5 text-faint', flagTone)} />
	</span>
	<p class="min-w-0 flex-1 truncate" title={flag ? describeActivity(activity) : undefined}>
		<span class="font-medium text-fg/85">{actorName(activity.actor)}</span>
		{#if flag}
			{flag.verb}
			<code class="rounded-sm bg-bg-muted px-1 py-px font-mono text-[11.5px] text-fg">
				{flag.value.length > 64 ? `${flag.value.slice(0, 63)}…` : flag.value}
			</code>
			{#if flag.status}
				<span class={cn('font-medium', flagTone)}>{flagStatus(flag.status)}</span>
			{/if}
			{#if flag.message}
				<span class="text-faint">· “{flag.message}”</span>
			{/if}
		{:else}
			{describeActivity(activity)}
		{/if}
		<span class="text-faint">·</span>
		<RelativeTime date={activity.created_at} class="text-xs text-faint" />
	</p>
</div>
