import { goto } from '$app/navigation';
import { ApiError, api, toProblem, unwrap, type Schema } from '$lib/api';
import { toast } from '$lib/components/ui/toast';

/**
 * Flags with human approval (openapi.yaml "Flags (human approval)"): agents propose flags,
 * a human submits them to the CTF (or records the verdict by hand) or dismisses them.
 * Everything here is presentation and thin API calls; the server decides what is allowed.
 */
export type Flag = Schema<'Flag'>;
export type FlagCreated = Schema<'FlagCreated'>;
export type FlagStatus = Schema<'FlagStatus'>;
export type FlagCounts = Schema<'FlagCounts'>;
export type FlagVerdict = Schema<'FlagVerdict'>;

/** What a human can do to a flag. */
export type FlagAction = 'submit' | 'correct' | 'incorrect' | 'dismiss';

/** Waiting for a human (`counts.open`, the attention reason `flag_pending`). */
export const OPEN_FLAG_STATUSES: readonly FlagStatus[] = ['pending', 'rate_limited', 'error'];
/** `submitFlag` and `setFlagVerdict` accept these (a dismissed flag can still be sent). */
const SENDABLE: readonly FlagStatus[] = ['pending', 'rate_limited', 'error', 'dismissed'];
/** Final verdicts: the value is never sent again. */
const JUDGED: readonly FlagStatus[] = ['correct', 'incorrect', 'already_solved'];

export function isOpen(flag: Pick<Flag, 'status'>): boolean {
	return OPEN_FLAG_STATUSES.includes(flag.status);
}

export function isJudged(flag: Pick<Flag, 'status'>): boolean {
	return JUDGED.includes(flag.status);
}

/** Whether the action makes sense for the flag now (the server checks again). */
export function canDo(flag: Pick<Flag, 'status' | 'can_submit'>, action: FlagAction): boolean {
	switch (action) {
		case 'submit':
			return flag.can_submit && SENDABLE.includes(flag.status);
		case 'correct':
		case 'incorrect':
			return !flag.can_submit && SENDABLE.includes(flag.status);
		case 'dismiss':
			return isOpen(flag);
	}
}

export const FLAG_STATUS_LABEL: Record<FlagStatus, string> = {
	pending: 'Pending',
	submitting: 'Submitting',
	correct: 'Correct',
	incorrect: 'Incorrect',
	already_solved: 'Already solved',
	rate_limited: 'Rate limited',
	error: 'Error',
	dismissed: 'Dismissed'
};

/** Tooltip of the status chip. */
export const FLAG_STATUS_HINT: Record<FlagStatus, string> = {
	pending: 'Waiting for a human to submit or dismiss it',
	submitting: 'Being sent to the CTF',
	correct: 'Accepted',
	incorrect: 'Rejected; it is never sent again',
	already_solved:
		'The CTF says the team had already solved the challenge (the value was not judged)',
	rate_limited: 'The CTF asked to slow down; submit it again later',
	error: 'The CTF could not be reached or the outcome is unknown; check the CTF before retrying',
	dismissed: 'Rejected without sending it'
};

// ----- list filters ------------------------------------------------------------------------

export type FlagFilter = 'open' | 'correct' | 'incorrect' | 'dismissed' | 'all';

export interface FlagFilterOption {
	value: FlagFilter;
	label: string;
	/** `status` query values; null lists everything. */
	statuses: FlagStatus[] | null;
	count: (counts: FlagCounts) => number;
	/** Empty state of the filter. */
	empty: { title: string; description: string };
}

