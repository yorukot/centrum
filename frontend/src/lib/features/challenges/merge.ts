import { ApiError, api, realtime, unwrap, type RealtimeEventOf, type Schema } from '$lib/api';

type Challenge = Schema<'Challenge'>;

export type MergeEvent =
	RealtimeEventOf<'challenge.merged'> | RealtimeEventOf<'challenge.unmerged'>;

/** Subscribe to `challenge.merged` and `challenge.unmerged`; returns the unsubscribe. */
export function onMergeEvent(handler: (event: MergeEvent) => void): () => void {
	const offMerged = realtime.on('challenge.merged', handler);
	const offUnmerged = realtime.on('challenge.unmerged', handler);
	return () => {
		offMerged();
		offUnmerged();
	};
}

/**
 * Merge problems (409): `already-merged`, `not-merged`, and `conflict`, which means a
 * concurrent merge touched the same workspace and is safe to retry. A target in another
 * competition or team is a 422.
 */
async function retryOnConflict<T>(run: () => Promise<T>, attempts = 3): Promise<T> {
	for (let i = 1; ; i++) {
		try {
			return await run();
		} catch (e) {
			if (!(e instanceof ApiError && e.is('conflict')) || i >= attempts) throw e;
			await new Promise((resolve) => setTimeout(resolve, 150 * i));
		}
	}
}

/**
 * `POST /challenges/{challengeId}/merge`: merge `challengeId` (and anything already merged
 * into it) into the workspace of `intoChallengeId`. Returns the primary challenge.
 */
export function mergeChallenge(challengeId: string, intoChallengeId: string): Promise<Challenge> {
	return retryOnConflict(() =>
		unwrap(
			api.POST('/challenges/{challengeId}/merge', {
				params: { path: { challengeId } },
				body: { into_challenge_id: intoChallengeId }
			})
		)
	);
}

/**
 * `DELETE /challenges/{challengeId}/merge`: split `challengeId` out of its workspace. It
 * starts again with an empty thread and no participants; messages and participations from
 * while it was merged stay with the primary.
 */
export function unmergeChallenge(challengeId: string): Promise<Challenge> {
	return retryOnConflict(() =>
		unwrap(api.DELETE('/challenges/{challengeId}/merge', { params: { path: { challengeId } } }))
	);
}
