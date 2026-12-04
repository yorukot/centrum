<script lang="ts" module>
	export type BadgeTone = 'neutral' | 'accent' | 'success' | 'warning' | 'danger' | 'info';
</script>

<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLAttributes } from 'svelte/elements';
	import type { IconComponent } from './types';
	import { cn } from '$lib/utils';

	type Props = HTMLAttributes<HTMLSpanElement> & {
		tone?: BadgeTone;
		/** `soft`: tinted fill. `outline`: bordered label (Linear label style). */
		variant?: 'soft' | 'outline';
		size?: 'sm' | 'md';
		icon?: IconComponent;
		/** Coloured dot before the text (uses the tone colour, or `dotColor`). */
		dot?: boolean;
		/** Any CSS colour for the dot, e.g. 'var(--status-solved)'. */
		dotColor?: string;
		children?: Snippet;
	};

	let {
		tone = 'neutral',
		variant = 'soft',
		size = 'sm',
		icon: Icon,
		dot = false,
		dotColor,
		class: className,
		children,
		...rest
	}: Props = $props();

	const soft: Record<BadgeTone, string> = {
		neutral: 'bg-surface-active text-muted',
		accent: 'bg-accent-subtle text-accent-text',
		success: 'bg-success/12 text-success',
		warning: 'bg-warning/14 text-warning',
		danger: 'bg-danger/12 text-danger',
		info: 'bg-info/12 text-info'
	};

	const toneColor: Record<BadgeTone, string> = {
		neutral: 'var(--text-faint)',
		accent: 'var(--accent)',
		success: 'var(--success)',
		warning: 'var(--warning)',
		danger: 'var(--danger)',
		info: 'var(--info)'
	};
</script>

<span
	class={cn(
		'inline-flex max-w-full shrink-0 items-center gap-1 rounded-full font-medium whitespace-nowrap',
		size === 'sm' ? 'h-5 px-1.5 text-2xs' : 'h-6 px-2 text-xs',
		variant === 'soft' ? soft[tone] : 'border border-border text-muted',
		(dot || Icon) && (size === 'sm' ? 'pl-1.5' : 'pl-1.5'),
		className
	)}
	{...rest}
>
	{#if dot}
		<span
			class="size-1.5 shrink-0 rounded-full"
			style:background-color={dotColor ?? toneColor[tone]}
			aria-hidden="true"
		></span>
	{/if}
	{#if Icon}
		<Icon class={size === 'sm' ? 'size-3' : 'size-3.5'} />
	{/if}
	<span class="truncate">{@render children?.()}</span>
</span>
