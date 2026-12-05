/**
 * Presentational domain components. They take API values (enums, timestamps,
 * names) and render them consistently; they never fetch or compute business state.
 */
export { default as ChallengeStatusIcon } from './ChallengeStatusIcon.svelte';
export {
	challengeStatusVisual,
	challengeStatusLabel,
	CHALLENGE_STATUS_VISUAL_LABEL,
	type ChallengeStatusVisual
} from './status';
export { default as OfficialSolveBadge } from './OfficialSolveBadge.svelte';
export { default as CategoryBadge } from './CategoryBadge.svelte';
export { default as PointsLabel } from './PointsLabel.svelte';
export { default as ReportedStatusBadge } from './ReportedStatusBadge.svelte';
export { default as FreshnessIndicator } from './FreshnessIndicator.svelte';
export { default as HealthBadge } from './HealthBadge.svelte';
export { default as MessageKindIcon } from './MessageKindIcon.svelte';
export { default as MessageKindBadge } from './MessageKindBadge.svelte';
export { MESSAGE_KIND_ICON } from './messageKind';
export { default as ParticipantChip } from './ParticipantChip.svelte';
export {
	default as SyncStatusIndicator,
	syncIndicatorStatus,
	type SyncIndicatorStatus
} from './SyncStatusIndicator.svelte';
