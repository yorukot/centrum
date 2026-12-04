<script lang="ts">
	import { clock, cn, formatAbsolute, formatRelative, toDate, type DateInput } from '$lib/utils';
	import Tooltip from './Tooltip.svelte';

	interface Props {
		date: DateInput;
		/** Text before the relative time, e.g. "last seen", "updated". */
		prefix?: string;
		/** Shown when `date` is empty. Default "—". */
		fallback?: string;
		/** `short`: "3m ago"; `long`: "3 minutes ago". */
		format?: 'short' | 'long';
		/** Absolute time tooltip. Default true; disable in very long lists. */
		tooltip?: boolean;
		class?: string;
	}

	let {
		date,
		prefix,
		fallback = '—',
		format = 'short',
		tooltip = true,
		class: className
	}: Props = $props();

	const parsed = $derived(toDate(date));
	// Reading clock.now subscribes to the shared 15 s ticker.
	const text = $derived(parsed ? formatRelative(parsed, clock.now, format) : fallback);
	const full = $derived(parsed ? formatAbsolute(parsed) : '');
	const display = $derived(parsed && prefix ? `${prefix} ${text}` : text);
</script>

{#if parsed && tooltip}
	<Tooltip content={full}>
		{#snippet trigger({ props })}
			<time
				{...props}
				datetime={parsed.toISOString()}
				class={cn('tabular whitespace-nowrap', className)}
			>
				{display}
			</time>
		{/snippet}
	</Tooltip>
{:else if parsed}
	<time
		datetime={parsed.toISOString()}
		title={full}
		class={cn('tabular whitespace-nowrap', className)}
	>
		{display}
	</time>
{:else}
	<span class={cn('whitespace-nowrap', className)}>{display}</span>
{/if}
