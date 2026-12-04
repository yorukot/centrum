<script lang="ts">
	import type { ReportedStatus } from '$lib/types/domain';
	import { REPORTED_STATUS_LABEL } from '$lib/types/domain';
	import { cn } from '$lib/utils';

	interface Props {
		status: ReportedStatus;
		/** `badge`: tinted pill · `inline`: dot + text · `dot`: dot only. */
		variant?: 'badge' | 'inline' | 'dot';
		/** Prefix the label with "Reported" (use where context doesn't make it obvious). */
		prefixed?: boolean;
		size?: 'sm' | 'md';
		class?: string;
	}

	let {
		status,
		variant = 'badge',
		prefixed = false,
		size = 'sm',
		class: className
	}: Props = $props();

	const color = $derived(`var(--reported-${status})`);
	const label = $derived(REPORTED_STATUS_LABEL[status]);
	const text = $derived(prefixed ? `Reported ${label.toLowerCase()}` : label);
	// Self-reported by the participant; Centrum never verifies it.
	const title = $derived(`Reported status: ${label.toLowerCase()} (set by the participant)`);
</script>

{#if variant === 'dot'}
	<span
		role="img"
		aria-label={title}
		{title}
		class={cn('inline-block size-2 shrink-0 rounded-full', className)}
		style:background-color={color}
	></span>
{:else}
	<span
		{title}
		class={cn(
			'inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap',
			variant === 'badge' &&
				(size === 'sm'
					? 'h-5 rounded-full px-2 text-2xs font-medium'
					: 'h-6 rounded-full px-2.5 text-xs font-medium'),
			variant === 'inline' && (size === 'sm' ? 'text-xs text-muted' : 'text-sm text-fg'),
			className
		)}
		style:background-color={variant === 'badge'
			? `color-mix(in oklch, ${color} 14%, transparent)`
			: undefined}
		style:color={variant === 'badge' ? 'var(--text)' : undefined}
	>
		<span
			class={cn('size-1.5 shrink-0 rounded-full', status === 'blocked' && 'size-2 rounded-[2px]')}
			style:background-color={color}
			aria-hidden="true"
		></span>
		{text}
	</span>
{/if}
