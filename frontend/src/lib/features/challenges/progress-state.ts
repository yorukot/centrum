import type { Schema } from '$lib/api';
import { formatDuration, toDate } from '$lib/utils';

/**
 * Presentation of a challenge's automatic progress state
 * (docs/src/content/docs/product/challenges.md, "Progress states"). The server computes
 * everything (`progress_state`, `last_progress_at`, `attention`, `attached_agent_count` on
 * every `ChallengeSummary`):
 *
 * - `done`: solved (internal status or official solve, per challenge).
 * - `active`: meaningful activity in the workspace within `CENTRUM_STALL_AFTER` (`GET /info`
 *   `stall_after_seconds`).
 * - `stalled`: no recent progress, but agents are attached.
 * - `idle`: no recent progress and no agent attached ("No one").
 *
 * The state only changes when the list is refetched: the shell and the list reload on
 * realtime events and every minute.
 */
export type ProgressState = Schema<'ProgressState'>;
export type AttentionReason = Schema<'AttentionReason'>;

/** Group order in the challenge list (Done last). */
export const PROGRESS_STATES: readonly ProgressState[] = ['stalled', 'active', 'idle', 'done'];

export const PROGRESS_LABEL: Record<ProgressState, string> = {
	idle: 'No one',
	active: 'In progress',
	stalled: 'Stalled',
	done: 'Done'
};

/** Short reason labels (overview rows, chips). */
export const ATTENTION_LABEL: Record<AttentionReason, string> = {
	flag_pending: 'Flag waiting for review',
	blocked: 'Blocked',
	unanswered_request: 'Unanswered request',
	assigned_not_started: 'Not started',
	stalled: 'Stalled'
};

/** What these functions read; any `ChallengeSummary` or `Challenge` fits. */
export type ProgressInput = Pick<
	Schema<'ChallengeSummary'>,
	| 'progress_state'
	| 'last_progress_at'
	| 'attention'
	| 'attached_agent_count'
	| 'status'
	| 'official_status'
	| 'open_blocker_count'
	| 'blocked_participant_count'
>;

/** Thresholds from `GET /info`, for copy only (the server applies them). */
export interface ProgressThresholds {
	stallAfterSeconds?: number | null;
	unansweredRequestAfterSeconds?: number | null;
}

export function isDone(c: Pick<ProgressInput, 'progress_state'>): boolean {
	return c.progress_state === 'done';
}

/** Whether the server lists attention reasons for the challenge. */
export function needsAttention(c: Pick<ProgressInput, 'attention'>): boolean {
	return c.attention.length > 0;
}

/** "30m", "1h", "1h 30m" for a threshold in seconds; null when unknown. */
export function formatThreshold(seconds: number | null | undefined): string | null {
	if (!seconds || seconds <= 0) return null;
	const minutes = Math.round(seconds / 60);
	if (minutes < 60) return `${minutes}m`;
	const hours = Math.floor(minutes / 60);
	const rest = minutes % 60;
	return rest ? `${hours}h ${rest}m` : `${hours}h`;
}

/** Compact age of the latest progress ("47m", "3h", "2d"); null when there was none. */
export function progressAge(
	c: Pick<ProgressInput, 'last_progress_at'>,
	now: number
): string | null {
	const last = toDate(c.last_progress_at)?.getTime();
	if (last === undefined) return null;
	const minutes = Math.floor(Math.max(0, now - last) / 60_000);
	if (minutes < 60) return `${Math.max(1, minutes)}m`;
	const hours = Math.floor(minutes / 60);
	if (hours < 48) return `${hours}h`;
	return `${Math.floor(hours / 24)}d`;
}

/** Short tooltip: "In progress · last progress 5m ago", "Stalled · no progress for 47m". */
export function progressTooltip(c: ProgressInput, now: number): string {
	const age = progressAge(c, now);
	switch (c.progress_state) {
		case 'idle':
			return 'No one is working on this';
		case 'active':
			return age ? `In progress · last progress ${age} ago` : 'In progress';
		case 'stalled':
			return age ? `Stalled · no progress for ${age}` : 'Stalled · no progress yet';
		case 'done':
			return c.official_status === 'solved' ? 'Solved officially' : 'Solved';
	}
}

/**
 * Longer explanation for the challenge page badge, e.g. "Stalled: 2 agents attached, no
 * progress for 47m" or "Done: solved officially on CTFd".
 */
export function progressExplanation(
	c: ProgressInput,
	now: number,
	{
		provider = null,
		stallAfterSeconds
	}: { provider?: string | null } & Pick<ProgressThresholds, 'stallAfterSeconds'> = {}
): string {
	const agents = c.attached_agent_count;
	const attached = `${agents} agent${agents === 1 ? '' : 's'} attached`;
	const last = toDate(c.last_progress_at)?.getTime();
	const since = last === undefined ? null : formatDuration(last, now);
	const window = formatThreshold(stallAfterSeconds);
	const within = window ? ` (within ${window})` : '';
	switch (c.progress_state) {
		case 'idle':
			return since
				? `No one: no progress for ${since} and no agent attached`
				: 'No one: nobody has worked on this yet';
		case 'active':
			return `In progress: last progress ${since ? `${since} ago` : 'just now'}${within}`;
		case 'stalled':
			return `Stalled: ${attached}, ${since ? `no progress for ${since}` : 'no progress yet'}${
				window ? ` (more than ${window})` : ''
			}`;
		case 'done':
			if (c.official_status === 'solved')
				return `Done: solved officially${provider ? ` on ${provider}` : ''}`;
			return 'Done: marked solved';
	}
}

/** One line per attention reason, for the marker's tooltip. */
export function attentionText(
	c: ProgressInput,
	now: number,
	thresholds: ProgressThresholds = {}
): string[] {
	return c.attention.map((reason) => {
		switch (reason) {
			case 'stalled': {
				const age = progressAge(c, now);
				return age
					? `Stalled: no progress for ${age}`
					: 'Stalled: agents attached, no progress yet';
			}
			case 'blocked': {
				const parts = [
					c.open_blocker_count
						? `${c.open_blocker_count} open blocker message${c.open_blocker_count === 1 ? '' : 's'}`
						: '',
					c.blocked_participant_count
						? `${c.blocked_participant_count} agent${c.blocked_participant_count === 1 ? '' : 's'} reported blocked`
						: ''
				].filter(Boolean);
				return `Blocked: ${parts.join(', ') || 'an agent reported blocked'}`;
			}
			case 'unanswered_request': {
				const after = formatThreshold(thresholds.unansweredRequestAfterSeconds);
				return `Unanswered request: no reply${after ? ` for over ${after}` : ' yet'}`;
			}
			case 'assigned_not_started':
				return "Assigned, not started: an assigned agent hasn't checked in yet";
			case 'flag_pending':
				return 'Flag waiting for review: submit it or dismiss it on the Flags page';
			default:
				return String(reason);
		}
	});
}
