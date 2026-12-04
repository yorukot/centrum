import { SvelteMap } from 'svelte/reactivity';
import { ApiError } from '$lib/api';
import { toast } from '$lib/components/ui/toast';
import {
	STALE_FLAG_PROBLEMS,
	canDo,
	dismissFlag,
	flagErrorText,
	outcomeOf,
	setFlagVerdict,
	showOutcome,
	submitFlag,
	type Flag,
	type FlagAction,
	type FlagVerdict
} from './flags';

interface Options {
	/** A flag changed (optimistic `submitting`, the server's answer, or a revert). */
	onChange: (flag: Flag) => void;
	/** Our copy is out of date (a 409 said so): refetch. */
	onStale?: () => void;
}

/**
 * Row actions on flags (Submit, Mark correct / incorrect, Dismiss) for a page: tracks what is
 * in flight per flag, shows the outcome as a toast and maps the 409 problems to plain words.
 * Render `<DismissFlagDialog>` with `dismissOpen` / `dismissTargets` next to the list.
 */
export class FlagActions {
	/** Action in flight per flag ID. */
	readonly busy = new SvelteMap<string, FlagAction>();
	dismissOpen = $state(false);
	dismissTargets = $state.raw<Flag[]>([]);
	#options: Options;

	constructor(options: Options) {
		this.#options = options;
	}

	busyWith(flag: Pick<Flag, 'id'>): FlagAction | null {
		return this.busy.get(flag.id) ?? null;
	}

	/** Whether the action is offered now (allowed and nothing in flight). */
	can(flag: Flag, action: FlagAction): boolean {
		return !this.busy.has(flag.id) && flag.status !== 'submitting' && canDo(flag, action);
	}

	async submit(flag: Flag): Promise<Flag | null> {
		if (!this.can(flag, 'submit')) return null;
		this.busy.set(flag.id, 'submit');
		// Shown at once; the server publishes `submitting` too, then the outcome.
		this.#options.onChange({ ...flag, status: 'submitting' });
		try {
			const next = await submitFlag(flag.id);
			this.#options.onChange(next);
			showOutcome(outcomeOf(next), { id: `flag-${flag.id}` });
			return next;
		} catch (error) {
			this.#options.onChange(flag);
			this.#fail(error, 'Could not submit the flag');
			return null;
		} finally {
			this.busy.delete(flag.id);
		}
	}

	async verdict(flag: Flag, verdict: FlagVerdict): Promise<Flag | null> {
		if (!this.can(flag, verdict)) return null;
		this.busy.set(flag.id, verdict);
		try {
			const next = await setFlagVerdict(flag.id, verdict);
			this.#options.onChange(next);
			showOutcome(outcomeOf(next), { id: `flag-${flag.id}` });
			return next;
		} catch (error) {
			this.#fail(error, 'Could not record the verdict');
			return null;
		} finally {
			this.busy.delete(flag.id);
		}
	}

	/** Open the dismiss dialog for one flag or several (those that can be dismissed). */
	askDismiss(flags: Flag | Flag[]): boolean {
		const targets = (Array.isArray(flags) ? flags : [flags]).filter((f) => this.can(f, 'dismiss'));
		if (!targets.length) return false;
		this.dismissTargets = targets;
		this.dismissOpen = true;
		return true;
	}

	/** Dismiss the dialog's flags with an optional message (one line, shown to the agent). */
	async dismiss(message: string): Promise<void> {
		const targets = this.dismissTargets;
		let done = 0;
		const failures: string[] = [];
		for (const flag of targets) {
			if (this.busy.has(flag.id)) continue;
			this.busy.set(flag.id, 'dismiss');
			try {
				this.#options.onChange(await dismissFlag(flag.id, message));
				done++;
			} catch (error) {
				if (targets.length === 1) {
					this.#fail(error, 'Could not dismiss the flag');
					throw error;
				}
				failures.push(`${flag.value}: ${flagErrorText(error, 'failed').title}`);
				if (error instanceof ApiError && STALE_FLAG_PROBLEMS.includes(error.code))
					this.#options.onStale?.();
			} finally {
				this.busy.delete(flag.id);
			}
		}
		if (targets.length > 1) {
			if (done) toast.success(`Dismissed ${done} ${done === 1 ? 'flag' : 'flags'}`);
			if (failures.length)
				toast.error(`Could not dismiss ${failures.length}`, { description: failures.join('\n') });
		} else if (done) {
			toast('Flag dismissed', {
				description: message.trim() ? `“${message.trim()}”` : undefined
			});
		}
	}

	#fail(error: unknown, title: string) {
		showOutcome(flagErrorText(error, title));
		if (error instanceof ApiError && STALE_FLAG_PROBLEMS.includes(error.code))
			this.#options.onStale?.();
	}
}