export const FLAG_FILTERS: readonly FlagFilterOption[] = [
	{
		value: 'open',
		label: 'Open',
		// In-flight submissions stay visible next to the flags waiting for a human.
		statuses: ['pending', 'submitting', 'rate_limited', 'error'],
		count: (c) => c.open + c.submitting,
		empty: {
			title: 'Nothing to review',
			description:
				'No flag is waiting for a human. Flags that agents propose show up here right away.'
		}
	},
	{
		value: 'correct',
		label: 'Correct',
		statuses: ['correct', 'already_solved'],
		count: (c) => c.correct + c.already_solved,
		empty: { title: 'No correct flags yet', description: 'Accepted flags are listed here.' }
	},
	{
		value: 'incorrect',
		label: 'Incorrect',
		statuses: ['incorrect'],
		count: (c) => c.incorrect,
		empty: {
			title: 'No incorrect flags',
			description: 'Rejected values are kept here so nobody tries them again.'
		}
	},
	{
		value: 'dismissed',
		label: 'Dismissed',
		statuses: ['dismissed'],
		count: (c) => c.dismissed,
		empty: {
			title: 'No dismissed flags',
			description: 'Flags rejected without sending them are listed here.'
		}
	},
	{
		value: 'all',
		label: 'All',
		statuses: null,
		count: (c) => c.total,
		empty: { title: 'No flags', description: 'Nothing has been proposed or entered yet.' }
	}
];

export function isFlagFilter(value: unknown): value is FlagFilter {
	return FLAG_FILTERS.some((f) => f.value === value);
}

export function flagFilter(value: FlagFilter): FlagFilterOption {
	return FLAG_FILTERS.find((f) => f.value === value) ?? FLAG_FILTERS[0]!;
}

// ----- people ------------------------------------------------------------------------------

/** "codex-1" or "Alice" (or "You"). */
export function proposerName(flag: Pick<Flag, 'proposed_by'>, meId?: string | null): string {
	const p = flag.proposed_by;
	if (p.kind === 'agent' && p.agent) return p.agent.name;
	if (p.user) return meId && p.user.id === meId ? 'You' : p.user.display_name;
	return 'Someone';
}

function personName(user: { id: string; display_name: string } | null, meId?: string | null) {
	if (!user) return null;
	return meId && user.id === meId ? 'you' : user.display_name;
}

/**
 * The outcome in words, one line: "“Incorrect” · submitted by Alice", "Dismissed by Centrum ·
 * Challenge solved", "Waiting for review". Null when there is nothing to say.
 */
export function outcomeLine(flag: Flag, meId?: string | null): string | null {
	const quote = flag.result_message ? `“${flag.result_message}”` : null;
	switch (flag.status) {
		case 'pending':
			return null;
		case 'submitting':
			return 'Sending to the CTF…';
		case 'rate_limited':
		case 'error':
			return flag.result_message ?? FLAG_STATUS_HINT[flag.status];
		case 'dismissed': {
			// No `dismissed_by`: Centrum dismissed it (e.g. the challenge got solved).
			const by = personName(flag.dismissed_by, meId) ?? 'Centrum';
			return [`Dismissed by ${by}`, flag.result_message].filter(Boolean).join(' · ');
		}
		default: {
			const by = personName(flag.submitted_by, meId);
			const who =
				flag.checked_by === 'manual'
					? by
						? `marked by ${by}`
						: 'marked by hand'
					: by
						? `submitted by ${by}`
						: null;
			return [quote, who].filter(Boolean).join(' · ') || null;
		}
	}
}

// ----- outcomes and errors -----------------------------------------------------------------

export type OutcomeTone = 'success' | 'error' | 'warning' | 'info' | 'neutral';

export interface Outcome {
	tone: OutcomeTone;
	title: string;
	description?: string;
}

