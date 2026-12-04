<script lang="ts">
	import type { Snippet } from 'svelte';
	import { Tooltip } from 'bits-ui';
	import { cn } from '$lib/utils';
	import Kbd from './Kbd.svelte';

	interface Props {
		/** Tooltip text. */
		content?: string;
		/** Rich tooltip body (overrides `content`). */
		body?: Snippet;
		/** Optional keyboard hint shown after the text, e.g. 'g i'. */
		shortcut?: string;
		side?: 'top' | 'right' | 'bottom' | 'left';
		align?: 'start' | 'center' | 'end';
		sideOffset?: number;
		/** Override the provider delay (ms). */
		delay?: number;
		disabled?: boolean;
		class?: string;
		/**
		 * The trigger. Spread `props` onto the focusable element:
		 * `{#snippet trigger({ props })}<button {...props}>…</button>{/snippet}`
		 */
		trigger: Snippet<[{ props: Record<string, unknown> }]>;
	}

	let {
		content,
		body,
		shortcut,
		side = 'top',
		align = 'center',
		sideOffset = 6,
		delay,
		disabled = false,
		class: className,
		trigger
	}: Props = $props();
</script>

<Tooltip.Root delayDuration={delay} disabled={disabled || (!content && !body && !shortcut)}>
	<Tooltip.Trigger>
		{#snippet child({ props })}
			{@render trigger({ props })}
		{/snippet}
	</Tooltip.Trigger>
	<Tooltip.Portal>
		<Tooltip.Content
			{side}
			{align}
			{sideOffset}
			class={cn(
				'z-50 flex max-w-xs animate-fade-in items-center gap-2 rounded-md border border-border bg-surface px-2 py-1 text-xs text-fg shadow-popover',
				className
			)}
		>
			{#if body}
				{@render body()}
			{:else if content}
				<span>{content}</span>
			{/if}
			{#if shortcut}
				<Kbd keys={shortcut} variant="subtle" />
			{/if}
		</Tooltip.Content>
	</Tooltip.Portal>
</Tooltip.Root>
