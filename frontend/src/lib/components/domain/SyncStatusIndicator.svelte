<script lang="ts" module>
	import type { SyncRunStatus } from '$lib/types/domain';

	export type SyncIndicatorStatus = 'ok' | 'syncing' | 'failed' | 'never' | 'manual';

	/** Map the API's last sync run status to the indicator state. */
	export function syncIndicatorStatus(
		run: SyncRunStatus | null | undefined,
		providerKind: 'ctfd' | 'manual' = 'ctfd'
	): SyncIndicatorStatus {
		if (providerKind === 'manual') return 'manual';
		if (run === 'running') return 'syncing';
		if (run === 'failed') return 'failed';
		if (run === 'succeeded') return 'ok';
		return 'never';
	}
</script>

<script lang="ts">
	import { CircleCheck, CircleDashed, Hand, RefreshCw, TriangleAlert } from '@lucide/svelte';
	import { cn, formatAbsolute, type DateInput } from '$lib/utils';
	import Button from '../ui/Button.svelte';
	import RelativeTime from '../ui/RelativeTime.svelte';
	import Tooltip from '../ui/Tooltip.svelte';

	interface Props {
		status: SyncIndicatorStatus;
		/** last_successful_sync_at — kept and shown even when the latest run failed. */
		lastSuccessAt?: DateInput;
		/** Error of the failed run (tooltip). */
		error?: string | null;
		/** Show a "Sync now" button. */
		onSync?: () => void;
		class?: string;
	}

	let { status, lastSuccessAt, error, onSync, class: className }: Props = $props();

	const tooltip = $derived(
		status === 'failed'
			? `${error ?? 'The last sync failed.'}${lastSuccessAt ? ` Showing data from ${formatAbsolute(lastSuccessAt)}.` : ''}`
			: status === 'manual'
				? 'Manual competition: challenges are managed in Centrum.'
				: lastSuccessAt
					? `Last successful sync ${formatAbsolute(lastSuccessAt)}`
					: 'Not synced yet'
	);
</script>

<span class={cn('inline-flex items-center gap-2 text-xs', className)}>
	<Tooltip content={tooltip}>
		{#snippet trigger({ props })}
			<span {...props} class="inline-flex items-center gap-1.5 whitespace-nowrap text-muted">
				{#if status === 'ok'}
					<CircleCheck class="size-3.5 text-success" />
					<span>Synced</span>
					{#if lastSuccessAt}<RelativeTime
							date={lastSuccessAt}
							tooltip={false}
							class="text-faint"
						/>{/if}
				{:else if status === 'syncing'}
					<RefreshCw class="size-3.5 animate-spin text-muted [animation-duration:1.4s]" />
					<span>Syncing…</span>
				{:else if status === 'failed'}
					<TriangleAlert class="size-3.5 text-danger" />
					<span class="text-danger">Sync failed</span>
					{#if lastSuccessAt}
						<span class="text-faint">· last success</span>
						<RelativeTime date={lastSuccessAt} tooltip={false} class="text-faint" />
					{/if}
				{:else if status === 'manual'}
					<Hand class="size-3.5 text-faint" />
					<span>Manual</span>
				{:else}
					<CircleDashed class="size-3.5 text-faint" />
					<span>Never synced</span>
				{/if}
			</span>
		{/snippet}
	</Tooltip>
	{#if onSync && status !== 'manual'}
		<Button
			size="xs"
			variant="ghost"
			icon={RefreshCw}
			disabled={status === 'syncing'}
			onclick={onSync}
		>
			Sync now
		</Button>
	{/if}
</span>