/** What happened after a submission or verdict, for toasts and the inline result. */
export function outcomeOf(flag: Flag): Outcome {
	const message = flag.result_message ?? undefined;
	switch (flag.status) {
		case 'correct':
			return {
				tone: 'success',
				title: 'Correct',
				description: `${flag.challenge.name} is solved.${message && message !== 'Correct' ? ` “${message}”` : ''}`
			};
		case 'already_solved':
			return {
				tone: 'info',
				title: 'Already solved',
				description: `The CTF says the team had already solved ${flag.challenge.name}.`
			};
		case 'incorrect':
			return { tone: 'error', title: 'Incorrect', description: message };
		case 'rate_limited':
			return {
				tone: 'warning',
				title: 'Rate limited',
				description: message ?? 'The CTF asked to slow down. Submit it again in a moment.'
			};
		case 'error':
			return {
				tone: 'warning',
				title: 'Could not check the flag',
				description: message ?? 'Check the CTF before retrying: the outcome is unknown.'
			};
		case 'dismissed':
			return { tone: 'neutral', title: 'Dismissed', description: message };
		case 'submitting':
			return { tone: 'neutral', title: 'Submitting…' };
		case 'pending':
			return flag.can_submit
				? { tone: 'neutral', title: 'Added', description: 'Waiting for someone to submit it.' }
				: {
						tone: 'neutral',
						title: 'Added',
						description: 'Try it on the CTF, then mark it correct or incorrect.'
					};
	}
}

/**
 * The inline result of entering a flag. A duplicate says so ("Already tried: incorrect");
 * one this request just sent (it was still open) reads like a fresh result.
 */
export function createdOutcome(flag: FlagCreated, sentNow: boolean): Outcome {
	if (!flag.duplicate || sentNow) {
		const outcome = outcomeOf(flag);
		return flag.duplicate
			? { ...outcome, description: joinText('It was already listed.', outcome.description) }
			: outcome;
	}
	const status = FLAG_STATUS_LABEL[flag.status].toLowerCase();
	const by = proposerName(flag);
	if (isJudged(flag)) {
		return {
			tone: flag.status === 'incorrect' ? 'error' : flag.status === 'correct' ? 'success' : 'info',
			title: `Already tried: ${status}`,
			description: joinText(
				flag.result_message ? `“${flag.result_message}”` : undefined,
				'Centrum never sends a judged value again.'
			)
		};
	}
	if (flag.status === 'dismissed') {
		return {
			tone: 'neutral',
			title: 'Already tried: dismissed',
			description: joinText(
				flag.result_message ?? undefined,
				'Submit it from the list to send it anyway.'
			)
		};
	}
	return {
		tone: 'neutral',
		title: `Already listed: ${status}`,
		description: `${by} proposed it already.`
	};
}

/** Sentences and quotes joined with " · " (a message from the CTF is not a sentence). */
function joinText(...parts: (string | undefined)[]): string | undefined {
	const text = parts.filter(Boolean).join(' · ');
	return text || undefined;
}

/** Problem codes whose answer means our copy of the flag is out of date (refetch). */
export const STALE_FLAG_PROBLEMS = [
	'flag-checked',
	'flag-submitting',
	'not-submittable',
	'provider-managed',
	'not-found'
];

/** Human wording for the flag endpoints' problems (409s in particular). */
export function flagErrorText(error: unknown, fallbackTitle: string): Outcome {
	const failure = error instanceof ApiError ? error : new ApiError(toProblem(error));
	switch (failure.code) {
		case 'flag-checked':
			return {
				tone: 'error',
				title: 'This flag already has a verdict',
				description:
					'Someone else got there first, and Centrum never sends a judged value again. The list is now up to date.'
			};
		case 'flag-submitting':
			return {
				tone: 'warning',
				title: 'Already being submitted',
				description:
					'Someone is submitting this flag right now. The result appears as soon as the CTF answers.'
			};
		case 'not-submittable':
			return {
				tone: 'error',
				title: 'Centrum can’t submit this flag',
				description:
					'Centrum has no credentials to submit flags for this challenge. Try it on the CTF yourself, then use Mark correct or Mark incorrect.'
			};
		case 'provider-managed':
			return {
				tone: 'error',
				title: 'The CTF checks this flag',
				description:
					'Centrum submits flags for this challenge to the CTF, so the verdict can’t be set by hand. Use Submit instead.'
			};
		case 'not-found':
			return {
				tone: 'error',
				title: 'Flag not found',
				description:
					'It may have been removed with its challenge, or this server has no flag list yet.'
			};
		case 'validation': {
			const errors = failure.problem.errors ?? [];
			return {
				tone: 'error',
				title: fallbackTitle,
				description: errors.length
					? errors.map((e) => e.message).join(' ')
					: (failure.problem.detail ?? undefined)
			};
		}
		default:
			return {
				tone: 'error',
				title: fallbackTitle,
				description: failure.problem.detail ?? failure.problem.title
			};
	}
}

