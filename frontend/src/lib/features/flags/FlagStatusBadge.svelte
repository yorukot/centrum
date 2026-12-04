<script lang="ts" module>
	import type { Schema } from '$lib/api';

	type FlagStatus = Schema<'FlagStatus'>;

	/** Semantic tone per flag status: verdicts read as success/danger, open ones need a human. */
	export const FLAG_STATUS_TONE: Record<
		FlagStatus,
		'success' | 'danger' | 'attention' | 'info' | 'accent' | 'muted'
	> = {
		pending: 'attention',
		rate_limited: 'attention',
		error: 'attention',
		submitting: 'accent',
		correct: 'success',
		already_solved: 'info',
		incorrect: 'danger',
		dismissed: 'muted'
	};
</script>

<script lang="ts">
	import {
		Ban,
		BadgeCheck,
		CircleCheck,
		CircleDot,
		CircleX,
		Hourglass,
		TriangleAlert
	} from '@lucide/svelte';
	import Spinner from '$lib/components/ui/Spinner.svelte';
	import Tooltip from '$lib/components/ui/Tooltip.svelte';
	import { FLAG_STATUS_HINT, FLAG_STATUS_LABEL } from './flags';
	import { cn } from '$lib/utils';

	/**
	 * Status chip of a flag. Each status has its own glyph, not just a colour. Open flags
	 * (pending, rate limited, error) use the warning tint with full-contrast text.
	 */
	interface Props {
		status: FlagStatus;
		size?: 'sm' | 'md';
		/** Explain the status in a tooltip. Default true. */
		tooltip?: boolean;
		class?: string;
	}

	let { status, size = 'sm', tooltip = true, class: className }: Props = $props();

	const icons = {
		pending: CircleDot,
		rate_limited: Hourglass,
		error: TriangleAlert,
		correct: CircleCheck,
		already_solved: BadgeCheck,
		incorrect: CircleX,
		dismissed: Ban
	} as const;

	const toneClass = {
		success: 'bg-success/12 text-success',
		danger: 'bg-danger/12 text-danger',
		attention: 'bg-warning/14 text-fg [&_svg]:text-warning',
		info: 'bg-info/12 text-info',
		accent: 'bg-accent-subtle text-accent-text',
		muted: 'bg-surface-active text-muted'
	} as const;

	const Icon = $derived(status === 'submitting' ? null : icons[status]);
</script>

{#snippet chip(props: Record<string, unknown>)}
	<span
		{...props}
		class={cn(
			'inline-flex max-w-full shrink-0 items-center gap-1 rounded-full font-medium whitespace-nowrap',
			size === 'sm' ? 'h-5 pr-2 pl-1.5 text-2xs' : 'h-6 pr-2.5 pl-2 text-xs',
			toneClass[FLAG_STATUS_TONE[status]],
			className
		)}
		data-flag-status={status}
	>
		{#if Icon}
			<Icon class={size === 'sm' ? 'size-3' : 'size-3.5'} aria-hidden="true" />
		{:else}
			<Spinner size={size === 'sm' ? 12 : 14} label="Submitting" class="text-current" />
		{/if}
		{FLAG_STATUS_LABEL[status]}{status === 'submitting' ? '…' : ''}
	</span>
{/snippet}

{#if tooltip}
	<Tooltip content={FLAG_STATUS_HINT[status]}>
		{#snippet trigger({ props })}
			{@render chip(props)}
		{/snippet}
	</Tooltip>
{:else}
	{@render chip({})}
{/if}
