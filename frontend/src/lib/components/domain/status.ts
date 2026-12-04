import type { ChallengeStatus, OfficialSolveStatus } from '$lib/types/domain';

/**
 * The four visual states of a challenge's solve status. Work in progress is not a status:
 * it is the automatic progress state (`$lib/features/challenges/progress-state`).
 */
export type ChallengeStatusVisual = 'unsolved' | 'solved' | 'pending' | 'official';

/**
 * Combine the internal status with the provider result. The provider is
 * authoritative: an official solve always shows as official, even if nobody
 * updated the internal status.
 */
export function challengeStatusVisual(
	status: ChallengeStatus,
	official: OfficialSolveStatus = 'unknown'
): ChallengeStatusVisual {
	if (official === 'solved') return 'official';
	if (status === 'solved') return official === 'unsolved' ? 'pending' : 'solved';
	return 'unsolved';
}

export const CHALLENGE_STATUS_VISUAL_LABEL: Record<ChallengeStatusVisual, string> = {
	unsolved: 'Unsolved',
	solved: 'Solved',
	pending: 'Solved · awaiting official confirmation',
	official: 'Officially solved'
};

export function challengeStatusLabel(
	status: ChallengeStatus,
	official: OfficialSolveStatus = 'unknown'
): string {
	return CHALLENGE_STATUS_VISUAL_LABEL[challengeStatusVisual(status, official)];
}