export function showOutcome(outcome: Outcome, options: { id?: string } = {}): void {
	toast(outcome.title, { id: options.id, description: outcome.description, tone: outcome.tone });
}

// ----- API ---------------------------------------------------------------------------------

export function submitFlag(flagId: string): Promise<Flag> {
	return unwrap(api.POST('/flags/{flagId}/submit', { params: { path: { flagId } } }));
}

export function setFlagVerdict(
	flagId: string,
	verdict: FlagVerdict,
	message?: string | null
): Promise<Flag> {
	return unwrap(
		api.POST('/flags/{flagId}/verdict', {
			params: { path: { flagId } },
			body: { verdict, message: message || null }
		})
	);
}

export function dismissFlag(flagId: string, message?: string | null): Promise<Flag> {
	return unwrap(
		api.POST('/flags/{flagId}/dismiss', {
			params: { path: { flagId } },
			body: { message: message?.trim() || null }
		})
	);
}

export function createFlag(
	challengeId: string,
	body: { value: string; note?: string | null; submit?: boolean }
): Promise<FlagCreated> {
	return unwrap(
		api.POST('/challenges/{challengeId}/flags', {
			params: { path: { challengeId } },
			body: { value: body.value, note: body.note?.trim() || null, submit: body.submit ?? true }
		})
	);
}

// ----- lists -------------------------------------------------------------------------------

const time = (value: string) => Date.parse(value) || 0;

/** Newest first, like the API (`created_at`, then `id`). */
export function compareFlags(a: Flag, b: Flag): number {
	return time(b.created_at) - time(a.created_at) || (a.id < b.id ? 1 : a.id > b.id ? -1 : 0);
}

/**
 * Put a flag into a list: replace it in place (unless the copy we hold is newer), or insert
 * it in order when `insert` allows. Returns the same array when nothing changed.
 */
export function upsertFlag(
	list: Flag[],
	flag: Flag,
	insert: boolean | ((flag: Flag) => boolean) = true
): Flag[] {
	const index = list.findIndex((f) => f.id === flag.id);
	if (index >= 0) {
		const current = list[index]!;
		if (time(flag.updated_at) < time(current.updated_at)) return list;
		return list.toSpliced(index, 1, flag);
	}
	if (!(typeof insert === 'function' ? insert(flag) : insert)) return list;
	return [...list, flag].sort(compareFlags);
}

// ----- notifications -----------------------------------------------------------------------

/**
 * `flag.created` from an agent: "codex-1 proposed a flag on Repeating Key", with a Review
 * action that opens the flag in the list. Not shown on the flag list itself (it updates live).
 */
export function announceProposal(flag: Flag, currentPath: string): void {
	const agent = flag.proposed_by.kind === 'agent' ? flag.proposed_by.agent : null;
	if (flag.status !== 'pending' || !agent) return;
	if (currentPath === '/flags' || currentPath.startsWith('/flags/')) return;
	const value = flag.value.length > 80 ? `${flag.value.slice(0, 79)}…` : flag.value;
	toast.info(`${agent.name} proposed a flag on ${flag.challenge.name}`, {
		id: `flag-proposed-${flag.id}`,
		description: value,
		duration: 10_000,
		action: { label: 'Review', onClick: () => void goto(`/flags?flag=${flag.id}`) }
	});
}
