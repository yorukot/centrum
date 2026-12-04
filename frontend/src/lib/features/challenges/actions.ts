import { api, notifyError, unwrap } from '$lib/api';
import { toast } from '$lib/components/ui/toast';
import { copyText } from '$lib/utils';

/**
 * Manual competitions only: mark challenges solved (`status: 'solved'`) or unsolved, the one
 * manual status control. Imported challenges answer 409 `provider-managed` (their solved
 * state comes from the provider). Returns the ids that failed; one toast summarises it.
 */
export async function markSolved(ids: string[], solved: boolean): Promise<string[]> {
	const status = solved ? 'solved' : 'unsolved';
	const results = await Promise.allSettled(
		ids.map((challengeId) =>
			unwrap(
				api.PATCH('/challenges/{challengeId}', {
					params: { path: { challengeId } },
					body: { status }
				})
			)
		)
	);
	const failed = ids.filter((_, i) => results[i]?.status === 'rejected');
	const what = ids.length === 1 ? 'Challenge' : `${ids.length} challenges`;
	if (failed.length === 0) {
		toast.success(solved ? `${what} marked solved` : `${what} marked unsolved`);
	} else {
		const first = results.find((r) => r.status === 'rejected') as PromiseRejectedResult | undefined;
		notifyError(first?.reason, `${failed.length} of ${ids.length} could not be changed`);
	}
	return failed;
}

export function challengeUrl(challengeId: string): string {
	return `${location.origin}/challenges/${challengeId}`;
}

export async function copyChallengeLink(challengeId: string, messageId?: string): Promise<void> {
	const url = challengeUrl(challengeId) + (messageId ? `?message=${messageId}` : '');
	if (await copyText(url)) toast.success('Link copied');
	else toast.error('Could not copy to clipboard');
}
