<script lang="ts">
	import { X } from '@lucide/svelte';
	import type { Freshness, ParticipantKind } from '$lib/types/domain';
	import { cn } from '$lib/utils';
	import Avatar from '../ui/Avatar.svelte';

	interface Props {
		kind: ParticipantKind;
		name: string;
		/** Stable colour key (user/agent id). */
		id?: string;
		src?: string | null;
		/** Secondary text, e.g. the agent's owner ("alice") or model. */
		meta?: string;
		/** Small freshness dot on the avatar (agents). */
		freshness?: Freshness;
		href?: string;
		/** `inline`: plain avatar + name · `chip`: bordered token (recipient pickers). */
		variant?: 'inline' | 'chip';
		size?: 'sm' | 'md';
		onRemove?: () => void;
		class?: string;
	}

	let {
		kind,
		name,
		id,
		src,
		meta,
		freshness,
		href,
		variant = 'inline',
		size = 'md',
		onRemove,
		class: className
	}: Props = $props();

	const classes = $derived(
		cn(
			'inline-flex max-w-full min-w-0 shrink-0 items-center gap-1.5 whitespace-nowrap text-fg',
			size === 'md' ? 'text-sm' : 'text-xs',
			variant === 'chip' &&
				cn(
					'rounded-md border border-control-border bg-control pl-1',
					size === 'md' ? 'h-6' : 'h-5',
					onRemove ? 'pr-0.5' : 'pr-2'
				),
			href && 'rounded-md hover:text-accent-text',
			className
		)
	);
</script>

{#snippet body()}
	<span class="relative inline-flex">
		<Avatar
			{name}
			{kind}
			{src}
			colorKey={id}
			size={size === 'md' && variant === 'inline' ? 'sm' : 'xs'}
		/>
		{#if freshness}
			<span
				aria-hidden="true"
				class={cn(
					'absolute -right-0.5 -bottom-0.5 size-[7px] rounded-full ring-2 ring-bg',
					freshness === 'recent' && 'bg-freshness-recent',
					freshness === 'stale' && 'bg-freshness-stale',
					freshness === 'unknown' && 'bg-freshness-unknown'
				)}
			></span>
		{/if}
	</span>
	<span class="truncate">{name}</span>
	{#if meta}
		<span class="truncate text-faint">{meta}</span>
	{/if}
{/snippet}

{#if href}
	<a {href} class={classes}>{@render body()}</a>
{:else}
	<span class={classes}>
		{@render body()}
		{#if onRemove}
			<button
				type="button"
				aria-label="Remove {name}"
				onclick={onRemove}
				class="grid size-5 place-items-center rounded-sm text-faint hover:bg-surface-hover hover:text-fg"
			>
				<X class="size-3" />
			</button>
		{/if}
	</span>
{/if}
