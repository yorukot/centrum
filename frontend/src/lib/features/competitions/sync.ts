import { ApiError, api, notifyError, unwrap, type Schema } from '$lib/api';
import { toast } from '$lib/components/ui/toast';

/**
 * POST /competitions/{id}/sync with friendly handling of the expected conflicts:
 * 409 sync-in-progress (info) and 409 not-syncable (warning). Returns the started run.
 */
export async function triggerSync(competitionId: string): Promise<Schema<'SyncRun'> | null> {
	try {
		const run = await unwrap(
			api.POST('/competitions/{competitionId}/sync', { params: { path: { competitionId } } })
		);
		toast('Sync started', { description: 'Challenges update when the run finishes.' });
		return run;
	} catch (e) {
		if (e instanceof ApiError && e.is('sync-in-progress')) {
			toast.info('A sync is already running', { description: 'Wait for it to finish.' });
		} else if (e instanceof ApiError && e.is('not-syncable')) {
			toast.warning('This competition cannot sync', { description: e.message });
		} else {
			notifyError(e, 'Could not start sync');
		}
		return null;
	}
}

/** Short trigger label for run history rows. */
export const SYNC_TRIGGER_LABEL: Record<Schema<'SyncTrigger'>, string> = {
	initial: 'Initial import',
	scheduled: 'Scheduled',
	manual: 'Manual'
};

/** Compact summary of a run's stats: "24 challenges · 2 new · 3 updated". */
export function summarizeStats(stats: Schema<'SyncStats'> | null | undefined): string {
	if (!stats) return '';
	const parts: string[] = [];
	if (stats.challenges_total !== undefined)
		parts.push(
			`${stats.challenges_total} ${stats.challenges_total === 1 ? 'challenge' : 'challenges'}`
		);
	if (stats.challenges_created) parts.push(`${stats.challenges_created} new`);
	if (stats.challenges_updated) parts.push(`${stats.challenges_updated} updated`);
	if (stats.challenges_missing) parts.push(`${stats.challenges_missing} missing`);
	if (stats.challenges_restored) parts.push(`${stats.challenges_restored} restored`);
	if (stats.solves_updated)
		parts.push(`${stats.solves_updated} ${stats.solves_updated === 1 ? 'solve' : 'solves'}`);
	if (stats.attachments_changed)
		parts.push(
			`${stats.attachments_changed} ${stats.attachments_changed === 1 ? 'file' : 'files'} changed`
		);
	return parts.join(' · ');
}

/** Duration of a run: "1.4s", "12s", "2m 5s". */
export function runDuration(run: Schema<'SyncRun'>): string {
	const ms =
		run.stats?.duration_ms ??
		(run.finished_at
			? new Date(run.finished_at).getTime() - new Date(run.started_at).getTime()
			: NaN);
	if (!Number.isFinite(ms)) return '';
	if (ms < 10_000) return `${(ms / 1000).toFixed(1)}s`;
	if (ms < 60_000) return `${Math.round(ms / 1000)}s`;
	return `${Math.floor(ms / 60_000)}m ${Math.round((ms % 60_000) / 1000)}s`;
}
